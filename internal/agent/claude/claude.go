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
}

func New() *Adapter { return &Adapter{Bin: "claude"} }

func (a *Adapter) Kind() protocol.AgentKind { return protocol.AgentClaudeCode }

func (a *Adapter) Detect(ctx context.Context) protocol.AgentInfo {
	v, ok := agent.CLIVersion(ctx, a.Bin)
	return protocol.AgentInfo{Kind: a.Kind(), Installed: ok, Version: v}
}

// Args builds the CLI arguments; riftd never sets credentials or ANTHROPIC_BASE_URL, the child inherits riftd's env.
func Args(spec agent.SessionSpec) []string {
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--permission-prompt-tool", "stdio", "--include-partial-messages",
		// Otherwise Claude approves commands by itself while planning, bypassing riftd's permission modes.
		"--settings", `{"useAutoModeDuringPlan":false}`}
	if spec.Resume {
		args = append(args, "--resume", spec.SessionID)
	} else {
		args = append(args, "--session-id", spec.SessionID)
	}
	if spec.Model != "" {
		args = append(args, "--model", spec.Model)
	}
	if spec.ToolsConfig != "" {
		args = append(args, "--mcp-config", spec.ToolsConfig)
	}
	// Claude keeps the mode with the conversation; riftd's stored mode wins on resume.
	mode := "default"
	if spec.Plan {
		mode = "plan"
	}
	return append(args, "--permission-mode", mode)
}

func (a *Adapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	path, err := exec.LookPath(a.Bin)
	if err != nil {
		return nil, fmt.Errorf("本机没有安装 Claude Code: %w", err)
	}
	cmd := exec.Command(path, Args(spec)...)
	cmd.Dir = spec.Workdir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("claude stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("claude stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	s := &session{
		cmd:     cmd,
		stdin:   stdin,
		events:  make(chan protocol.Event, 256),
		done:    make(chan struct{}),
		pending: map[string]map[string]any{},
		replies: map[string]chan controlReply{},
		plan:    spec.Plan,
	}
	go s.read(stdout)
	if err := s.control("initialize", map[string]any{"hooks": initHooks}); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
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
	plan    bool // the mode last reported, so the mode Claude repeats in every init is passed on once
}

func (s *session) Events() <-chan protocol.Event { return s.events }
func (s *session) Done() <-chan struct{}         { return s.done }

func (s *session) read(stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if id, r, ok := parseControlReply(sc.Bytes()); ok {
			s.deliver(id, r)
			continue
		}
		if id, ok := parseHookCallback(sc.Bytes()); ok {
			s.askHook(id)
			continue
		}
		for _, ev := range parseLine(sc.Bytes()) {
			if s.track(ev) {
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
	if !closed {
		s.events <- protocol.Event{Type: protocol.EventError, Text: exitText(err)}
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

func (s *session) Send(ctx context.Context, in agent.UserInput) error {
	content, err := buildUserContent(in)
	if err != nil {
		return err
	}
	return s.write(map[string]any{"type": "user", "session_id": "", "parent_tool_use_id": nil,
		"message": map[string]any{"role": "user", "content": content}})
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
