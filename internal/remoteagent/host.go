package remoteagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rift/internal/agent"
	"rift/internal/auth"
	"rift/internal/policy"
	"rift/internal/protocol"
)

const (
	defaultHostIdleTimeout = 15 * time.Minute
	maxProjectFileBytes    = 256 << 10
	maxProjectFiles        = 8
	maxPollWaitMS          = 25_000
	defaultPollWaitMS      = 15_000
)

const mcpToolPrefix = "mcp__rift_exec__"

var builtInDisallowedTools = []string{
	"Bash", "Read", "Write", "Edit", "MultiEdit",
	"Glob", "Grep", "LS", "NotebookRead", "NotebookEdit",
}

var allowedShadowFiles = map[string]bool{
	"CLAUDE.md":         true,
	"AGENTS.md":         true,
	".claude/CLAUDE.md": true,
	".claude/AGENTS.md": true,
}

// HostOptions configures the remote-agent host running on the Agent device (B).
type HostOptions struct {
	DataDir string
	Home    string
	// FilesDir is the folder under Home where shared users' files go.
	FilesDir    string
	Adapters    []agent.Adapter
	IdleTimeout time.Duration
	// Extensions hides what the agents installed on this device from hosted runs; nil leaves them loaded.
	Extensions func(ctx context.Context) *agent.Extensions
	// PrepareEnv prepares this host device's default agent startup environment (decision 0118).
	PrepareEnv func(ctx context.Context, kind protocol.AgentKind, dir string) ([]string, error)
}

// titleTimeout bounds a title whose caller may be gone by now.
const titleTimeout = time.Minute

type callResult struct {
	ok      bool
	errMsg  string
	refused bool
	text    string
}

// callEntry makes call ops idempotent: a retry with the same call_id waits for and reuses the first result.
type callEntry struct {
	done chan struct{}
	res  callResult
}

type hostedRun struct {
	id     string
	userID string
	owner  bool
	// device is the execution device that opened the run; delegated means it acts for userID (decision 0072).
	device     string
	delegated  bool
	shadowDir  string
	logPath    string
	sess       agent.Session
	evlog      *EventLog
	tunnel     *Tunnel
	cancelPump context.CancelFunc

	mu         sync.Mutex
	closed     bool
	lastActive time.Time
	calls      map[string]*callEntry
}

// Host serves POST /v1/remote-agent for remote execution devices (A) over mutual TLS 1.3 + auth.Remote.
type Host struct {
	opt      HostOptions
	adapters map[protocol.AgentKind]agent.Adapter

	mu   sync.Mutex
	runs map[string]*hostedRun
	// ended keeps why a run was dropped, so its owner's next poll reports that instead of an unknown run.
	ended  map[string]endedRun
	closed bool
	stopCh chan struct{}
}

// NewHost creates a remote-agent host and starts its idle run reaper.
func NewHost(opt HostOptions) *Host {
	if opt.IdleTimeout <= 0 {
		opt.IdleTimeout = defaultHostIdleTimeout
	}
	h := &Host{
		opt:      opt,
		adapters: map[protocol.AgentKind]agent.Adapter{},
		runs:     map[string]*hostedRun{},
		ended:    map[string]endedRun{},
		stopCh:   make(chan struct{}),
	}
	for _, a := range opt.Adapters {
		h.adapters[a.Kind()] = a
	}
	go h.reapLoop()
	return h
}

func (h *Host) reapLoop() {
	interval := min(h.opt.IdleTimeout/2, time.Minute)
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-h.stopCh:
			return
		case <-t.C:
			h.reapIdle()
		}
	}
}

type endedRun struct {
	run    *hostedRun
	reason string
	at     time.Time
}

// dropLocked removes a run and remembers why; h.mu must be held.
func (h *Host) dropLocked(id string, r *hostedRun, reason string, now time.Time) {
	delete(h.runs, id)
	h.ended[id] = endedRun{run: r, reason: reason, at: now}
}

func (h *Host) reapIdle() {
	const reason = "远端会话空闲超时已回收"
	now := time.Now()
	var stale []*hostedRun
	h.mu.Lock()
	for id, e := range h.ended {
		if now.Sub(e.at) > h.opt.IdleTimeout {
			delete(h.ended, id)
		}
	}
	for id, r := range h.runs {
		r.mu.Lock()
		idle := now.Sub(r.lastActive) > h.opt.IdleTimeout
		r.mu.Unlock()
		if idle {
			stale = append(stale, r)
			h.dropLocked(id, r, reason, now)
		}
	}
	h.mu.Unlock()
	for _, r := range stale {
		r.shutdown(reason)
	}
}

// Revalidate stops hosted runs whose caller may no longer use this device, e.g. after a share or delegation is revoked.
func (h *Host) Revalidate(allowed func(userID, device string, delegated bool) bool) {
	const reason = revokedReason
	now := time.Now()
	var drop []*hostedRun
	h.mu.Lock()
	for id, r := range h.runs {
		if !allowed(r.userID, r.device, r.delegated) {
			drop = append(drop, r)
			h.dropLocked(id, r, reason, now)
		}
	}
	h.mu.Unlock()
	for _, r := range drop {
		ev := protocol.Event{Type: protocol.EventError, Text: reason}
		if r.delegated {
			ev.Status = protocol.TaskInterrupted
		}
		r.end(ev)
	}
}

// Running is how many agents other devices have open here, those between two turns included.
func (h *Host) Running() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.runs)
}

// Close shuts down every active hosted run.
func (h *Host) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	close(h.stopCh)
	all := make([]*hostedRun, 0, len(h.runs))
	for _, r := range h.runs {
		all = append(all, r)
	}
	h.runs = map[string]*hostedRun{}
	h.mu.Unlock()
	for _, r := range all {
		r.shutdown("宿主设备正在关闭")
	}
}

// Handler returns the http.Handler for POST /v1/remote-agent (must sit behind auth.Remote).
func (h *Host) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSONResp(w, http.StatusMethodNotAllowed, Response{Error: "仅支持 POST"})
			return
		}
		p, ok := auth.From(r.Context())
		if !ok {
			writeJSONResp(w, http.StatusForbidden, Response{Error: "未通过身份验证"})
			return
		}
		var req Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
			writeJSONResp(w, http.StatusBadRequest, Response{Error: "请求格式无效"})
			return
		}
		switch req.Op {
		case OpCaps:
			h.handleCaps(w, r)
		case OpOpen:
			h.handleOpen(w, r, p, req)
		case OpCall:
			h.handleCall(w, r, p, req)
		case OpReply:
			h.handleReply(w, r, p, req)
		case OpPoll:
			h.handlePoll(w, r, p, req)
		case OpClose:
			h.handleClose(w, r, p, req)
		default:
			writeJSONResp(w, http.StatusBadRequest, Response{Error: "不支持的操作：" + req.Op})
		}
	})
}

func (h *Host) handleCaps(w http.ResponseWriter, r *http.Request) {
	var agents []protocol.AgentInfo
	for _, a := range h.adapters {
		if a.Kind() == protocol.AgentClaudeCode {
			agents = append(agents, a.Detect(r.Context()))
		}
	}
	writeJSONResp(w, http.StatusOK, Response{OK: true, Agents: agents})
}

func validRunID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func safeSegment(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			b.WriteRune(c)
		}
	}
	if b.Len() == 0 {
		return "shared"
	}
	return b.String()
}

// shadowPath is stable per conversation so a resumed Claude Code session finds its project again.
func (h *Host) shadowPath(p auth.Principal, sessionID string) string {
	if !p.Owner && h.opt.Home != "" {
		return filepath.Join(h.opt.Home, h.opt.FilesDir, safeSegment(p.UserID), ".agent", sessionID)
	}
	if !p.Owner {
		return filepath.Join(h.opt.DataDir, "remote-runs", "shared", safeSegment(p.UserID), sessionID)
	}
	return filepath.Join(h.opt.DataDir, "remote-runs", "owner", sessionID)
}

func writeShadowFiles(dir string, files map[string]string) error {
	if len(files) > maxProjectFiles {
		return errors.New("影子工作区指令文件数量超过限制")
	}
	for rel, content := range files {
		clean := filepath.ToSlash(filepath.Clean(rel))
		if !allowedShadowFiles[clean] {
			return fmt.Errorf("不允许同步到影子工作区的文件：%s", rel)
		}
		if len(content) > maxProjectFileBytes {
			return fmt.Errorf("指令文件 %s 超过大小上限", clean)
		}
		dst := filepath.Join(dir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (h *Host) handleOpen(w http.ResponseWriter, r *http.Request, p auth.Principal, req Request) {
	if !validRunID(req.RunID) || !validRunID(req.SessionID) {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: "run_id 或 session_id 格式无效"})
		return
	}
	if req.Agent != protocol.AgentClaudeCode {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: "当前版本暂不支持跨机运行这个引擎，请改用 Claude Code 或在同机运行"})
		return
	}
	if !req.Effort.Valid() {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: "不认识的推理强度"})
		return
	}
	adapter, ok := h.adapters[req.Agent]
	if !ok {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: "宿主设备不支持该引擎"})
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		writeJSONResp(w, http.StatusServiceUnavailable, Response{Error: "宿主设备正在关闭"})
		return
	}
	if existing, ok := h.runs[req.RunID]; ok {
		h.mu.Unlock()
		if !existing.ownedBy(p) {
			writeJSONResp(w, http.StatusForbidden, Response{Error: "无权访问这个远端会话"})
			return
		}
		existing.touch()
		writeJSONResp(w, http.StatusOK, Response{OK: true, RunID: existing.id})
		return
	}
	h.mu.Unlock()

	shadowDir := h.shadowPath(p, req.SessionID)
	logDir := filepath.Join(h.opt.DataDir, "remote-runs", "logs")
	if err := errors.Join(os.MkdirAll(shadowDir, 0o700), os.MkdirAll(logDir, 0o700)); err != nil {
		writeJSONResp(w, http.StatusInternalServerError, Response{Error: "创建影子工作区失败"})
		return
	}
	if err := writeShadowFiles(shadowDir, req.ProjectFiles); err != nil {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: err.Error()})
		return
	}
	logPath := filepath.Join(logDir, req.RunID+".ndjson")
	evlog, err := OpenEventLog(logPath)
	if err != nil {
		writeJSONResp(w, http.StatusInternalServerError, Response{Error: "初始化事件日志失败"})
		return
	}
	tunnel, err := StartTunnel(evlog)
	if err != nil {
		_ = evlog.Close()
		_ = os.Remove(logPath)
		writeJSONResp(w, http.StatusInternalServerError, Response{Error: "启动反向隧道失败"})
		return
	}

	// A file, not argv: other local users on B can read process arguments but not this 0600 file.
	mcpPath := filepath.Join(logDir, req.RunID+".mcp.json")
	if err := os.WriteFile(mcpPath, []byte(tunnel.MCPConfigJSON()), 0o600); err != nil {
		_ = tunnel.Close()
		_ = evlog.Close()
		_ = os.Remove(logPath)
		writeJSONResp(w, http.StatusInternalServerError, Response{Error: "写入隧道配置失败"})
		return
	}
	var baseEnv []string
	if h.opt.PrepareEnv != nil {
		var err error
		if baseEnv, err = h.opt.PrepareEnv(r.Context(), req.Agent, shadowDir); err != nil {
			_ = tunnel.Close()
			_ = evlog.Close()
			_ = os.Remove(logPath)
			_ = os.Remove(mcpPath)
			writeJSONResp(w, http.StatusInternalServerError, Response{Error: err.Error()})
			return
		}
	}
	spec := agent.SessionSpec{
		SessionID:       req.SessionID,
		Resume:          req.Resume,
		Workdir:         shadowDir,
		Model:           req.Model,
		Effort:          req.Effort,
		Plan:            req.Plan,
		DisallowedTools: builtInDisallowedTools,
		MCPConfig:       mcpPath,
		StrictMCPConfig: true,
		BaseEnv:         baseEnv,
	}
	if h.opt.Extensions != nil {
		spec.Extensions = h.opt.Extensions(r.Context())
	}
	sess, err := adapter.Start(r.Context(), spec)
	if err != nil {
		_ = tunnel.Close()
		_ = evlog.Close()
		_ = os.Remove(logPath)
		_ = os.Remove(mcpPath)
		writeJSONResp(w, http.StatusBadGateway, Response{Error: err.Error()})
		return
	}

	pctx, cancelPump := context.WithCancel(context.Background())
	run := &hostedRun{
		id:         req.RunID,
		userID:     p.UserID,
		owner:      p.Owner,
		device:     p.Device,
		delegated:  p.Delegated,
		shadowDir:  shadowDir,
		logPath:    logPath,
		sess:       sess,
		evlog:      evlog,
		tunnel:     tunnel,
		cancelPump: cancelPump,
		lastActive: time.Now(),
		calls:      map[string]*callEntry{},
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		run.shutdown("宿主设备正在关闭")
		writeJSONResp(w, http.StatusServiceUnavailable, Response{Error: "宿主设备正在关闭"})
		return
	}
	if existing, dup := h.runs[req.RunID]; dup {
		h.mu.Unlock()
		run.shutdown("重复启动")
		if !existing.ownedBy(p) {
			writeJSONResp(w, http.StatusForbidden, Response{Error: "无权访问这个远端会话"})
			return
		}
		writeJSONResp(w, http.StatusOK, Response{OK: true, RunID: existing.id})
		return
	}
	h.runs[req.RunID] = run
	h.mu.Unlock()

	go run.pump(pctx)
	writeJSONResp(w, http.StatusOK, Response{OK: true, RunID: run.id})
}

func (h *Host) lookupRun(p auth.Principal, runID string) (*hostedRun, int, string) {
	h.mu.Lock()
	r := h.runs[runID]
	e, ended := h.ended[runID]
	h.mu.Unlock()
	if r == nil && ended {
		if !e.run.ownedBy(p) {
			return nil, http.StatusForbidden, "无权访问这个远端 Agent 会话"
		}
		return nil, http.StatusNotFound, e.reason
	}
	if r == nil {
		return nil, http.StatusNotFound, "找不到这个远端 Agent 会话"
	}
	if !r.ownedBy(p) {
		return nil, http.StatusForbidden, "无权访问这个远端 Agent 会话"
	}
	r.touch()
	return r, 0, ""
}

func (h *Host) handleCall(w http.ResponseWriter, r *http.Request, p auth.Principal, req Request) {
	run, status, msg := h.lookupRun(p, req.RunID)
	if run == nil {
		writeJSONResp(w, status, Response{Error: msg})
		return
	}
	if req.CallID == "" {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: "缺少 call_id"})
		return
	}
	run.mu.Lock()
	entry, seen := run.calls[req.CallID]
	if !seen {
		entry = &callEntry{done: make(chan struct{})}
		run.calls[req.CallID] = entry
	}
	run.mu.Unlock()
	if seen {
		select {
		case <-entry.done:
		case <-r.Context().Done():
			return
		}
		writeJSONResp(w, http.StatusOK, Response{OK: entry.res.ok, Error: entry.res.errMsg, Refused: entry.res.refused, Text: entry.res.text})
		return
	}
	// The first attempt runs to completion even if A disconnects, so its retry gets the real result.
	ctx := context.WithoutCancel(r.Context())
	var err error
	text := ""
	switch req.Method {
	case MethodSend:
		err = run.sess.Send(ctx, agent.UserInput{Text: req.Text})
	case MethodInterrupt:
		err = run.sess.Interrupt(ctx)
	case MethodSetModel:
		mc, ok := run.sess.(agent.ModelController)
		if !ok {
			err = &agent.RefusedError{Msg: "当前引擎不支持运行中切换模型"}
		} else {
			err = mc.SetModel(ctx, req.Model)
		}
	case MethodSetEffort:
		ec, ok := run.sess.(agent.EffortController)
		switch {
		case !ok:
			err = &agent.RefusedError{Msg: "当前引擎不支持运行中修改推理强度"}
		case !req.Effort.Valid():
			err = &agent.RefusedError{Msg: "不认识的推理强度"}
		default:
			err = ec.SetEffort(ctx, req.Effort)
		}
	case MethodSetPlanMode:
		pc, ok := run.sess.(agent.PlanController)
		if !ok {
			err = &agent.RefusedError{Msg: "当前引擎不支持规划模式"}
		} else {
			err = pc.SetPlanMode(ctx, req.Plan)
		}
	case MethodRespondPermission:
		err = run.sess.Respond(ctx, req.RequestID, req.Decision, req.Message, req.UpdatedInput)
	case MethodTitle:
		tl, ok := run.sess.(agent.Titler)
		if !ok {
			err = &agent.RefusedError{Msg: "当前引擎不支持起标题"}
			break
		}
		tctx, cancel := context.WithTimeout(ctx, titleTimeout)
		text, err = tl.Title(tctx, req.Text)
		cancel()
		if errors.Is(err, agent.ErrNoAnswer) {
			err = nil
		}
	default:
		err = fmt.Errorf("不支持的控制方法：%s", req.Method)
	}
	res := callResult{ok: err == nil, text: text}
	if err != nil {
		res.errMsg = err.Error()
		var refused *agent.RefusedError
		res.refused = errors.As(err, &refused)
	}
	entry.res = res
	close(entry.done)
	writeJSONResp(w, http.StatusOK, Response{OK: res.ok, Error: res.errMsg, Refused: res.refused, Text: res.text})
}

func (h *Host) handleReply(w http.ResponseWriter, r *http.Request, p auth.Principal, req Request) {
	run, status, msg := h.lookupRun(p, req.RunID)
	if run == nil {
		writeJSONResp(w, status, Response{Error: msg})
		return
	}
	if err := run.tunnel.Deliver(req.RequestID, MCPHTTPResponse{
		Status:      req.Status,
		ContentType: req.ContentType,
		Body:        req.Body,
	}); err != nil {
		writeJSONResp(w, http.StatusBadRequest, Response{Error: err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, Response{OK: true})
}

func (h *Host) handlePoll(w http.ResponseWriter, r *http.Request, p auth.Principal, req Request) {
	run, status, msg := h.lookupRun(p, req.RunID)
	if run == nil {
		writeJSONResp(w, status, Response{Error: msg})
		return
	}
	waitMS := req.WaitMS
	if waitMS <= 0 {
		waitMS = defaultPollWaitMS
	}
	if waitMS > maxPollWaitMS {
		waitMS = maxPollWaitMS
	}
	entries, next, closed, err := run.evlog.Read(r.Context(), req.Cursor, 0, time.Duration(waitMS)*time.Millisecond)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		writeJSONResp(w, http.StatusInternalServerError, Response{Error: err.Error()})
		return
	}
	writeJSONResp(w, http.StatusOK, Response{
		OK:         true,
		RunID:      run.id,
		Entries:    entries,
		NextCursor: next,
		Closed:     closed,
	})
}

func (h *Host) handleClose(w http.ResponseWriter, r *http.Request, p auth.Principal, req Request) {
	h.mu.Lock()
	run := h.runs[req.RunID]
	if run != nil && !run.ownedBy(p) {
		h.mu.Unlock()
		writeJSONResp(w, http.StatusForbidden, Response{Error: "无权关闭这个远端 Agent 会话"})
		return
	}
	delete(h.runs, req.RunID)
	h.mu.Unlock()
	if run != nil {
		run.shutdown("")
	}
	writeJSONResp(w, http.StatusOK, Response{OK: true})
}

// ownedBy: only the same user, through the same execution device and in the same capacity, may drive a run.
func (r *hostedRun) ownedBy(p auth.Principal) bool {
	return r.userID == p.UserID && r.device == p.Device && r.delegated == p.Delegated
}

func (r *hostedRun) touch() {
	r.mu.Lock()
	r.lastActive = time.Now()
	r.mu.Unlock()
}

func (r *hostedRun) pump(ctx context.Context) {
	for ev := range r.sess.Events() {
		if ev.Type == protocol.EventPermissionRequest {
			switch {
			case strings.HasPrefix(ev.Tool, mcpToolPrefix):
				// Execution device A enforces internal/policy and human approval inside rift_exec;
				// B only lets the CLI reach the local loopback tunnel.
				_ = r.sess.Respond(ctx, ev.RequestID, protocol.DecisionAllow, "", ev.Input)
				continue
			case ev.Tool == policy.AskUserQuestion || ev.Tool == policy.ExitPlanMode || ev.Tool == "EnterPlanMode":
				// Interactive user prompts forward to execution device A as normal permission requests.
			default:
				// Defense in depth: never allow any built-in host file/shell tool to execute on B.
				_ = r.sess.Respond(ctx, ev.RequestID, protocol.DecisionDeny, "远端托管模式禁止在宿主设备直接执行本地工具", nil)
				continue
			}
		}
		if name, ok := strings.CutPrefix(ev.Tool, mcpToolPrefix); ok && ev.Type == protocol.EventToolCall {
			ev.Tool = name
		}
		evCopy := ev
		_, _ = r.evlog.Append(LogEntry{Kind: EntryEvent, Event: &evCopy})
	}
	_, _ = r.evlog.Append(LogEntry{Kind: EntryClosed})
	_ = r.evlog.Close()
}

func (r *hostedRun) shutdown(reason string) {
	var ev protocol.Event
	if reason != "" {
		ev = protocol.Event{Type: protocol.EventError, Text: reason}
	}
	r.end(ev)
}

// end closes the run, telling its caller why with ev unless ev is empty.
func (r *hostedRun) end(ev protocol.Event) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()

	if ev.Type != "" {
		_, _ = r.evlog.Append(LogEntry{Kind: EntryEvent, Event: &ev})
	}
	_, _ = r.evlog.Append(LogEntry{Kind: EntryClosed, Error: ev.Text})
	r.cancelPump()
	_ = r.tunnel.Close()
	_ = r.sess.Close()
	_ = r.evlog.Close()
	_ = os.Remove(r.logPath)
	_ = os.Remove(strings.TrimSuffix(r.logPath, ".ndjson") + ".mcp.json")
}

func writeJSONResp(w http.ResponseWriter, status int, v Response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
