package agy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

var fakeAgyBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakeagy")
	if err != nil {
		panic(err)
	}
	fakeAgyBin = filepath.Join(dir, "agy")
	if out, err := exec.Command("go", "build", "-o", fakeAgyBin, "rift/test/fake-agents/fakeagy").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("build fakeagy: %v\n%s", err, out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 1.5.30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A freshly written script can take seconds to start the first time on a loaded macOS machine.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	got := (&Adapter{Bin: bin}).Detect(ctx)
	want := protocol.AgentInfo{Kind: protocol.AgentAntigravity, Installed: true, Version: "1.5.30"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("installed: %+v, want %+v", got, want)
	}
	got = (&Adapter{Bin: filepath.Join(dir, "missing")}).Detect(context.Background())
	if got.Installed || got.Kind != protocol.AgentAntigravity {
		t.Fatalf("missing: %+v", got)
	}

	t.Setenv("HOME", t.TempDir())
	a := &Adapter{Bin: fakeAgyBin}
	acpInfo := a.Detect(context.Background())
	if !acpInfo.Installed || !acpInfo.LoggedIn || len(acpInfo.Models) < 2 || acpInfo.Models[0].ID != "gemini-4-neon-high" {
		t.Fatalf("acp detect = %+v", acpInfo)
	}
	t.Setenv("FAKE_AGY_LOGGED_OUT", "1")
	a.ForgetDetect()
	outInfo := a.Detect(context.Background())
	if !outInfo.Installed || outInfo.LoggedIn {
		t.Fatalf("acp detect logged out = %+v", outInfo)
	}
}

// Asking who is signed in takes a conversation, and riftd asks all day: none may stay in the user's own agy.
func TestDetectLeavesNoConversation(t *testing.T) {
	home, tmp := loggedInHome(t), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", tmp)
	own := filepath.Join(home, ".gemini", "antigravity-cli")
	before, err := os.ReadDir(own)
	if err != nil {
		t.Fatal(err)
	}
	a := &Adapter{Bin: fakeAgyBin}
	check := func(loggedIn bool) {
		t.Helper()
		if got := a.Detect(context.Background()); got.LoggedIn != loggedIn || (len(got.Models) > 0) != loggedIn {
			t.Fatalf("signed in %v: %+v", loggedIn, got)
		}
		after, err := os.ReadDir(own)
		if err != nil || len(after) != len(before) {
			t.Fatalf("the user's agy folder went from %v to %v (%v)", before, after, err)
		}
		if left := leftovers(t, tmp); len(left) != 0 {
			t.Fatalf("left behind: %v", left)
		}
	}
	check(true)
	t.Setenv("FAKE_AGY_LOGGED_OUT", "1")
	a.ForgetDetect()
	check(false)
	t.Setenv("FAKE_AGY_LOGGED_OUT", "")
	a.ForgetDetect()
	check(true)
	if b, err := os.ReadFile(filepath.Join(own, tokenFile)); err != nil || string(b) != `{"token":"t"}` {
		t.Fatalf("the user's login is now %q (%v)", b, err)
	}
}

// On a processor agy cannot run on, every start is a crash the system spends a second recording.
func TestDetectDoesNotRunUnsupported(t *testing.T) {
	dir := t.TempDir()
	bin, ran := filepath.Join(dir, "agy"), filepath.Join(dir, "ran")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ntouch '"+ran+"'\necho 1.5.30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	unsupported := func(k protocol.AgentKind) string {
		if k != protocol.AgentAntigravity {
			t.Errorf("asked about %s", k)
		}
		return "这台设备的处理器不支持 agy"
	}
	got := (&Adapter{Bin: bin, Unsupported: unsupported}).Detect(context.Background())
	if want := (protocol.AgentInfo{Kind: protocol.AgentAntigravity, Installed: true}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("agy was run (stat: %v)", err)
	}
	got = (&Adapter{Bin: filepath.Join(dir, "missing"), Unsupported: unsupported}).Detect(context.Background())
	if got.Installed {
		t.Fatalf("missing: %+v", got)
	}
}

func until(t *testing.T, s agent.Session, stop protocol.EventType) []protocol.Event {
	t.Helper()
	var got []protocol.Event
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-s.Events():
			if !ok {
				t.Fatalf("events closed before %s; got %+v", stop, got)
			}
			got = append(got, ev)
			if ev.Type == stop {
				return got
			}
		case <-timeout:
			t.Fatalf("timeout waiting for %s; got %+v", stop, got)
		}
	}
}

func TestACPTurnPermissionInterruptResumeAndModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	a := &Adapter{Bin: fakeAgyBin}

	s, err := a.Start(ctx, agent.SessionSpec{Workdir: home})
	if err != nil {
		t.Fatal(err)
	}
	sid := s.(agent.SessionIDProvider).SessionID()
	if sid == "" {
		t.Fatal("missing agy session id")
	}

	// 1. Plain turn streaming.
	if err := s.Send(ctx, agent.UserInput{Text: "你好"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, protocol.EventTurnDone)
	var text string
	for _, e := range evs {
		if e.Type == protocol.EventAssistantText {
			text = e.Text
		}
	}
	if text != "agy收到：你好" {
		t.Fatalf("plain turn text = %q", text)
	}

	// 2. Permission request: run_command normalized to Bash with SuggestedPrefix, allow & deny.
	if err := s.Send(ctx, agent.UserInput{Text: "[[bash go test ./...]]"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventPermissionRequest)
	perm := evs[len(evs)-1]
	if perm.Tool != "Bash" || perm.Input["command"] != "go test ./..." || perm.SuggestedPrefix != "go test" {
		t.Fatalf("perm = %+v", perm)
	}
	if err := s.Respond(ctx, perm.RequestID, protocol.DecisionAllow, "", nil); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if !strings.Contains(lastAssistant(evs), "执行成功：go test ./...") {
		t.Fatalf("allow turn = %+v", evs)
	}

	if err := s.Send(ctx, agent.UserInput{Text: "[[read /etc/hosts]]"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventPermissionRequest)
	perm = evs[len(evs)-1]
	if perm.Tool != "Read" || perm.Input["file_path"] != "/etc/hosts" {
		t.Fatalf("read perm = %+v", perm)
	}
	if err := s.Respond(ctx, perm.RequestID, protocol.DecisionDeny, "nope", nil); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if !strings.Contains(lastAssistant(evs), "已被拒绝") {
		t.Fatalf("deny turn = %+v", evs)
	}

	// 3. Runtime SetModel & SetPlanMode.
	if err := s.(agent.ModelController).SetModel(ctx, "gemini-4-flash"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if err := s.Send(ctx, agent.UserInput{Text: "[[model]]"}); err != nil {
		t.Fatal(err)
	}
	if got := lastAssistant(until(t, s, protocol.EventTurnDone)); got != "模型：gemini-4-flash" {
		t.Fatalf("model reply = %q", got)
	}
	var refused *agent.RefusedError
	if err := s.(agent.ModelController).SetModel(ctx, "bad-model"); !errors.As(err, &refused) {
		t.Fatalf("bad model = %v", err)
	}
	if err := s.(agent.PlanController).SetPlanMode(ctx, true); err != nil {
		t.Fatalf("SetPlanMode: %v", err)
	}
	if err := s.Send(ctx, agent.UserInput{Text: "[[mode]]"}); err != nil {
		t.Fatal(err)
	}
	if got := lastAssistant(until(t, s, protocol.EventTurnDone)); got != "模式：plan" {
		t.Fatalf("mode reply = %q", got)
	}
	// agy can leave plan mode itself; its current_mode_update reaches Rift as plan_mode false.
	if err := s.Send(ctx, agent.UserInput{Text: "[[exitplan]]"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if got := lastAssistant(evs); got != "已退出计划" {
		t.Fatalf("exitplan reply = %q", got)
	}
	var left bool
	for _, e := range evs {
		if e.Type == protocol.EventPlanMode && !e.PlanMode {
			left = true
		}
	}
	if !left {
		t.Fatalf("no plan_mode false event: %+v", evs)
	}

	// 4. Interrupt via session/cancel keeps session alive.
	if err := s.Send(ctx, agent.UserInput{Text: "[[slow]]"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, protocol.EventTextDelta)
	if err := s.Interrupt(ctx); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if !evs[len(evs)-1].IsError {
		t.Fatalf("cancelled turn should mark IsError: %+v", evs[len(evs)-1])
	}

	// 5. Upstream "⚠" warning flagged as error.
	if err := s.Send(ctx, agent.UserInput{Text: "[[warn]]"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if !evs[len(evs)-1].IsError {
		t.Fatalf("warn turn should mark IsError: %+v", evs)
	}

	// 6. Close and resume via session/load (replayed history suppressed, memory preserved).
	if err := s.Send(ctx, agent.UserInput{Text: "记住暗号42"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, protocol.EventTurnDone)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := a.Start(ctx, agent.SessionSpec{SessionID: sid, Resume: true, Workdir: home})
	if err != nil {
		t.Fatalf("resume agy: %v", err)
	}
	defer s2.Close()
	if err := s2.Send(ctx, agent.UserInput{Text: "[[recall]]"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s2, protocol.EventTurnDone)
	for _, e := range evs {
		if strings.Contains(e.Text, "历史回放") {
			t.Fatalf("replayed history leaked into live events: %+v", e)
		}
	}
	if got := lastAssistant(evs); got != "上一条：记住暗号42" {
		t.Fatalf("recall after session/load = %q", got)
	}
}

// agy streams thoughts as their own chunks; the stretch closes when the reply starts or the turn ends.
func TestACPThinking(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	s, err := (&Adapter{Bin: fakeAgyBin}).Start(ctx, agent.SessionSpec{Workdir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, tc := range []struct {
		prompt, want, thinking string
	}{
		{"[[think]]", "thinking_delta:先看 thinking_delta:再改 thinking:先看再改 text_delta:想好了 assistant_text:想好了 turn_done:", "先看再改"},
		{"[[thinkonly]]", "thinking_delta:只想不答 thinking:只想不答 turn_done:", "只想不答"},
	} {
		if err := s.Send(ctx, agent.UserInput{Text: tc.prompt}); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range until(t, s, protocol.EventTurnDone) {
			switch e.Type {
			case protocol.EventThinkingDelta, protocol.EventThinking, protocol.EventTextDelta, protocol.EventAssistantText, protocol.EventTurnDone:
				got = append(got, string(e.Type)+":"+e.Text)
			}
		}
		if g := strings.Join(got, " "); g != tc.want {
			t.Errorf("%s events = %s\nwant %s", tc.prompt, g, tc.want)
		}
	}
}

func TestACPCrashReportsError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, err := (&Adapter{Bin: fakeAgyBin}).Start(context.Background(), agent.SessionSpec{Workdir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Send(context.Background(), agent.UserInput{Text: "[[crash]]"}); err != nil {
		t.Fatal(err)
	}
	var sawErr bool
	for ev := range s.Events() {
		if ev.Type == protocol.EventError && strings.Contains(ev.Text, "退出码 4") {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatal("expected crash error event with exit code 4")
	}
}

func lastAssistant(evs []protocol.Event) string {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == protocol.EventAssistantText {
			return evs[i].Text
		}
	}
	return ""
}

// On a machine without agy, starting a session says so instead of failing on a bare lookup.
func TestStartWithoutAgy(t *testing.T) {
	ad := New()
	if ad.Bin != "agy" {
		t.Fatalf("New().Bin = %q", ad.Bin)
	}
	ad.Bin = "rift-test-no-such-agy"
	s, err := ad.Start(context.Background(), agent.SessionSpec{})
	if s != nil || !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "本机没有安装 Antigravity (agy)") {
		t.Fatalf("Start without agy = %v, %v", s, err)
	}
}

func TestStartAppliesBaseEnvAndPWD(t *testing.T) {
	dir := t.TempDir()
	outFile := filepath.Join(dir, "seen.txt")
	script := filepath.Join(dir, "fake-agy-env.sh")
	body := `#!/bin/sh
printf '%s|%s' "$HTTPS_PROXY" "$PWD" > ` + outFile + `
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialize"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id"
      ;;
    *'"method":"session/new"'*)
      id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"s-env"}}\n' "$id"
      ;;
  esac
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{Bin: script}
	base := append(os.Environ(), "HTTPS_PROXY=http://127.0.0.1:7891", "PWD=/wrong")
	sess, err := a.Start(context.Background(), agent.SessionSpec{Workdir: dir, BaseEnv: base})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sess.Close()
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "http://127.0.0.1:7891|"+dir {
		t.Fatalf("agy child saw %q, want proxy + workdir", string(b))
	}
}

var _ agent.DetectForgetter = (*Adapter)(nil)

func TestExitMidTurnAfterText(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for range 20 {
		s, err := (&Adapter{Bin: fakeAgyBin}).Start(context.Background(), agent.SessionSpec{Workdir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Send(context.Background(), agent.UserInput{Text: "[[slow]]"}); err != nil {
			t.Fatal(err)
		}
		until(t, s, protocol.EventTextDelta)
		_ = s.(*session).cmd.Process.Kill()
		for range s.Events() {
		}
		<-s.Done()
	}
}

func TestProxyForItsOwnLogin(t *testing.T) {
	dir := t.TempDir()
	seen := filepath.Join(dir, "seen")
	bin := filepath.Join(dir, "agy")
	// It ends at once: what counts is the environment, and that the way out is given back however a start goes.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s' \"$HTTPS_PROXY\" > "+seen+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	released := make(chan bool, 1)
	a := &Adapter{Bin: bin, Proxy: func([]string) ([]string, func()) {
		return []string{"HTTPS_PROXY=http://rift:tok@127.0.0.1:9"}, func() { released <- true }
	}}
	if _, err := a.Start(context.Background(), agent.SessionSpec{Workdir: dir, BaseEnv: append(os.Environ(), "HTTPS_PROXY=http://theirs:1")}); err == nil {
		t.Fatal("a process that ends at once started")
	}
	if b, _ := os.ReadFile(seen); string(b) != "http://rift:tok@127.0.0.1:9" {
		t.Fatalf("agy saw %q", b)
	}
	select {
	case <-released:
	case <-time.After(10 * time.Second):
		t.Fatal("the way out was not given back")
	}
}
