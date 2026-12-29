package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// Detect reports what is installed without starting a conversation.
func TestDetect(t *testing.T) {
	if New().Bin != "claude" {
		t.Fatalf("New().Bin = %q", New().Bin)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if got := (&Adapter{Bin: fakeBin}).Detect(ctx); !got.Installed || got.Version != "9.9.9-fake" || got.Kind != protocol.AgentClaudeCode {
		t.Fatalf("installed = %+v", got)
	}
	if got := (&Adapter{Bin: filepath.Join(t.TempDir(), "claude")}).Detect(ctx); got.Installed || got.Version != "" || got.Kind != protocol.AgentClaudeCode {
		t.Fatalf("not installed = %+v", got)
	}
}

// What the user reads when Claude Code stops follows from how it stopped.
func TestExitText(t *testing.T) {
	if got := exitText(nil); got != "Claude Code 已退出" {
		t.Errorf("clean exit = %q", got)
	}
	if got := exitText(errors.New("read |0: broken pipe")); got != "Claude Code 意外退出" {
		t.Errorf("other failure = %q", got)
	}
	err := exec.Command("/bin/sh", "-c", "exit 3").Run()
	if got := exitText(err); got != "Claude Code 意外退出（退出码 3）" {
		t.Errorf("exit code = %q (%v)", got, err)
	}
}

// After Close every request fails as closed instead of waiting for an answer that cannot come.
func TestRequestsAfterCloseAreRefused(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("closing twice = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sc, reader := steps(t, s), s.(agent.OutputReader)
	for _, c := range []struct {
		name string
		call func() error
	}{
		{"stop", func() error { return sc.StopTask(ctx, "task_1") }},
		{"background", func() error { _, err := sc.BackgroundTask(ctx, "toolu_1"); return err }},
		{"output", func() error { _, err := reader.TaskOutput(ctx, "task_1"); return err }},
		{"side question", func() error { _, err := s.(agent.SideAsker).SideQuestion(ctx, "在吗", nil); return err }},
		{"context usage", func() error { _, err := s.(agent.ContextReader).ContextUsage(ctx); return err }},
		{"send", func() error { return s.Send(ctx, agent.UserInput{Text: "还在吗"}) }},
	} {
		if err := c.call(); !errors.Is(err, agent.ErrClosed) {
			t.Errorf("%s after close = %v, want ErrClosed", c.name, err)
		}
	}
}

// A CLI that keeps running after its input is closed is killed, so closing a task never hangs.
func TestCloseKillsACLIThatIgnoresItsClosedInput(t *testing.T) {
	t.Setenv("FAKE_CLAUDE_LINGER", "1")
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "你好")
	until(t, s, protocol.EventTurnDone)
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Close did not return while the CLI kept running")
	}
	if _, ok := <-s.Events(); ok {
		t.Fatal("events still open after Close")
	}
}

// A refusal without a reason is still reported as a refusal, in words that say who refused.
func TestDenyWithoutAReason(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[bash ls]]")
	req := until(t, s, protocol.EventPermissionRequest)[1]
	if err := s.Respond(context.Background(), req.RequestID, protocol.DecisionDeny, "", nil); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, protocol.EventTurnDone)
	if r := evs[0]; r.Type != protocol.EventToolResult || !r.IsError || r.Text != "用户拒绝了这次操作" {
		t.Fatalf("denied without a reason = %+v", r)
	}
}

// fakeStdin is the CLI's side of riftd's input: it keeps what riftd writes and can tell when a line arrived.
type fakeStdin struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (f *fakeStdin) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buf.Write(p)
}

func (f *fakeStdin) Close() error { return nil }

func (f *fakeStdin) lines() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Count(f.buf.String(), "\n")
}

func (f *fakeStdin) has(text string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Contains(f.buf.String(), text)
}

func (f *fakeStdin) first() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	line, _, _ := strings.Cut(f.buf.String(), "\n")
	var m map[string]any
	_ = json.Unmarshal([]byte(line), &m)
	return m
}

// loneSession is a session without a process, so each answer can be played back by hand.
func loneSession() (*session, *fakeStdin) {
	in := &fakeStdin{}
	return &session{stdin: in, done: make(chan struct{}), replies: map[string]chan controlReply{}, pending: map[string]map[string]any{}}, in
}

// answerWhenSent waits until riftd has written the request with this id and then plays back the CLI's answer. One that
// came before the request would be dropped, and the request would wait for ever.
func answerWhenSent(s *session, in *fakeStdin, id string, r controlReply) {
	for !in.has(`"request_id":"` + id + `"`) {
		time.Sleep(time.Millisecond)
	}
	s.deliver(id, r)
}

func TestAnswersToControlRequests(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		reply  controlReply
		want   string
		refuse bool
	}{
		{"refusal without a reason", controlReply{Subtype: "error"}, "Claude Code 拒绝了这个请求", true},
		{"refusal with a reason", controlReply{Subtype: "error", Error: "not supported here"}, "not supported here", true},
		{"reply that is not success", controlReply{Subtype: "pending"}, "Claude Code 拒绝了这个请求", true},
	} {
		s, in := loneSession()
		go answerWhenSent(s, in, "riftd_1", c.reply)
		out, err := s.request(ctx, "stop_task", map[string]any{"task_id": "task_9"})
		var re *agent.RefusedError
		if !errors.As(err, &re) || re.Msg != c.want || out != nil {
			t.Errorf("%s: %v %v, want refusal %q", c.name, out, err, c.want)
		}
		if sent := in.first(); sent["request_id"] != "riftd_1" || sent["request"] == nil {
			t.Errorf("%s: sent %v", c.name, sent)
		}
		if len(s.replies) != 0 {
			t.Errorf("%s: %d reply channels left behind", c.name, len(s.replies))
		}
	}

	// The next request gets the next id and sees the CLI's answer.
	s, in := loneSession()
	go answerWhenSent(s, in, "riftd_1", controlReply{Subtype: "success", Response: json.RawMessage(`{"backgrounded":true}`)})
	if ok, err := s.BackgroundTask(ctx, "toolu_1"); err != nil || !ok {
		t.Fatalf("background = %v %v", ok, err)
	}
	// An answer that is not what was asked for is an error, not an empty result.
	go answerWhenSent(s, in, "riftd_2", controlReply{Subtype: "success", Response: json.RawMessage(`"text"`)})
	if _, err := s.TaskOutput(ctx, "task_1"); err == nil || !strings.Contains(err.Error(), "decode get_task_output") {
		t.Fatalf("output that does not decode = %v", err)
	}
	go answerWhenSent(s, in, "riftd_3", controlReply{Subtype: "success", Response: json.RawMessage(`[]`)})
	if _, err := s.SideQuestion(ctx, "在吗", nil); err == nil || !strings.Contains(err.Error(), "decode side_question") {
		t.Fatalf("side answer that does not decode = %v", err)
	}
	go answerWhenSent(s, in, "riftd_4", controlReply{Subtype: "success", Response: json.RawMessage(`[]`)})
	if _, err := s.ContextUsage(ctx); err == nil || !strings.Contains(err.Error(), "decode get_context_usage") {
		t.Fatalf("context usage that does not decode = %v", err)
	}
	// Without a window size there is no share to show.
	go answerWhenSent(s, in, "riftd_5", controlReply{Subtype: "success", Response: json.RawMessage(`{"totalTokens":5}`)})
	if _, err := s.ContextUsage(ctx); err == nil || !strings.Contains(err.Error(), "no context window") {
		t.Fatalf("context usage without a window = %v", err)
	}
	// Claude's own percentage may be missing; it is worked out from the counts.
	go answerWhenSent(s, in, "riftd_6", controlReply{Subtype: "success", Response: json.RawMessage(`{"totalTokens":50000,"maxTokens":200000}`)})
	if u, err := s.ContextUsage(ctx); err != nil || u.Percent != 25 || u.Categories != nil {
		t.Fatalf("context usage without percentage = %+v %v", u, err)
	}
}

// A request ends with its deadline or with the session, and never keeps its reply channel.
func TestRequestEndsWithDeadlineOrSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s, in := loneSession()
	if _, err := s.request(ctx, "interrupt", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("request past its deadline = %v", err)
	}
	if len(s.replies) != 0 {
		t.Fatalf("%d reply channels left behind by a cancelled request", len(s.replies))
	}
	// A deadline that has already passed sends nothing.
	if _, err := s.request(ctx, "interrupt", nil); !errors.Is(err, context.DeadlineExceeded) || in.lines() != 1 {
		t.Fatalf("request with a spent deadline = %v, %d lines written", err, in.lines())
	}

	s, in = loneSession()
	go func() {
		for in.lines() == 0 {
			time.Sleep(time.Millisecond)
		}
		close(s.done)
	}()
	if _, err := s.request(context.Background(), "interrupt", nil); !errors.Is(err, agent.ErrClosed) {
		t.Fatalf("request when the session ended = %v", err)
	}
	if len(s.replies) != 0 {
		t.Fatalf("%d reply channels left behind by an ended session", len(s.replies))
	}
}

// What goes back for a permission request depends on the answer, not on what details the caller passed.
func TestRespondSendsTheAnswer(t *testing.T) {
	s, in := loneSession()
	s.pending["r_none"] = map[string]any{"command": "ls"}
	s.pending["r_deny"] = map[string]any{"command": "ls"}
	s.pending["r_allow"] = nil
	s.pending["r_edit"] = map[string]any{"command": "ls"}
	edited := map[string]any{"command": "ls -la"}
	ctx := context.Background()
	if err := s.Respond(ctx, "nope", protocol.DecisionAllow, "", nil); !errors.Is(err, agent.ErrUnknownRequest) {
		t.Fatalf("unknown request = %v", err)
	}
	if err := s.Respond(ctx, "r_none", protocol.DecisionDeny, "不行", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Respond(ctx, "r_deny", protocol.DecisionDeny, "", nil); err != nil {
		t.Fatal(err)
	}
	// A request that came without tool input is allowed with an empty object rather than with null.
	if err := s.Respond(ctx, "r_allow", protocol.DecisionAllow, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Respond(ctx, "r_edit", protocol.DecisionAllow, "", edited); err != nil {
		t.Fatal(err)
	}
	if len(s.pending) != 0 {
		t.Fatalf("answered requests still pending: %v", s.pending)
	}
	in.mu.Lock()
	var sent []map[string]any
	for _, line := range strings.Split(strings.TrimRight(in.buf.String(), "\n"), "\n") {
		var m map[string]any
		_ = json.Unmarshal([]byte(line), &m)
		sent = append(sent, m["response"].(map[string]any)["response"].(map[string]any))
	}
	in.mu.Unlock()
	if len(sent) != 4 {
		t.Fatalf("sent %d answers: %v", len(sent), sent)
	}
	if up, ok := sent[2]["updatedInput"].(map[string]any); sent[2]["behavior"] != "allow" || !ok || len(up) != 0 {
		t.Errorf("allow without tool input = %v", sent[2])
	}
	if b, msg := sent[0]["behavior"], sent[0]["message"]; b != "deny" || msg != "不行" || sent[0]["interrupt"] != false {
		t.Errorf("deny with a reason = %v", sent[0])
	}
	if b, msg := sent[1]["behavior"], sent[1]["message"]; b != "deny" || msg != "用户拒绝了这次操作" {
		t.Errorf("deny without a reason = %v", sent[1])
	}
	if up, ok := sent[3]["updatedInput"].(map[string]any); sent[3]["behavior"] != "allow" || !ok || len(up) != 1 || up["command"] != "ls -la" {
		t.Errorf("allow with edited input = %v", sent[3])
	}
}

// An image that is gone, empty, too large or not what it claims to be is passed by path instead.
func TestImagesThatCannotBeInlined(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.png")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "text.png"), []byte("not a png"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The same real image, described differently: the description decides before anything is read.
	goodPath := filepath.Join(dir, "good.png")
	if err := os.WriteFile(goodPath, tinyPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	good := agent.Attachment{Name: "good.png", MIME: "image/png", Size: int64(len(tinyPNG)), Path: goodPath}
	if blk, ok := inlineImageBlock(good); !ok || blk["type"] != "image" {
		t.Fatalf("a good image was not inlined: %v %v", blk, ok)
	}
	for _, c := range []struct {
		name string
		att  agent.Attachment
	}{
		{"file is gone", agent.Attachment{Name: "gone.png", MIME: "image/png", Size: int64(len(tinyPNG)), Path: filepath.Join(dir, "gone.png")}},
		{"file is empty", agent.Attachment{Name: "empty.png", MIME: "image/png", Size: int64(len(tinyPNG)), Path: empty}},
		{"too large by its size", agent.Attachment{Name: "big.png", MIME: "image/png", Size: maxInlineImageBytes + 1, Path: goodPath}},
		{"no size known", agent.Attachment{Name: "c.png", MIME: "image/png", Path: goodPath}},
		{"no path", agent.Attachment{Name: "d.png", MIME: "image/png", Size: int64(len(tinyPNG))}},
		{"not an image type", agent.Attachment{Name: "e.txt", MIME: "text/plain", Size: int64(len(tinyPNG)), Path: goodPath}},
		{"says png but is text", agent.Attachment{Name: "f.png", MIME: "image/png", Size: 9, Path: filepath.Join(dir, "text.png")}},
	} {
		if _, ok := inlineImageBlock(c.att); ok {
			t.Errorf("%s: inlined", c.name)
		}
	}
	got, err := buildUserContent(agent.UserInput{Attachments: []agent.Attachment{
		{Name: "notes.txt", MIME: "text/plain", Size: 2048, Kind: protocol.AttachmentFile, Path: filepath.Join(dir, "notes.txt")},
		{Name: "big.bin", MIME: "application/octet-stream", Size: 3 << 20, Kind: protocol.AttachmentFile, Path: filepath.Join(dir, "big.bin")},
		{Name: "app.log", MIME: "text/plain", Size: 11, Kind: protocol.AttachmentFile, Path: filepath.Join(dir, "app.log")},
		good,
	}})
	if err != nil {
		t.Fatal(err)
	}
	text := got.([]map[string]any)[0]["text"].(string)
	for _, want := range []string{"notes.txt (text/plain, 2.0 KB)", "big.bin (application/octet-stream, 3.0 MB)", "app.log (text/plain, 11 B)"} {
		if !strings.Contains(text, want) {
			t.Errorf("file list lacks %q:\n%s", want, text)
		}
	}
}

// Claude Code's own words about an error are passed on; without them the error code is named.
func TestErrorTexts(t *testing.T) {
	for line, want := range map[string]string{
		`{"type":"assistant","error":"rate_limit_exceeded","message":{"content":[{"type":"text","text":"usage limit reached"}]}}`:  "usage limit reached",
		`{"type":"assistant","error":"rate_limit_exceeded","message":{"content":[{"type":"text","text":""},{"type":"tool_use"}]}}`: "Claude Code 出错：rate_limit_exceeded",
		`{"type":"assistant","error":"rate_limit_exceeded","message":"not blocks"}`:                                                "Claude Code 出错：rate_limit_exceeded",
		`{"type":"assistant","error":"authentication_failed","message":{"content":[{"type":"text","text":"Please run /login"}]}}`:  "Claude Code 未登录，请在终端运行 claude 登录后重试",
	} {
		evs := parseLine([]byte(line), false)
		if len(evs) != 1 || evs[0].Type != protocol.EventError || evs[0].Text != want {
			t.Errorf("%s\n got %+v\n want error %q", line, evs, want)
		}
	}
	// A tool result whose content is neither text nor blocks is empty, not an error.
	for _, content := range []string{`17`, `{"a":1}`, `null`} {
		line := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":` + content + `}]}}`
		if evs := parseLine([]byte(line), false); len(evs) != 1 || evs[0].Text != "" {
			t.Errorf("tool result content %s = %+v", content, evs)
		}
	}
	if contentBlocks(json.RawMessage(`[1,2]`)) != nil || contentBlocks(json.RawMessage(`{"content":17}`)) != nil {
		t.Fatal("content that is not blocks was accepted")
	}
}

// After a rejection, what Claude says about the request riftd aborted is not a second error.
func TestAuthRejectionDropsLeftovers(t *testing.T) {
	s, in := loneSession()
	s.custom = true
	s.abortGrace = time.Hour
	defer close(s.done)
	var out []protocol.Event
	for _, ev := range []protocol.Event{
		{Type: protocol.EventAPIRetry, RetryAttempt: 1, HTTPStatus: 401},
		{Type: protocol.EventAPIRetry, RetryAttempt: 2, HTTPStatus: 401},
		{Type: protocol.EventError, Text: "模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥"},
		{Type: protocol.EventError, Text: "API Error: Request was aborted."},
		{Type: protocol.EventTurnDone, IsError: true},
	} {
		if e, ok := s.screen(ev); ok {
			out = append(out, e)
		}
	}
	if types(out) != "error" {
		t.Fatalf("got %s", types(out))
	}
	for in.lines() == 0 {
		time.Sleep(time.Millisecond)
	}
	if req, _ := in.first()["request"].(map[string]any); req["subtype"] != "interrupt" {
		t.Fatalf("sent %v", in.first())
	}
}
