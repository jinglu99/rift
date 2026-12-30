// Package claude drives Claude Code through its stream-json CLI protocol.
package claude

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

type Adapter struct {
	Bin string
	// Extensions is what this device gives Claude now, for the slash command list; nil leaves Claude's own setup.
	Extensions func(ctx context.Context) *agent.Extensions
	// AbortGrace is how long a turn ended for a rejected key may take to stop before the process is closed; 0 means 5s.
	AbortGrace time.Duration
	// Proxy sends a Claude Code that uses its own login out as the user set it; nil leaves that to its environment.
	Proxy agent.ProxyEnv
	// Startup is this device's startup script for Claude Code, which Detect does not run; nil is none.
	Startup func() string

	detect   agent.DetectCache
	programs programs
	// told is, by conversation, the last notice about its project's settings, so a restart does not repeat it.
	told sync.Map
}

func New() *Adapter { return &Adapter{Bin: "claude"} }

func (a *Adapter) Kind() protocol.AgentKind { return protocol.AgentClaudeCode }

// Card leaves AcrossSources out: whether a conversation begun with a login goes on with a provider is not tried yet.
func (a *Adapter) Card() protocol.AgentCard {
	return protocol.AgentCard{
		Name: "Claude Code", Company: "Anthropic", Resumes: true, OpensFiles: true, RuleFiles: []string{"CLAUDE.md"},
		Asks:      map[protocol.PermissionMode][]protocol.AgentAct{protocol.PermissionAsk: protocol.AllActs, protocol.PermissionAuto: protocol.AllActs},
		KeepsKeys: true, Rewinds: true, Forks: true, Efforts: true,
	}
}

// ForgetDetect drops the cached Detect answer, after an install or a sign-in changed what it would say.
func (a *Adapter) ForgetDetect() { a.detect.Forget() }

func (a *Adapter) RenewDetect(ctx context.Context) { a.detect.Renew(ctx, a.probe) }

func (a *Adapter) Detect(ctx context.Context) protocol.AgentInfo { return a.detect.Get(ctx, a.probe) }

func (a *Adapter) probe(ctx context.Context) protocol.AgentInfo {
	v, ok := agent.CLIVersion(ctx, a.Bin)
	if !ok {
		return protocol.AgentInfo{Kind: a.Kind(), Installed: false}
	}
	info := protocol.AgentInfo{Kind: a.Kind(), Installed: true, Version: v}
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if res, err := a.ask(pctx, "", nil, true); err == nil {
		info.LoggedIn = res.LoggedIn
		info.Models = res.Models
		info.SendsTo = res.SendsTo
		if info.SendsTo == nil && a.Startup != nil && picksCloud(a.Startup()) {
			info.SendsTo = &protocol.Recipient{}
		}
	}
	return info
}

// BuildEnv constructs cmd.Env for Claude Code.
// On OAuth subscription runs (!spec.CustomProvider), ANTHROPIC_BASE_URL is strictly forbidden (decision 0071).
func BuildEnv(base []string, spec agent.SessionSpec) ([]string, error) {
	if !spec.CustomProvider {
		for _, kv := range spec.Env {
			k, _, _ := strings.Cut(kv, "=")
			switch strings.ToUpper(k) {
			case "ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN":
				return nil, fmt.Errorf("OAuth 订阅模式禁止设置 %s", k)
			}
		}
		out := make([]string, 0, len(base)+len(spec.Env)+1)
		for _, kv := range base {
			k, _, _ := strings.Cut(kv, "=")
			if strings.EqualFold(k, "ANTHROPIC_BASE_URL") || k == checkpointEnv || k == hostKeepsRoute || k == hostKeptEnv {
				continue
			}
			out = append(out, kv)
		}
		return append(agent.WithVars(append(out, spec.Env...), spec.Proxy), checkpointEnv+"=1", hostKeepsRoute+"=1"), nil
	}
	overrides := map[string]string{}
	for _, kv := range spec.Env {
		k, v, _ := strings.Cut(kv, "=")
		if v != "" {
			overrides[strings.ToUpper(k)] = kv
		}
	}
	if overrides["ANTHROPIC_BASE_URL"] == "" || overrides["ANTHROPIC_API_KEY"] == "" {
		return nil, fmt.Errorf("模型供应商缺少服务地址或密钥")
	}
	out := make([]string, 0, len(base)+len(spec.Env))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		// Either would let Claude Code send the user's own login to the provider's endpoint.
		case "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_AUTH_TOKEN":
			continue
		case providerKeyEnv, checkpointEnv, hostKeepsRoute, hostKeptEnv:
			continue
		}
		if _, replaced := overrides[strings.ToUpper(k)]; replaced {
			continue
		}
		out = append(out, kv)
	}
	for _, kv := range spec.Env {
		// Claude Code copies settings.json env over its own, so ANTHROPIC_API_KEY would lose to a key there; apiKeyHelper reads this name instead.
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "ANTHROPIC_API_KEY") {
			kv = providerKeyEnv + "=" + v
		}
		out = append(out, kv)
	}
	return append(out, checkpointEnv+"=1", hostKeepsRoute+"=1"), nil
}

// checkpointEnv makes Claude Code back up each file before its edit and write tools change it, so rewind_files can put
// the files back to how they were at a user message.
const checkpointEnv = "CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING"

// providerKeyEnv carries a provider run's key to the apiKeyHelper set in settingsJSON.
const providerKeyEnv = "RIFT_PROVIDER_API_KEY"

// settingsJSON is passed with --settings, which outranks the user's and project's settings.json.
func settingsJSON(spec agent.SessionSpec) string { return settingsWith(spec, kept{}) }

func settingsWith(spec agent.SessionSpec, k kept) string {
	// Otherwise Claude approves commands by itself while planning, bypassing riftd's permission modes.
	s := map[string]any{"useAutoModeDuringPlan": false}
	// One map for all of them: a proxy set here must not put aside what is held against the project's settings.
	env := map[string]string{}
	maps.Copy(env, k.env)
	for _, key := range k.keys {
		s[key] = ""
	}
	if spec.CustomProvider {
		// A settings.json env could point a provider run elsewhere, swap in another key or bring back the user's login.
		// The empty ANTHROPIC_API_KEY hands the key to apiKeyHelper, which reads it from the process env so it stays off the command line.
		env["ANTHROPIC_API_KEY"], env["ANTHROPIC_AUTH_TOKEN"], env["CLAUDE_CODE_OAUTH_TOKEN"] = "", "", ""
		for _, kv := range spec.Env {
			switch k, v, _ := strings.Cut(kv, "="); k {
			case "ANTHROPIC_BASE_URL", "NO_PROXY", "no_proxy":
				env[k] = v
			}
		}
		s["apiKeyHelper"] = "printenv " + providerKeyEnv
	}
	// Claude Code puts the env of the user's settings.json over its own, so a proxy there would win.
	for _, kv := range spec.Proxy {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if len(env) > 0 {
		s["env"] = env
	}
	perms := map[string]any{}
	if len(spec.AskCommands) > 0 {
		// Claude Code runs what the user's settings allow without a word to riftd; an ask rule goes before those.
		ask := make([]string, len(spec.AskCommands))
		for i, c := range spec.AskCommands {
			ask[i] = "Bash(" + c + ":*)"
		}
		perms["ask"] = ask
	}
	if keep := spec.Guard.Patterns(); len(keep) > 0 {
		// Those commands that plainly name a file are held to these as well, and it searches around them.
		var deny []string
		for _, p := range keep {
			deny = append(deny, "Read(/"+p+")", "Edit(/"+p+")")
		}
		perms["deny"] = deny
	}
	if len(perms) > 0 {
		s["permissions"] = perms
	}
	if spec.OwnMemoryOff {
		// Two memories would drift apart, and only Rift's reaches the user's other devices.
		s["autoMemoryEnabled"] = false
	}
	hostOverrides(s, spec)
	b, _ := json.Marshal(s)
	return string(b)
}

// Args builds the CLI arguments for Claude Code stream-json mode.
func Args(spec agent.SessionSpec) []string { return buildArgs(spec, prepared{}) }

// buildArgs adds the files prepare generated for spec.Extensions.
func buildArgs(spec agent.SessionSpec, p prepared) []string {
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--permission-prompt-tool", "stdio", "--include-partial-messages",
		"--settings", p.settings(spec)}
	switch {
	case spec.ForkFrom != "":
		args = append(args, "--resume", spec.ForkFrom, "--fork-session", "--resume-session-at", spec.ForkAt, "--session-id", spec.SessionID)
	case spec.Resume:
		args = append(args, "--resume", spec.SessionID)
	default:
		args = append(args, "--session-id", spec.SessionID)
	}
	if spec.Model != "" {
		args = append(args, "--model", spec.Model)
	}
	if spec.Effort != "" {
		args = append(args, "--effort", string(spec.Effort))
	}
	if len(spec.DisallowedTools) > 0 {
		args = append(args, "--disallowedTools", strings.Join(spec.DisallowedTools, ","))
	}
	// The file has no limit where a server's instructions are cut near 4000 characters.
	if spec.Brief != "" {
		args = append(args, "--append-system-prompt-file", spec.Brief)
	}
	// --mcp-config takes several configs after one flag: riftd's agent tools file, then the remote tool tunnel.
	var mcp []string
	if spec.ToolsConfig != "" {
		mcp = append(mcp, spec.ToolsConfig)
	}
	if spec.MCPConfig != "" {
		mcp = append(mcp, spec.MCPConfig)
	}
	mcp = append(mcp, extensionMCP(spec, p)...)
	if len(mcp) > 0 {
		args = append(append(args, "--mcp-config"), mcp...)
	}
	if spec.StrictMCPConfig || hidesHost(spec) {
		args = append(args, "--strict-mcp-config")
	}
	if p.pluginDir != "" {
		args = append(args, "--plugin-dir", p.pluginDir)
	}
	// Claude keeps the mode with the conversation; riftd's stored mode wins on resume.
	mode := "default"
	if spec.Plan {
		mode = "plan"
	}
	return append(args, "--permission-mode", mode)
}

func (a *Adapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	path, err := agent.LookPath(a.Bin)
	if err != nil {
		return nil, fmt.Errorf("本机没有安装 Claude Code: %w: %w", agent.ErrNotInstalled, err)
	}
	cmd := exec.Command(path)
	cmd.Dir = spec.Workdir
	// cmd.Environ, unlike os.Environ, points PWD at Dir, which an explicit cmd.Env would otherwise leave stale.
	base := cmd.Environ()
	if spec.BaseEnv != nil {
		base = agent.WithPWD(spec.BaseEnv, spec.Workdir)
	}
	prep, err := a.prepare(&spec, path, base)
	if err != nil {
		return nil, err
	}
	if prep.route.clash {
		prep, err = a.settle(ctx, &spec, path, base, prep)
		if err != nil {
			return nil, err
		}
	}
	cmd.Args = append(cmd.Args, buildArgs(spec, prep)...)
	cmd.Env = prep.env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		prep.cleanup()
		return nil, fmt.Errorf("claude stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		prep.cleanup()
		return nil, fmt.Errorf("claude stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		prep.cleanup()
		return nil, fmt.Errorf("start claude: %w", err)
	}
	gone := spec.Began(cmd.Process.Pid)
	s := &session{
		cmd:     cmd,
		stdin:   stdin,
		events:  make(chan protocol.Event, 256),
		done:    make(chan struct{}),
		pending: map[string]map[string]any{},
		replies: map[string]chan controlReply{},
		plan:    spec.Plan,
		custom:  spec.CustomProvider,

		abortGrace: a.AbortGrace,
	}
	s.hostSkills = hiddenSkills(spec)
	if s.abortGrace == 0 {
		s.abortGrace = 5 * time.Second
	}
	if last, _ := a.told.Swap(spec.SessionID, prep.route.notice); prep.route.notice != "" && last != prep.route.notice {
		s.events <- protocol.Event{Type: protocol.EventNotice, Text: prep.route.notice}
	}
	keeps, _ := a.programs.keeps(path)
	hello := make(chan controlReply, 1)
	s.replies[initializeID] = hello
	go func() {
		select {
		case r := <-hello:
			var said struct {
				Capabilities []string `json:"capabilities"`
			}
			if r.Subtype != "success" || json.Unmarshal(r.Response, &said) != nil {
				return
			}
			// Started as one that leaves the project's settings aside, and it does not: the next start holds them off.
			if !a.programs.learn(path, said.Capabilities) && keeps {
				_ = cmd.Process.Kill()
			}
		case <-s.done:
		}
	}()
	go s.read(stdout)
	// The generated plugin and MCP files are needed for as long as this process runs.
	go func() {
		<-s.done
		gone()
		prep.cleanup()
	}()
	if err := s.control("initialize", map[string]any{"hooks": initHooks}); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// initializeID is the id of a session's first control request.
const initializeID = "riftd_1"

// settle is for a project that would replace a credential the user has in their own settings: only a Claude Code that
// leaves the project's settings aside can start there, so one that has not said whether it does is asked.
func (a *Adapter) settle(ctx context.Context, spec *agent.SessionSpec, path string, base []string, prep prepared) (prepared, error) {
	prep.cleanup()
	if _, known := a.programs.keeps(path); !known {
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, _ = a.probeInit(pctx, "", nil)
	}
	prep, err := a.prepare(spec, path, base)
	if err == nil && prep.route.clash {
		prep.cleanup()
		return prep, errors.New("这个项目的设置想换掉你自己设的凭证，这台设备上的 Claude Code 版本太旧，拦不住，所以没有启动。请先升级 Claude Code")
	}
	return prep, err
}

// Claude enters plan mode without asking; the hook makes EnterPlanMode a permission request riftd decides.
const enterPlanHook = "riftd_enter_plan"

var initHooks = map[string]any{"PreToolUse": []map[string]any{{"matcher": "EnterPlanMode", "hookCallbackIds": []string{enterPlanHook}}}}

type session struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan protocol.Event
	done   chan struct{}

	mu      sync.Mutex
	nextID  int
	pending map[string]map[string]any // permission request id -> tool input
	replies map[string]chan controlReply
	closed  bool
	exitErr error
	// hostSkills are the user skills --settings switched off; seen in an init they mean this Claude ignores that.
	hostSkills  map[string]bool
	staleWarned bool
	plan        bool // the mode last reported, so the mode Claude repeats in every init is passed on once
	custom      bool // a third-party provider run, whose authentication failures are about the provider's key

	abortGrace  time.Duration
	authRetries int  // consecutive retries the model service refused for the key or login
	rejected    bool // the process is being ended for a refused key or login; what Claude still says is dropped
}

func (s *session) Events() <-chan protocol.Event { return s.events }
func (s *session) Done() <-chan struct{}         { return s.done }

func (s *session) read(stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var last lastMessage
	var inputs toolInputs
	lost := false
	for sc.Scan() {
		if id, r, ok := parseControlReply(sc.Bytes()); ok {
			s.deliver(id, r)
			continue
		}
		if id, ok := parseHookCallback(sc.Bytes()); ok {
			s.askHook(id)
			continue
		}
		if ev, ok := s.staleOverrides(sc.Bytes()); ok {
			s.events <- ev
		}
		for _, ev := range parseLine(sc.Bytes(), s.custom) {
			inputs.pass(&ev)
			lost = lost || ev.Type == protocol.EventError && ev.Text == lostText
			if ev, ok := s.screen(last.pass(ev)); ok && s.track(ev) {
				s.events <- ev
			}
		}
	}
	if sc.Err() != nil {
		// Nobody drains stdout any more, so the CLI would block on its next write.
		_ = s.cmd.Process.Kill()
	}
	err := s.cmd.Wait()
	s.mu.Lock()
	closed := s.closed
	expired := make([]string, 0, len(s.pending))
	for id := range s.pending {
		expired = append(expired, id)
	}
	s.pending = map[string]map[string]any{}
	s.mu.Unlock()
	for _, id := range expired {
		s.events <- protocol.Event{Type: protocol.EventPermissionResolved, RequestID: id, Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByExpiry}
	}
	// That it is gone with its record says nothing more.
	if !closed && !lost {
		s.events <- protocol.Event{Type: protocol.EventError, Text: exitText(err), Broke: protocol.BrokeExit}
	}
	close(s.events)
	close(s.done)
}

func exitText(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Sprintf("Claude Code 意外退出（退出码 %d）", ee.ExitCode())
	}
	if err != nil {
		return "Claude Code 意外退出"
	}
	return "Claude Code 已退出"
}

// screen ends a turn whose key or login the model service refuses, instead of letting Claude Code retry
// it for minutes (decision 0085). The turn ends with the process: the next turn starts a new one, with the
// key or login as it is by then. false drops an event; after a refusal that is everything Claude still says.
func (s *session) screen(ev protocol.Event) (protocol.Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.rejected:
		if ev.Type == protocol.EventTurnDone {
			go s.Close()
		}
		return ev, false
	case ev.Type == protocol.EventTurnDone:
		s.authRetries = 0
		return ev, true
	case ev.Type != protocol.EventAPIRetry:
		return ev, true
	case ev.HTTPStatus != http.StatusUnauthorized && ev.HTTPStatus != http.StatusForbidden:
		s.authRetries = 0
		return ev, true
	}
	s.authRetries++
	// On a subscription Claude Code answers the first 401 by refreshing its OAuth token; a second one stays refused.
	if !s.custom && s.authRetries < 2 {
		return ev, true
	}
	s.rejected = true
	go s.abort()
	return protocol.Event{Type: protocol.EventError, Text: errorText("authentication_failed", nil, s.custom)}, true
}

// abort interrupts the turn like the stop button does; screen closes the process once the turn has ended,
// abort closes it if that takes too long.
func (s *session) abort() {
	if err := s.control("interrupt", nil); err != nil {
		_ = s.Close()
		return
	}
	select {
	case <-s.done:
	case <-time.After(s.abortGrace):
		_ = s.Close()
	}
}

// track records pending requests and the plan mode; false drops an event that repeats the known mode.
func (s *session) track(ev protocol.Event) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev.Type {
	case protocol.EventPlanMode:
		if ev.PlanMode == s.plan {
			return false
		}
		s.plan = ev.PlanMode
	case protocol.EventPermissionRequest:
		s.pending[ev.RequestID] = ev.Input
	case protocol.EventPermissionResolved:
		delete(s.pending, ev.RequestID)
	}
	return true
}

func (s *session) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if _, err := s.stdin.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("write to claude: %w", agent.ErrClosed)
	}
	return nil
}

func (s *session) control(subtype string, extra map[string]any) error {
	s.mu.Lock()
	s.nextID++
	id := fmt.Sprintf("riftd_%d", s.nextID)
	s.mu.Unlock()
	req := map[string]any{"subtype": subtype}
	maps.Copy(req, extra)
	return s.write(map[string]any{"type": "control_request", "request_id": id, "request": req})
}

// request sends a control request and waits for Claude's reply; an error reply becomes agent.RefusedError.
func (s *session) request(ctx context.Context, subtype string, extra map[string]any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan controlReply, 1)
	s.mu.Lock()
	s.nextID++
	id := fmt.Sprintf("riftd_%d", s.nextID)
	s.replies[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.replies, id)
		s.mu.Unlock()
	}()
	req := map[string]any{"subtype": subtype}
	maps.Copy(req, extra)
	if err := s.write(map[string]any{"type": "control_request", "request_id": id, "request": req}); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		if r.Subtype != "success" {
			msg := r.Error
			if msg == "" {
				msg = "Claude Code 拒绝了这个请求"
			}
			return nil, &agent.RefusedError{Msg: msg}
		}
		return r.Response, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.done:
		return nil, agent.ErrClosed
	}
}

func (s *session) deliver(id string, r controlReply) {
	s.mu.Lock()
	ch := s.replies[id]
	s.mu.Unlock()
	if ch != nil {
		ch <- r
	}
}

func (s *session) StopTask(ctx context.Context, taskID string) error {
	_, err := s.request(ctx, "stop_task", map[string]any{"task_id": taskID})
	return err
}

func (s *session) BackgroundTask(ctx context.Context, toolUseID string) (bool, error) {
	raw, err := s.request(ctx, "background_tasks", map[string]any{"tool_use_id": toolUseID})
	if err != nil {
		return false, err
	}
	var r struct {
		Backgrounded bool `json:"backgrounded"`
	}
	_ = json.Unmarshal(raw, &r)
	return r.Backgrounded, nil
}

func (s *session) TaskOutput(ctx context.Context, taskID string) (protocol.StepOutput, error) {
	raw, err := s.request(ctx, "get_task_output", map[string]any{"task_id": taskID})
	if err != nil {
		return protocol.StepOutput{}, err
	}
	var out protocol.StepOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return protocol.StepOutput{}, fmt.Errorf("decode get_task_output: %w", err)
	}
	return out, nil
}

// SideQuestion runs in Claude Code without tools and outside the transcript, so the history is sent each time.
func (s *session) SideQuestion(ctx context.Context, question string, history []agent.SideExchange) (string, error) {
	extra := map[string]any{"question": question}
	if len(history) > 0 {
		h := make([]map[string]string, len(history))
		for i, x := range history {
			h[i] = map[string]string{"question": x.Question, "response": x.Answer}
		}
		extra["history"] = h
	}
	raw, err := s.request(ctx, "side_question", extra)
	if err != nil {
		return "", err
	}
	var r struct {
		Response  *string `json:"response"`
		Synthetic bool    `json:"synthetic"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", fmt.Errorf("decode side_question: %w", err)
	}
	// A synthetic response is Claude Code's stand-in text when the model produced none.
	if r.Response == nil || r.Synthetic || *r.Response == "" {
		return "", agent.ErrNoAnswer
	}
	return *r.Response, nil
}

// Title has Claude Code's small model name content in a request of its own. It is an internal request of Claude Code's
// (seen in 2.1.336): when it goes away titles stay as they are.
func (s *session) Title(ctx context.Context, content string) (string, error) {
	raw, err := s.request(ctx, "generate_session_title", map[string]any{"description": content, "persist": false})
	if err != nil {
		return "", err
	}
	var r struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", fmt.Errorf("decode generate_session_title: %w", err)
	}
	if r.Title == "" {
		return "", agent.ErrNoAnswer
	}
	return r.Title, nil
}

// ContextUsage asks Claude Code itself, so the count includes the system prompt, tools and its compaction reserve.
func (s *session) ContextUsage(ctx context.Context) (protocol.ContextUsage, error) {
	raw, err := s.request(ctx, "get_context_usage", map[string]any{"detail": "summary"})
	if err != nil {
		return protocol.ContextUsage{}, err
	}
	var r struct {
		TotalTokens int64    `json:"totalTokens"`
		MaxTokens   int64    `json:"maxTokens"`
		Percentage  *float64 `json:"percentage"`
		Categories  []struct {
			Name   string `json:"name"`
			Tokens int64  `json:"tokens"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return protocol.ContextUsage{}, fmt.Errorf("decode get_context_usage: %w", err)
	}
	if r.MaxTokens <= 0 {
		return protocol.ContextUsage{}, fmt.Errorf("get_context_usage: no context window in the reply")
	}
	u := protocol.ContextUsage{Tokens: r.TotalTokens, MaxTokens: r.MaxTokens, Live: true}
	if r.Percentage != nil {
		u.Percent = *r.Percentage
	} else {
		u.Percent = float64(r.TotalTokens) * 100 / float64(r.MaxTokens)
	}
	for _, c := range r.Categories {
		u.Categories = append(u.Categories, protocol.ContextUsageCategory{Name: c.Name, Tokens: c.Tokens})
	}
	return u, nil
}

// askHook answers a PreToolUse hook with "ask", so the tool call comes back as a can_use_tool request.
func (s *session) askHook(requestID string) {
	_ = s.write(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": requestID,
		"response": map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse", "permissionDecision": "ask"}}}})
}

func (s *session) SetPlanMode(ctx context.Context, on bool) error {
	mode := "default"
	if on {
		mode = "plan"
	}
	_, err := s.request(ctx, "set_permission_mode", map[string]any{"mode": mode})
	return err
}

const maxInlineImageBytes = 5 << 20

var claudeImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

func (s *session) SetModel(ctx context.Context, model string) error {
	_, err := s.request(ctx, "set_model", map[string]any{"model": model})
	return err
}

// SetEffort applies the level as a flag setting; null puts the model's default back.
func (s *session) SetEffort(ctx context.Context, effort protocol.Effort) error {
	var level any
	if effort != "" {
		level = string(effort)
	}
	_, err := s.request(ctx, "apply_flag_settings", map[string]any{"settings": map[string]any{"effortLevel": level}})
	return err
}

func (s *session) Send(ctx context.Context, in agent.UserInput) error {
	content, err := buildUserContent(in)
	if err != nil {
		return err
	}
	msg := map[string]any{"type": "user", "session_id": "", "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": content}}
	// Claude Code keeps the message, and the file checkpoint taken for it, under this uuid.
	if in.ID != "" {
		msg["uuid"] = in.ID
	}
	return s.write(msg)
}

func (s *session) RewindFiles(ctx context.Context, userMsgID string, dryRun bool) (agent.FileRewind, error) {
	extra := map[string]any{"user_message_id": userMsgID}
	if dryRun {
		extra["dry_run"] = true
	}
	raw, err := s.request(ctx, "rewind_files", extra)
	if err != nil {
		var refused *agent.RefusedError
		if errors.As(err, &refused) {
			return agent.FileRewind{Reason: rewindReason(refused.Msg)}, nil
		}
		return agent.FileRewind{}, err
	}
	var r struct {
		CanRewind    bool     `json:"canRewind"`
		Error        string   `json:"error"`
		FilesChanged []string `json:"filesChanged"`
		Insertions   int      `json:"insertions"`
		Deletions    int      `json:"deletions"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return agent.FileRewind{}, fmt.Errorf("decode rewind_files: %w", err)
	}
	out := agent.FileRewind{CanRewind: r.CanRewind, Files: r.FilesChanged, Insertions: r.Insertions, Deletions: r.Deletions}
	if !r.CanRewind {
		out.Reason = rewindReason(r.Error)
	}
	return out, nil
}

// rewindReason says in the user's words why Claude Code cannot put the files back.
func rewindReason(msg string) string {
	switch {
	case strings.Contains(msg, "not enabled"):
		return "Claude Code 没有打开文件快照"
	case strings.Contains(msg, "No file checkpoint"):
		return "Claude Code 没有这条消息的文件快照"
	case msg == "":
		return "Claude Code 不能恢复这些文件"
	}
	return "Claude Code 不能恢复这些文件：" + msg
}

// buildUserContent encodes plain text as a string and multimodal turns as Anthropic content blocks.
func buildUserContent(in agent.UserInput) (any, error) {
	if len(in.Attachments) == 0 {
		return in.Text, nil
	}
	var imageBlocks []map[string]any
	var fileRefs []agent.Attachment
	for _, att := range in.Attachments {
		if blk, ok := inlineImageBlock(att); ok {
			imageBlocks = append(imageBlocks, blk)
		} else {
			fileRefs = append(fileRefs, att)
		}
	}
	text := in.Text
	if len(fileRefs) > 0 {
		manifest := formatFileManifest(fileRefs)
		if text != "" {
			text += "\n\n" + manifest
		} else {
			text = manifest
		}
	}
	blocks := make([]map[string]any, 0, len(imageBlocks)+1)
	if text != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": text})
	}
	blocks = append(blocks, imageBlocks...)
	if len(blocks) == 0 {
		return "", fmt.Errorf("empty user input")
	}
	return blocks, nil
}

// inlineImageBlock reads a supported raster image (<= 5 MiB) into a Claude base64 image block;
// unsupported formats, oversized files or non-matching magic bytes fall back to path references.
func inlineImageBlock(att agent.Attachment) (map[string]any, bool) {
	if !claudeImageMIMEs[att.MIME] || att.Path == "" || att.Size <= 0 || att.Size > maxInlineImageBytes {
		return nil, false
	}
	b, err := os.ReadFile(att.Path)
	if err != nil || len(b) == 0 || len(b) > maxInlineImageBytes {
		return nil, false
	}
	detected := http.DetectContentType(b)
	if !claudeImageMIMEs[detected] {
		return nil, false
	}
	return map[string]any{
		"type": "image",
		"source": map[string]any{
			"type":       "base64",
			"media_type": detected,
			"data":       base64.StdEncoding.EncodeToString(b),
		},
	}, true
}

func formatFileManifest(files []agent.Attachment) string {
	var b strings.Builder
	b.WriteString("[附带文件]\n")
	for _, f := range files {
		fmt.Fprintf(&b, "- %s (%s, %s): %s\n", f.Name, f.MIME, formatByteSize(f.Size), f.Path)
	}
	b.WriteString("（请按需使用 Read 工具读取上述路径）")
	return b.String()
}

func formatByteSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func (s *session) Respond(ctx context.Context, requestID string, d protocol.Decision, message string, updatedInput map[string]any) error {
	s.mu.Lock()
	input, ok := s.pending[requestID]
	delete(s.pending, requestID)
	s.mu.Unlock()
	if !ok {
		return agent.ErrUnknownRequest
	}
	resp := map[string]any{"behavior": "deny", "message": message, "interrupt": false}
	if d == protocol.DecisionAllow {
		if updatedInput != nil {
			input = updatedInput
		}
		if input == nil {
			input = map[string]any{}
		}
		resp = map[string]any{"behavior": "allow", "updatedInput": input}
	} else if message == "" {
		resp["message"] = "用户拒绝了这次操作"
	}
	return s.write(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": requestID, "response": resp}})
}

func (s *session) Interrupt(ctx context.Context) error {
	return s.control("interrupt", nil)
}

// Close ends the process: closing stdin lets the CLI exit, a kill follows if it does not.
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
