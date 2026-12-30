// Package agy drives Antigravity through `agy acp` (Agent Client Protocol, JSON-RPC 2.0 over stdio).
package agy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"rift/internal/agent"
	"rift/internal/agenttools"
	"rift/internal/policy"
	"rift/internal/protocol"
)

type Adapter struct {
	Bin string
	// Extensions gives what a task started with ctx would load; nil means agy's own installs only.
	Extensions func(ctx context.Context) *agent.Extensions
	// Unsupported says why this device cannot run agy, "" when it can; nil means it can.
	Unsupported func(protocol.AgentKind) string

	// Proxy sends agy out as the user set it for its login; nil leaves that to its environment.
	Proxy agent.ProxyEnv

	detect agent.DetectCache

	// records is held while DeleteRecord rewrites what agy stores for several conversations at once.
	records sync.Mutex
}

func New() *Adapter { return &Adapter{Bin: "agy"} }

func (a *Adapter) Kind() protocol.AgentKind { return protocol.AgentAntigravity }

// Card says what agy 1.6.5 was seen to do on 2026-12-30: it searches the web and writes to /tmp without asking.
func (a *Adapter) Card() protocol.AgentCard {
	asks := []protocol.AgentAct{protocol.ActCommand, protocol.ActWrite, protocol.ActReadOutside, protocol.ActMCP}
	return protocol.AgentCard{
		Name: "Antigravity", Company: "Google", Resumes: true, OpensFiles: true, RuleFiles: []string{"AGENTS.md", "GEMINI.md"},
		Asks:      map[protocol.PermissionMode][]protocol.AgentAct{protocol.PermissionAsk: asks, protocol.PermissionAuto: asks},
		KeepsKeys: true,
	}
}

// ForgetDetect drops the cached Detect answer, after an install or a sign-in changed what it would say.
func (a *Adapter) ForgetDetect() { a.detect.Forget() }

func (a *Adapter) Detect(ctx context.Context) protocol.AgentInfo { return a.detect.Get(ctx, a.probe) }

func (a *Adapter) probe(ctx context.Context) protocol.AgentInfo {
	if a.Unsupported != nil && a.Unsupported(a.Kind()) != "" {
		_, err := agent.LookPath(a.Bin)
		return protocol.AgentInfo{Kind: a.Kind(), Installed: err == nil}
	}
	v, ok := agent.CLIVersion(ctx, a.Bin)
	if !ok {
		return protocol.AgentInfo{Kind: a.Kind(), Installed: false}
	}
	info := protocol.AgentInfo{Kind: a.Kind(), Installed: true, Version: v}
	// It takes 3 seconds on an idle machine, and running out of time reads as signed out.
	pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if loggedIn, models := a.probeACP(pctx); loggedIn {
		info.LoggedIn = true
		info.Models = models
	}
	return info
}

// probeACP opens a conversation, the only way agy says who is signed in and with which models, in a throwaway home: agy
// keeps even an empty one for good (decision 0266).
func (a *Adapter) probeACP(ctx context.Context) (bool, []protocol.ModelInfo) {
	path, err := agent.LookPath(a.Bin)
	if err != nil {
		return false, nil
	}
	dir, err := os.MkdirTemp("", "rift-agy-")
	if err != nil {
		return false, nil
	}
	defer os.RemoveAll(dir)
	home, _ := os.UserHomeDir()
	if err := probeHome(dir, home); err != nil {
		return false, nil
	}
	cmd := exec.CommandContext(ctx, path, "acp", "--gemini-dir", dir)
	cmd.Dir = os.TempDir()
	defer a.environ(cmd, nil)()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false, nil
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, nil
	}
	if err := cmd.Start(); err != nil {
		return false, nil
	}
	s := newSession(cmd, stdin)
	go s.read(stdout)
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		<-s.done
	}()

	if err := s.initialize(ctx); err != nil {
		return false, nil
	}
	raw, err := s.call(ctx, "session/new", map[string]any{"cwd": os.TempDir(), "mcpServers": []any{}})
	if err != nil {
		return false, nil
	}
	var ns sessionNewResult
	if json.Unmarshal(raw, &ns) != nil || ns.SessionID == "" {
		return false, nil
	}
	return true, parseModels(ns.Models)
}

// environ gives cmd its environment, base or this process's own, with the way out the user set; release ends that.
func (a *Adapter) environ(cmd *exec.Cmd, base []string) (release func()) {
	if base != nil {
		cmd.Env = agent.WithPWD(base, cmd.Dir)
	}
	if a.Proxy == nil {
		return func() {}
	}
	vars, release := a.Proxy(cmd.Environ())
	if len(vars) > 0 {
		cmd.Env = agent.WithVars(cmd.Environ(), vars)
	}
	return release
}

// Start launches `agy acp`, performs initialize and either session/new or session/load.
func (a *Adapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	path, err := agent.LookPath(a.Bin)
	if err != nil {
		return nil, fmt.Errorf("本机没有安装 Antigravity (agy): %w: %w", agent.ErrNotInstalled, err)
	}
	args := []string{"acp"}
	notice := ""
	if spec.AgentHome != "" {
		x := spec.Extensions
		if x == nil {
			x = &agent.Extensions{HostAllowed: true}
		}
		home, _ := os.UserHomeDir()
		switch err := prepareHome(spec.AgentHome, home, x, rules(spec)); {
		case errors.Is(err, errNoLogin) && x.HostAllowed:
		case errors.Is(err, errNoLogin):
			// agy's own folder still works for whatever login it has; the user is told it loaded agy's own skills.
			notice = "agy 无法只加载 Rift 的技能，本次也加载了宿主机上 agy 自己装的技能和 MCP"
		case err != nil:
			return nil, err
		default:
			args = append(args, "--gemini-dir", spec.AgentHome)
		}
	}
	servers := servers(spec)
	cmd := exec.Command(path, args...)
	cmd.Dir = spec.Workdir
	release := a.environ(cmd, spec.BaseEnv)
	ended := false
	defer func() {
		if !ended {
			release()
		}
	}()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("agy stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("agy stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start agy acp: %w", err)
	}
	gone := spec.Began(cmd.Process.Pid)
	s := newSession(cmd, stdin)
	ended = true
	go func() {
		<-s.done
		gone()
		release()
	}()
	if notice != "" {
		s.events <- protocol.Event{Type: protocol.EventNotice, Text: notice}
	}
	go s.read(stdout)

	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := s.initialize(initCtx); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("agy initialize: %w", err)
	}

	if spec.Resume && spec.SessionID != "" {
		s.mu.Lock()
		s.loading = true
		s.mu.Unlock()
		_, err := s.call(initCtx, "session/load", map[string]any{
			"sessionId":  spec.SessionID,
			"cwd":        spec.Workdir,
			"mcpServers": servers,
		})
		s.mu.Lock()
		s.loading = false
		s.sessionID = spec.SessionID
		s.mu.Unlock()
		if err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("agy session/load: %w", err)
		}
	} else {
		raw, err := s.call(initCtx, "session/new", map[string]any{
			"cwd":        spec.Workdir,
			"mcpServers": servers,
		})
		if err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("agy session/new: %w", err)
		}
		var ns sessionNewResult
		if err := json.Unmarshal(raw, &ns); err != nil || ns.SessionID == "" {
			_ = s.Close()
			return nil, errors.New("agy session/new 未返回 sessionId")
		}
		s.mu.Lock()
		s.sessionID = ns.SessionID
		s.mu.Unlock()
	}

	if spec.Model != "" {
		_ = s.SetModel(initCtx, spec.Model)
	}
	// A resumed session keeps agy's last mode; align it with the task's stored plan_mode.
	if spec.Plan {
		_ = s.SetPlanMode(initCtx, true)
	} else if spec.Resume {
		_ = s.SetPlanMode(initCtx, false)
	}
	return s, nil
}

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type sessionNewResult struct {
	SessionID string        `json:"sessionId"`
	Models    sessionModels `json:"models"`
}

type sessionModels struct {
	CurrentModelID  string `json:"currentModelId"`
	AvailableModels []struct {
		ModelID     string `json:"modelId"`
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"availableModels"`
}

func parseModels(m sessionModels) []protocol.ModelInfo {
	var out []protocol.ModelInfo
	seen := map[string]bool{}
	for _, x := range m.AvailableModels {
		id := x.ModelID
		if id == "" {
			id = x.ID
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := x.Name
		if name == "" {
			name = id
		}
		out = append(out, protocol.ModelInfo{ID: id, Name: name, Description: x.Description})
	}
	if m.CurrentModelID != "" && !seen[m.CurrentModelID] {
		out = append(out, protocol.ModelInfo{ID: m.CurrentModelID, Name: m.CurrentModelID})
	}
	return out
}

type permOption struct {
	OptionID string `json:"optionId"`
	Kind     string `json:"kind"`
}

type pendingPerm struct {
	rpcID   json.RawMessage
	options []permOption
}

type session struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan protocol.Event
	done   chan struct{}
	// ending is closed before events is, and emitMu held to close events, so that a turn still winding down when the
	// process exits does not send on a closed channel.
	ending chan struct{}
	emitMu sync.RWMutex

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int
	reqSeq  int
	// sessionID is assigned by agy in session/new (or passed in session/load).
	sessionID string
	loading   bool
	closed    bool
	turnText  strings.Builder
	// thinkText is the stretch of thinking still open; it closes when the reply or a tool call starts, or the turn ends.
	thinkText strings.Builder
	calls     map[string]chan rpcMsg
	pending   map[string]pendingPerm
}

func newSession(cmd *exec.Cmd, stdin io.WriteCloser) *session {
	return &session{
		cmd:     cmd,
		stdin:   stdin,
		events:  make(chan protocol.Event, 256),
		done:    make(chan struct{}),
		ending:  make(chan struct{}),
		calls:   map[string]chan rpcMsg{},
		pending: map[string]pendingPerm{},
	}
}

func (s *session) Events() <-chan protocol.Event { return s.events }
func (s *session) Done() <-chan struct{}         { return s.done }

func (s *session) SessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID
}

func (s *session) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal acp: %w", err)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.stdin.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("write to agy: %w", agent.ErrClosed)
	}
	return nil
}

func (s *session) initialize(ctx context.Context) error {
	_, err := s.call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false},
	})
	return err
}

func (s *session) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan rpcMsg, 1)
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	idKey := fmt.Sprint(id)
	s.calls[idKey] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.calls, idKey)
		s.mu.Unlock()
	}()
	if err := s.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			msg := m.Error.Message
			if msg == "" {
				msg = fmt.Sprintf("agy 拒绝了 %s（%d）", method, m.Error.Code)
			}
			return nil, &agent.RefusedError{Msg: msg}
		}
		return m.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.done:
		return nil, agent.ErrClosed
	}
}

func (s *session) emit(ev protocol.Event) {
	s.emitMu.RLock()
	defer s.emitMu.RUnlock()
	select {
	case <-s.ending:
		return
	default:
	}
	select {
	case s.events <- ev:
	case <-s.ending:
	}
}

func (s *session) read(stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m rpcMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			s.handleAgentRequest(m)
		case m.Method == "session/update":
			s.handleUpdate(m.Params)
		case m.Method == "" && len(m.ID) > 0:
			idKey := strings.Trim(string(m.ID), `"`)
			s.mu.Lock()
			ch := s.calls[idKey]
			delete(s.calls, idKey)
			s.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	if sc.Err() != nil {
		_ = s.cmd.Process.Kill()
	}
	err := s.cmd.Wait()
	s.mu.Lock()
	closed := s.closed
	expired := make([]string, 0, len(s.pending))
	for id := range s.pending {
		expired = append(expired, id)
	}
	s.pending = map[string]pendingPerm{}
	s.mu.Unlock()
	for _, id := range expired {
		s.events <- protocol.Event{Type: protocol.EventPermissionResolved, RequestID: id, Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByExpiry}
	}
	if !closed {
		s.events <- protocol.Event{Type: protocol.EventError, Text: exitText(err), Broke: protocol.BrokeExit}
	}
	close(s.ending)
	s.emitMu.Lock()
	close(s.events)
	s.emitMu.Unlock()
	close(s.done)
}

func exitText(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf("Antigravity 意外退出（退出码 %d）", ee.ExitCode())
	}
	if err != nil {
		return "Antigravity 意外退出"
	}
	return "Antigravity 已退出"
}

func (s *session) handleAgentRequest(m rpcMsg) {
	if m.Method != "session/request_permission" {
		_ = s.write(map[string]any{
			"jsonrpc": "2.0",
			"id":      m.ID,
			"error":   map[string]any{"code": -32601, "message": "unsupported client method"},
		})
		return
	}
	var p struct {
		ToolCall struct {
			ToolCallID string         `json:"toolCallId"`
			Name       string         `json:"name"`
			Title      string         `json:"title"`
			Kind       string         `json:"kind"`
			Args       map[string]any `json:"args"`
			RawInput   map[string]any `json:"rawInput"`
		} `json:"toolCall"`
		Options []permOption `json:"options"`
	}
	_ = json.Unmarshal(m.Params, &p)
	rawArgs := p.ToolCall.Args
	if len(rawArgs) == 0 {
		rawArgs = p.ToolCall.RawInput
	}
	tool, input := normalizeTool(p.ToolCall.Name, p.ToolCall.Kind, rawArgs)
	s.mu.Lock()
	s.reqSeq++
	reqID := fmt.Sprintf("agy_perm_%d", s.reqSeq)
	s.pending[reqID] = pendingPerm{rpcID: m.ID, options: p.Options}
	s.mu.Unlock()

	ev := protocol.Event{
		Type:      protocol.EventPermissionRequest,
		RequestID: reqID,
		Tool:      tool,
		ToolUseID: p.ToolCall.ToolCallID,
		Input:     input,
	}
	if tool == "Bash" {
		if cmd, _ := input["command"].(string); cmd != "" {
			ev.SuggestedPrefix = policy.SuggestPrefix(cmd)
		}
	}
	s.emit(ev)
}

func (s *session) handleUpdate(raw json.RawMessage) {
	s.mu.Lock()
	loading := s.loading
	s.mu.Unlock()
	if loading {
		return
	}
	var p struct {
		Update struct {
			SessionUpdate string          `json:"sessionUpdate"`
			ToolCallID    string          `json:"toolCallId"`
			Name          string          `json:"name"`
			Kind          string          `json:"kind"`
			Status        string          `json:"status"`
			Args          map[string]any  `json:"args"`
			RawInput      map[string]any  `json:"rawInput"`
			Content       json.RawMessage `json:"content"`
			CurrentModeID string          `json:"currentModeId"`
			Title         string          `json:"title"`
		} `json:"update"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	u := p.Update
	switch u.SessionUpdate {
	case "current_mode_update":
		s.emit(protocol.Event{Type: protocol.EventPlanMode, PlanMode: u.CurrentModeID == "plan"})
	case "session_info_update":
		if u.Title != "" {
			s.emit(protocol.Event{Type: protocol.EventTitle, Text: u.Title})
		}
	case "agent_thought_chunk":
		var c struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(u.Content, &c) == nil && c.Text != "" {
			s.mu.Lock()
			s.thinkText.WriteString(c.Text)
			s.mu.Unlock()
			s.emit(protocol.Event{Type: protocol.EventThinkingDelta, Text: c.Text})
		}
	case "agent_message_chunk":
		var c struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(u.Content, &c) == nil && c.Text != "" {
			s.closeThinking()
			s.mu.Lock()
			s.turnText.WriteString(c.Text)
			s.mu.Unlock()
			s.emit(protocol.Event{Type: protocol.EventTextDelta, Text: c.Text})
		}
	case "tool_call":
		s.closeThinking()
		rawArgs := u.Args
		if len(rawArgs) == 0 {
			rawArgs = u.RawInput
		}
		tool, input := normalizeTool(u.Name, u.Kind, rawArgs)
		s.emit(protocol.Event{
			Type:      protocol.EventToolCall,
			Tool:      tool,
			ToolUseID: u.ToolCallID,
			Input:     input,
		})
	case "tool_call_update":
		if u.Status == "completed" || u.Status == "failed" {
			s.emit(protocol.Event{
				Type:      protocol.EventToolResult,
				ToolUseID: u.ToolCallID,
				Text:      extractUpdateText(u.Content),
				IsError:   u.Status == "failed",
			})
		}
	}
}

func extractUpdateText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var arr []struct {
		Text    string `json:"text"`
		Content *struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &arr) == nil {
		var parts []string
		for _, item := range arr {
			if item.Text != "" {
				parts = append(parts, item.Text)
			} else if item.Content != nil && item.Content.Text != "" {
				parts = append(parts, item.Content.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	var obj struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Text
	}
	return ""
}

// normalizeTool maps agy ACP tool names/fields to Rift's canonical names so internal/policy applies uniformly.
func normalizeTool(name, kind string, args map[string]any) (string, map[string]any) {
	out := map[string]any{}
	maps.Copy(out, args)
	lower := strings.ToLower(name)
	switch {
	// Before the kinds: agy gives MCP calls the same kind as shell commands, and they have no command to show.
	case lower == "call_mcp_tool":
		if tool, _ := out["ToolName"].(string); out["ServerName"] == agenttools.ServerName {
			return "mcp__" + agenttools.ServerName + "__" + tool, argumentsOf(out)
		}
		return name, out
	case lower == "run_command" || lower == "bash" || lower == "shell" || lower == "execute_command" || kind == "execute":
		if _, ok := out["command"]; !ok {
			for _, k := range []string{"CommandLine", "commandLine", "cmd"} {
				if v, ok := out[k].(string); ok && v != "" {
					out["command"] = v
					break
				}
			}
		}
		return "Bash", out
	case lower == "read_file" || lower == "view_file" || lower == "read":
		copyFirstString(out, "file_path", "Path", "AbsolutePath", "path", "TargetFile")
		return "Read", out
	case lower == "write_file" || lower == "write_to_file" || lower == "write":
		copyFirstString(out, "file_path", "Path", "TargetFile", "path")
		return "Write", out
	case lower == "edit_file" || lower == "replace_file_content" || lower == "multi_replace_file_content" || lower == "edit":
		copyFirstString(out, "file_path", "Path", "TargetFile", "path")
		return "Edit", out
	case lower == "list_dir" || lower == "ls":
		copyFirstString(out, "path", "DirectoryPath", "Path")
		return "LS", out
	case lower == "grep_search" || lower == "grep":
		copyFirstString(out, "path", "SearchPath", "Path")
		return "Grep", out
	case lower == "find_by_name" || lower == "glob":
		copyFirstString(out, "path", "SearchDirectory", "Path")
		return "Glob", out
	default:
		if name == "" {
			return kind, out
		}
		return name, out
	}
}

// argumentsOf is what an MCP call passes its tool, as the tool itself would name it.
func argumentsOf(call map[string]any) map[string]any {
	if args, ok := call["Arguments"].(map[string]any); ok {
		return args
	}
	return map[string]any{}
}

func copyFirstString(m map[string]any, dst string, srcs ...string) {
	if v, ok := m[dst].(string); ok && v != "" {
		return
	}
	for _, k := range srcs {
		if v, ok := m[k].(string); ok && v != "" {
			m[dst] = v
			return
		}
	}
}

// closeThinking sends the whole open stretch of thinking, if any, so clients replace its deltas.
func (s *session) closeThinking() {
	s.mu.Lock()
	t := s.thinkText.String()
	s.thinkText.Reset()
	s.mu.Unlock()
	if t != "" {
		s.emit(protocol.Event{Type: protocol.EventThinking, Text: t})
	}
}

func (s *session) Send(ctx context.Context, in agent.UserInput) error {
	text := agent.TextWithFiles(in)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return agent.ErrClosed
	}
	sid := s.sessionID
	s.turnText.Reset()
	s.thinkText.Reset()
	s.mu.Unlock()

	go func() {
		raw, err := s.call(context.Background(), "session/prompt", map[string]any{
			"sessionId": sid,
			"prompt":    []map[string]any{{"type": "text", "text": text}},
		})
		s.closeThinking()
		s.mu.Lock()
		full := s.turnText.String()
		s.turnText.Reset()
		s.mu.Unlock()
		if full != "" {
			s.emit(protocol.Event{Type: protocol.EventAssistantText, Text: full})
		}
		if err != nil {
			if !errors.Is(err, agent.ErrClosed) {
				s.emit(protocol.Event{Type: protocol.EventError, Text: err.Error()})
				s.emit(protocol.Event{Type: protocol.EventTurnDone, IsError: true, Text: err.Error()})
			}
			return
		}
		var res struct {
			StopReason string `json:"stopReason"`
		}
		_ = json.Unmarshal(raw, &res)
		// agy reports upstream API errors (e.g. 404) as a text chunk prefixed with "⚠" (agent-integration.md §7.1).
		if strings.HasPrefix(strings.TrimSpace(full), "⚠") {
			s.emit(protocol.Event{Type: protocol.EventError, Text: strings.TrimSpace(full)})
			s.emit(protocol.Event{Type: protocol.EventTurnDone, IsError: true, Text: strings.TrimSpace(full)})
			return
		}
		isErr := res.StopReason == "cancelled" || res.StopReason == "error"
		s.emit(protocol.Event{Type: protocol.EventTurnDone, IsError: isErr})
	}()
	return nil
}

func (s *session) Respond(ctx context.Context, requestID string, d protocol.Decision, message string, updatedInput map[string]any) error {
	s.mu.Lock()
	p, ok := s.pending[requestID]
	delete(s.pending, requestID)
	s.mu.Unlock()
	if !ok {
		return agent.ErrUnknownRequest
	}
	kinds := []string{"reject_once", "reject_always"}
	if d == protocol.DecisionAllow {
		kinds = []string{"allow_once", "allow_always"}
	}
	var optID string
	for _, k := range kinds {
		for _, o := range p.options {
			if o.Kind == k {
				optID = o.OptionID
				break
			}
		}
		if optID != "" {
			break
		}
	}
	if optID == "" {
		return s.write(map[string]any{
			"jsonrpc": "2.0",
			"id":      p.rpcID,
			"error":   map[string]any{"code": -32603, "message": "no matching permission option"},
		})
	}
	return s.write(map[string]any{
		"jsonrpc": "2.0",
		"id":      p.rpcID,
		"result":  map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optID}},
	})
}

func (s *session) Interrupt(ctx context.Context) error {
	s.mu.Lock()
	sid := s.sessionID
	s.mu.Unlock()
	return s.write(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/cancel",
		"params":  map[string]any{"sessionId": sid},
	})
}

func (s *session) SetModel(ctx context.Context, model string) error {
	s.mu.Lock()
	sid := s.sessionID
	s.mu.Unlock()
	_, err := s.call(ctx, "session/set_model", map[string]any{"sessionId": sid, "modelId": model})
	return err
}

func (s *session) SetPlanMode(ctx context.Context, on bool) error {
	mode := "default"
	if on {
		mode = "plan"
	}
	s.mu.Lock()
	sid := s.sessionID
	s.mu.Unlock()
	_, err := s.call(ctx, "session/set_mode", map[string]any{"sessionId": sid, "modeId": mode})
	return err
}

func (s *session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		<-s.done
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.done
	}
	return nil
}
