package tasks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

// bed is a computer that can sleep: up stands still while the wall clock goes on.
type bed struct {
	mu   sync.Mutex
	wall time.Time
	up   time.Duration
}

func (b *bed) clock() (time.Time, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.wall, b.up
}
func (b *bed) awake(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.wall, b.up = b.wall.Add(d), b.up+d
}
func (b *bed) asleep(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Falling asleep takes a moment.
	b.wall, b.up = b.wall.Add(d+time.Millisecond), b.up+time.Millisecond
}

// tape is an agent that says what the test has it say, and keeps what it is told.
type tape struct {
	kind protocol.AgentKind
	mu   sync.Mutex
	all  []*taped
	fail error
}

type taped struct {
	stubSession
	spec agent.SessionSpec
	mu   sync.Mutex
	got  []string
	// refuse has it not take what it is sent.
	refuse atomic.Bool
}

func (s *taped) Send(_ context.Context, in agent.UserInput) error {
	if s.refuse.Load() {
		return errors.New("broken pipe")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, in.Text)
	return nil
}

func (a *tape) Kind() protocol.AgentKind                  { return a.kind }
func (a *tape) Detect(context.Context) protocol.AgentInfo { return protocol.AgentInfo{} }
func (a *tape) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
func (a *tape) Start(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fail != nil {
		return nil, a.fail
	}
	s := &taped{spec: spec, stubSession: stubSession{events: make(chan protocol.Event, 64), done: make(chan struct{})}}
	a.all = append(a.all, s)
	return s, nil
}

func (a *tape) last() *taped {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.all[len(a.all)-1]
}

func (s *taped) told() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.got, "\n---\n")
}

func (s *taped) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.got)
}

// sleeper is an env on a computer that can sleep and whose network can be gone.
type sleeper struct {
	*env
	bed *bed
	ad  *tape
	net atomic.Bool
}

func newSleeper(t *testing.T) *sleeper {
	t.Helper()
	s := &sleeper{bed: &bed{wall: time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC)}, ad: &tape{kind: protocol.AgentClaudeCode}}
	s.net.Store(true)
	s.env = setup(t, s.ad)
	s.m.Close()
	s.opt.Clock, s.opt.Online, s.opt.OnlineWait = s.bed.clock, s.net.Load, 300*time.Millisecond
	s.m = s.newManager(t)
	return s
}

var (
	noAnswer = protocol.Event{Type: protocol.EventAPIRetry, RetryAttempt: 10, RetryMax: 10}
	apiError = protocol.Event{Type: protocol.EventError, Text: "API Error: Connection to the API was lost (ECONNRESET)."}
	badEnd   = protocol.Event{Type: protocol.EventTurnDone, IsError: true, Text: "API Error"}
	goodEnd  = protocol.Event{Type: protocol.EventTurnDone}
	says     = protocol.Event{Type: protocol.EventAssistantText, Text: "好"}
	asksFor  = protocol.Event{Type: protocol.EventPermissionRequest, RequestID: "r1", Tool: "Bash", Input: map[string]any{"command": "rm x"}}
)

// say has the task's agent say something and waits until it is taken in.
func (s *sleeper) say(t *testing.T, id string, evs ...protocol.Event) {
	t.Helper()
	sess := s.ad.last()
	for _, ev := range evs {
		sess.events <- ev
	}
	for range 500 {
		if len(sess.events) == 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	tt, err := s.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	tt.mu.Lock()
	tt.mu.Unlock() //nolint:staticcheck // only to let the last one be done with
}

func (s *sleeper) now(t *testing.T, id string) protocol.Task {
	t.Helper()
	got, err := s.m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// sleep has the computer sleep for d; riftd looks at the clock within seconds of waking.
func (s *sleeper) sleep(d time.Duration) {
	s.bed.asleep(d)
	s.m.naps.Look()
}

// cut has a task's connection die in its sleep.
func (s *sleeper) cut(t *testing.T, id string) protocol.Task {
	t.Helper()
	s.sleep(8 * time.Hour)
	s.bed.awake(3 * time.Minute)
	s.say(t, id, noAnswer, apiError, badEnd)
	got := s.wait(t, id, protocol.TaskInterrupted)
	if got.CutOff == nil {
		t.Fatalf("not cut off: %+v", got)
	}
	return got
}

func (s *sleeper) goOn(t *testing.T, task protocol.Task) protocol.Task {
	t.Helper()
	got, err := s.m.Continue(context.Background(), task.ID, task.CutOff.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestWhatCountsAsCutOff(t *testing.T) {
	night := func(s *sleeper) { s.sleep(8 * time.Hour); s.bed.awake(3 * time.Minute) }
	exit := protocol.Event{Type: protocol.EventError, Text: "Claude Code 意外退出（退出码 1）", Broke: protocol.BrokeExit}
	refused := protocol.Event{Type: protocol.EventAPIRetry, HTTPStatus: 401, RetryAttempt: 2, RetryMax: 10}
	busy := protocol.Event{Type: protocol.EventAPIRetry, HTTPStatus: 529, RetryAttempt: 10, RetryMax: 10}
	stop := func(t *testing.T, s *sleeper, id string) {
		if err := s.m.Interrupt(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		do   func(t *testing.T, s *sleeper, id string)
		want protocol.TaskStatus
		// cause is that of the cut off, "-" for none.
		cause protocol.CutCause
	}{
		{"connection lost in its sleep", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, noAnswer, apiError, badEnd) }, protocol.TaskInterrupted, protocol.CutSleep},
		{"given up on while it was up for a moment", func(t *testing.T, s *sleeper, id string) {
			s.sleep(time.Hour)
			s.bed.awake(20 * time.Second)
			s.say(t, id, noAnswer, apiError, badEnd)
		}, protocol.TaskInterrupted, protocol.CutSleep},
		{"said just after waking what it had before", func(t *testing.T, s *sleeper, id string) {
			s.sleep(time.Hour)
			s.say(t, id, says)
			s.bed.awake(3 * time.Minute)
			s.say(t, id, noAnswer, apiError, badEnd)
		}, protocol.TaskInterrupted, protocol.CutSleep},
		{"connection lost without sleep", func(t *testing.T, s *sleeper, id string) {
			s.bed.awake(3 * time.Hour)
			s.say(t, id, noAnswer, apiError, badEnd)
		}, protocol.TaskError, "-"},
		{"connection lost long after it went on", func(t *testing.T, s *sleeper, id string) {
			night(s)
			s.say(t, id, says)
			s.bed.awake(time.Minute)
			s.say(t, id, noAnswer, apiError, badEnd)
		}, protocol.TaskError, "-"},
		{"stopped by the user after waking", func(t *testing.T, s *sleeper, id string) {
			night(s)
			s.say(t, id, noAnswer)
			stop(t, s, id)
			s.say(t, id, apiError, badEnd)
		}, protocol.TaskInterrupted, "-"},
		{"stopped by the user before", func(t *testing.T, s *sleeper, id string) { stop(t, s, id); night(s); s.say(t, id, badEnd) }, protocol.TaskInterrupted, "-"},
		{"done after all", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, noAnswer, says, goodEnd) }, protocol.TaskIdle, "-"},
		{"done before", func(t *testing.T, s *sleeper, id string) { s.say(t, id, says, goodEnd); night(s) }, protocol.TaskIdle, "-"},
		{"still trying", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, noAnswer) }, protocol.TaskRunning, "-"},
		{"still at it", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, noAnswer, says) }, protocol.TaskRunning, "-"},
		{"waits for a yes", func(t *testing.T, s *sleeper, id string) { s.say(t, id, asksFor); night(s) }, protocol.TaskWaiting, "-"},
		{"waited for a yes when its process went", func(t *testing.T, s *sleeper, id string) {
			s.say(t, id, asksFor)
			night(s)
			s.say(t, id, protocol.Event{Type: protocol.EventPermissionResolved, RequestID: "r1", Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByExpiry}, exit)
			_ = s.ad.last().Close()
		}, protocol.TaskError, "-"},
		{"its process went", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, exit); _ = s.ad.last().Close() }, protocol.TaskInterrupted, protocol.CutUnknown},
		{"its process went without sleep", func(t *testing.T, s *sleeper, id string) { s.say(t, id, exit); _ = s.ad.last().Close() }, protocol.TaskError, "-"},
		{"key refused", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, refused, apiError, badEnd) }, protocol.TaskError, "-"},
		{"model service busy", func(t *testing.T, s *sleeper, id string) { night(s); s.say(t, id, busy, apiError, badEnd) }, protocol.TaskError, "-"},
		{"lost hours after waking", func(t *testing.T, s *sleeper, id string) {
			night(s)
			s.bed.awake(5 * time.Hour)
			s.say(t, id, noAnswer, apiError, badEnd)
		}, protocol.TaskInterrupted, protocol.CutUnknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSleeper(t)
			task := s.create(t, protocol.PermissionAsk, "改一下")
			c.do(t, s, task.ID)
			got := s.wait(t, task.ID, c.want)
			if c.cause == "-" {
				if got.CutOff != nil {
					t.Fatalf("cut off: %+v", got.CutOff)
				}
				return
			}
			if got.CutOff == nil || got.CutOff.Cause != c.cause || got.CutOff.ID == "" || got.CutOff.Break == "" || got.LastError != cutText(c.cause) {
				t.Fatalf("got %+v %q, want cause %q", got.CutOff, got.LastError, c.cause)
			}
			last := s.waitEvent(t, task.ID, "status", func(ev protocol.Event) bool { return ev.Type == protocol.EventStatus && ev.Cut })
			if last.Status != protocol.TaskInterrupted {
				t.Fatalf("status event %+v", last)
			}
			// The words of the agent's own error help nobody once the reason is known.
			if n := len(find(s.events(t, task.ID), protocol.EventError)); (n == 0) != (c.cause == protocol.CutSleep) {
				t.Fatalf("%d errors shown with cause %q", n, c.cause)
			}
		})
	}
}

func TestOneNightCutsOffSeveral(t *testing.T) {
	s := newSleeper(t)
	a := s.create(t, protocol.PermissionAuto, "一")
	first := s.ad.last()
	b := s.create(t, protocol.PermissionAuto, "二")
	s.sleep(time.Hour)
	s.bed.awake(time.Minute)
	s.say(t, b.ID, noAnswer, apiError, badEnd)
	s.sleep(6 * time.Hour)
	s.bed.awake(time.Minute)
	for _, ev := range []protocol.Event{noAnswer, apiError, badEnd} {
		first.events <- ev
	}
	x, y := s.wait(t, a.ID, protocol.TaskInterrupted), s.wait(t, b.ID, protocol.TaskInterrupted)
	if x.CutOff == nil || y.CutOff == nil || x.CutOff.Break != y.CutOff.Break || x.CutOff.ID == y.CutOff.ID {
		t.Fatalf("%+v and %+v, want two of one break", x.CutOff, y.CutOff)
	}
}

func TestContinueGoesOnInTheSameConversation(t *testing.T) {
	s := newSleeper(t)
	task := s.create(t, protocol.PermissionAuto, "跑完测试再提交")
	s.say(t, task.ID, protocol.Event{Type: protocol.EventToolCall, Tool: "Read", ToolUseID: "a", Input: map[string]any{"file_path": "/x"}},
		protocol.Event{Type: protocol.EventToolResult, ToolUseID: "a"},
		protocol.Event{Type: protocol.EventToolCall, Tool: "Bash", ToolUseID: "b", Input: map[string]any{"command": "git push origin main"}})
	cut := s.cut(t, task.ID)
	got := s.goOn(t, cut)
	if got.Status != protocol.TaskRunning || got.CutOff != nil || got.PermissionMode != protocol.PermissionAuto || got.Workdir != task.Workdir || got.AgentSessionID != task.AgentSessionID {
		t.Fatalf("goes on as %+v", got)
	}
	told := s.ad.last().told()
	for _, want := range []string{"电脑睡眠", "先核对", "用户点了“继续”", "git push origin main", "先问用户"} {
		if !strings.Contains(told, want) {
			t.Errorf("the agent is not told %q: %s", want, told)
		}
	}
	if strings.Contains(told, "/x") {
		t.Errorf("a step that ended is listed as open: %s", told)
	}
	msg := s.waitEvent(t, task.ID, "resumed", func(ev protocol.Event) bool { return ev.Resumed })
	if msg.Type != protocol.EventUserMessage || msg.Text != resumed || len(msg.From) != 0 {
		t.Fatalf("shown as %+v", msg)
	}
	s.say(t, task.ID, says, goodEnd)
	if got := s.wait(t, task.ID, protocol.TaskIdle); got.CutOff != nil {
		t.Fatalf("still cut off: %+v", got.CutOff)
	}
}

func TestContinueOnlyOnce(t *testing.T) {
	s := newSleeper(t)
	cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := s.m.Continue(context.Background(), cut.ID, cut.CutOff.ID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := s.ad.last().count(); n != 2 {
		t.Fatalf("the agent was told %d things, want the first message and one to go on", n)
	}
	// A click that comes late, when it is cut off again, is not about this.
	again := s.cut(t, cut.ID)
	if got := s.goOn(t, protocol.Task{ID: cut.ID, CutOff: cut.CutOff}); got.Status != protocol.TaskInterrupted || got.CutOff.ID != again.CutOff.ID {
		t.Fatalf("an old click had it go on: %+v", got)
	}
	if _, err := s.m.Continue(context.Background(), cut.ID, ""); !isUserError(err) {
		t.Fatalf("without an id: %v", err)
	}
	if _, err := s.m.Continue(context.Background(), "t_no", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no such task: %v", err)
	}
}

func TestContinueLater(t *testing.T) {
	s := newSleeper(t)
	cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
	got, err := s.m.ContinueLater(context.Background(), cut.ID, cut.CutOff.ID)
	if err != nil || !got.CutOff.Later || got.UpdatedAt != cut.UpdatedAt {
		t.Fatalf("%+v %v", got, err)
	}
	s.m.Close()
	s.m = s.newManager(t)
	if got := s.now(t, cut.ID); got.CutOff == nil || !got.CutOff.Later {
		t.Fatalf("after a restart: %+v", got.CutOff)
	}
	if got := s.goOn(t, cut); got.Status != protocol.TaskRunning {
		t.Fatalf("cannot go on later: %+v", got)
	}
	if spec := s.ad.last().spec; !spec.Resume || spec.SessionID != cut.AgentSessionID {
		t.Fatalf("a new process does not go on in the conversation: %+v", spec)
	}
}

func TestAMessageOfTheUserDoesAsWell(t *testing.T) {
	s := newSleeper(t)
	cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
	s.send(t, cut.ID, "先别管那个")
	if got := s.now(t, cut.ID); got.Status != protocol.TaskRunning || got.CutOff != nil {
		t.Fatalf("%+v", got)
	}
	// Its agent has to know all the same that what it was at may have been done in part.
	if told := s.ad.last().told(); !strings.Contains(told, "被打断了") || !strings.HasSuffix(told, "先别管那个") {
		t.Fatalf("told %q", told)
	}
	if msgs := find(s.events(t, cut.ID), protocol.EventUserMessage); msgs[len(msgs)-1].Text != "先别管那个" || msgs[len(msgs)-1].Resumed {
		t.Fatalf("shown as %+v", msgs)
	}
	s.say(t, cut.ID, says, goodEnd)
	s.send(t, cut.ID, "好")
	if told := s.ad.last().told(); !strings.HasSuffix(told, "\n---\n好") {
		t.Fatalf("told of it again: %q", told)
	}
}

func TestContinueWaitsForTheNetwork(t *testing.T) {
	t.Run("it comes back", func(t *testing.T) {
		s := newSleeper(t)
		s.opt.OnlineWait = time.Minute
		s.m.Close()
		s.m = s.newManager(t)
		cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
		s.net.Store(false)
		if got := s.goOn(t, cut); got.Status != protocol.TaskInterrupted || !got.CutOff.Going {
			t.Fatalf("%+v", got)
		}
		s.goOn(t, cut)
		s.net.Store(true)
		s.wait(t, cut.ID, protocol.TaskRunning)
		if n := s.ad.last().count(); n != 2 {
			t.Fatalf("told %d things", n)
		}
	})
	t.Run("it does not", func(t *testing.T) {
		s := newSleeper(t)
		cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
		s.net.Store(false)
		s.goOn(t, cut)
		eventuallyTrue(t, "it says why it did not go on", func() bool { c := s.now(t, cut.ID).CutOff; return c != nil && !c.Going && c.Failed == offline })
		if n := s.ad.last().count(); n != 1 {
			t.Fatalf("the agent was told %d things", n)
		}
		// A model on this computer needs none.
		if got := s.goOn(t, cut); got.Status != protocol.TaskRunning {
			t.Fatalf("a second try: %+v", got)
		}
	})
	t.Run("the user does not want it any more", func(t *testing.T) {
		s := newSleeper(t)
		cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
		s.net.Store(false)
		s.goOn(t, cut)
		if _, err := s.m.ContinueLater(context.Background(), cut.ID, cut.CutOff.ID); err != nil {
			t.Fatal(err)
		}
		s.net.Store(true)
		time.Sleep(400 * time.Millisecond)
		if got := s.now(t, cut.ID); got.Status != protocol.TaskInterrupted || !got.CutOff.Later || got.CutOff.Failed != "" {
			t.Fatalf("%+v", got.CutOff)
		}
	})
}

func TestGoingOnFailsAgain(t *testing.T) {
	s := newSleeper(t)
	cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
	s.goOn(t, cut)
	s.say(t, cut.ID, noAnswer, apiError, badEnd)
	got := s.wait(t, cut.ID, protocol.TaskInterrupted)
	if c := got.CutOff; c == nil || c.Failed != offline || c.Break != cut.CutOff.Break || c.Cause != cut.CutOff.Cause || c.ID == cut.CutOff.ID {
		t.Fatalf("%+v after %+v", c, cut.CutOff)
	}
	// Once it has said something, what goes wrong is trouble of its own.
	s.goOn(t, got)
	s.say(t, cut.ID, says, noAnswer, apiError, badEnd)
	if got := s.wait(t, cut.ID, protocol.TaskError); got.CutOff != nil {
		t.Fatalf("%+v", got)
	}
}

func TestAnAgentThatDoesNotStartLeavesItCutOff(t *testing.T) {
	s := newSleeper(t)
	cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
	s.m.Close()
	s.m = s.newManager(t)
	s.ad.fail = errNoClaude
	got := s.goOn(t, cut)
	if got.Status != protocol.TaskInterrupted || got.CutOff == nil || got.CutOff.Failed != errNoClaude.Error() {
		t.Fatalf("%+v", got)
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("本机没有安装 Claude Code: %w: %w", agent.ErrNotInstalled, errors.New("exec: \"claude\": executable file not found in $PATH")), "这台设备上没有安装 Claude Code"},
		{errors.New("start claude: fork/exec /opt/claude: permission denied"), "没能启动 Agent"},
		{&UserError{"「box」离线，用不了它上面的 Agent"}, "「box」离线，用不了它上面的 Agent"},
	} {
		s.ad.fail = c.err
		if got := s.goOn(t, got); got.CutOff == nil || got.CutOff.Failed != c.want {
			t.Errorf("%v: %+v", c.err, got.CutOff)
		}
	}
	s.lose(t, got.Workdir, func() {
		if got := s.goOn(t, got); got.CutOff == nil || got.CutOff.Failed != "它工作的文件夹已经不在了" {
			t.Errorf("without its folder: %+v", got.CutOff)
		}
	})
	s.ad.fail = nil
	if got := s.goOn(t, cut); got.Status != protocol.TaskRunning {
		t.Fatalf("a second try: %+v", got)
	}
}

// lose does something while a folder is not there.
func (s *sleeper) lose(t *testing.T, dir string, do func()) {
	t.Helper()
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	do()
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
}

func TestGoingOnceTheNetworkIsBackFails(t *testing.T) {
	for _, c := range []struct {
		name   string
		breaks func(t *testing.T, s *sleeper, id string) (mend func())
	}{
		{"the agent does not take it", func(t *testing.T, s *sleeper, id string) func() {
			s.ad.last().refuse.Store(true)
			return func() { s.ad.last().refuse.Store(false) }
		}},
		{"its history cannot be read", func(t *testing.T, s *sleeper, id string) func() {
			db, err := sql.Open("sqlite", filepath.Join(os.Getenv("HOME"), "riftd.db")+"?_pragma=busy_timeout(5000)")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			var was string
			if err := db.QueryRow(`SELECT data FROM events WHERE task_id=? AND seq=1`, id).Scan(&was); err != nil {
				t.Fatal(err)
			}
			set := func(data string) {
				if _, err := db.Exec(`UPDATE events SET data=? WHERE task_id=? AND seq=1`, data, id); err != nil {
					t.Fatal(err)
				}
			}
			set(`"x"`)
			return func() { set(was) }
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSleeper(t)
			s.opt.OnlineWait = time.Minute
			s.m.Close()
			s.m = s.newManager(t)
			cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
			s.net.Store(false)
			if got := s.goOn(t, cut); !got.CutOff.Going {
				t.Fatalf("%+v", got.CutOff)
			}
			mend := c.breaks(t, s, cut.ID)
			s.net.Store(true)
			eventuallyTrue(t, "it says that it did not go on", func() bool {
				got := s.now(t, cut.ID)
				return got.Status == protocol.TaskInterrupted && got.CutOff != nil && !got.CutOff.Going && got.CutOff.Failed != ""
			})
			mend()
			if got := s.goOn(t, s.now(t, cut.ID)); got.Status != protocol.TaskRunning || got.CutOff != nil {
				t.Fatalf("a second try: %+v", got)
			}
		})
	}
}

// agy streams the error of its model service as if it said it, in pieces, and never tells of a retry.
func TestAgyIsCutOffToo(t *testing.T) {
	s := newSleeper(t)
	s.m.Close()
	s.ad.kind = protocol.AgentAntigravity
	s.m = s.newManager(t)
	fails := func(pieces ...string) []protocol.Event {
		var evs []protocol.Event
		for _, p := range pieces {
			evs = append(evs, protocol.Event{Type: protocol.EventTextDelta, Text: p})
		}
		all := strings.TrimSpace(strings.Join(pieces, ""))
		return append(evs, protocol.Event{Type: protocol.EventAssistantText, Text: all}, protocol.Event{Type: protocol.EventError, Text: all}, badEnd)
	}
	task, err := s.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: s.workdir, Agent: protocol.AgentAntigravity,
		PermissionMode: protocol.PermissionAsk, Prompt: "做", ClientMsgID: "agy"})
	if err != nil {
		t.Fatal(err)
	}
	s.sleep(8 * time.Hour)
	s.bed.awake(3 * time.Minute)
	s.say(t, task.ID, fails("\n", "⚠", " dial tcp:", " no such host")...)
	cut := s.wait(t, task.ID, protocol.TaskInterrupted)
	if cut.CutOff == nil {
		t.Fatalf("%+v", cut)
	}
	s.bed.awake(time.Minute)
	s.goOn(t, cut)
	s.say(t, task.ID, fails("⚠ dial", " tcp: no such host")...)
	again := s.wait(t, task.ID, protocol.TaskInterrupted)
	if c := again.CutOff; c == nil || c.Failed != noModel || c.Break != cut.CutOff.Break {
		t.Fatalf("%+v after %+v", again.CutOff, cut.CutOff)
	}
	// The service answered, so the network is not what is wrong.
	s.goOn(t, again)
	s.say(t, task.ID, fails("⚠", " NOT_FOUND (code 404)")...)
	if got := s.wait(t, task.ID, protocol.TaskError); got.CutOff != nil {
		t.Fatalf("%+v", got)
	}
}

func TestAWarningInTheMiddleIsSomethingSaid(t *testing.T) {
	s := newSleeper(t)
	cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
	s.goOn(t, cut)
	s.say(t, cut.ID, protocol.Event{Type: protocol.EventTextDelta, Text: "好"}, protocol.Event{Type: protocol.EventTextDelta, Text: "⚠"}, noAnswer, apiError, badEnd)
	if got := s.wait(t, cut.ID, protocol.TaskError); got.CutOff != nil {
		t.Fatalf("%+v", got)
	}
}

func TestARestartCutsOff(t *testing.T) {
	ctx := context.Background()
	asks := protocol.Event{Type: protocol.EventPermissionResolved, RequestID: "r1", Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByExpiry}
	check := func(t *testing.T, s *sleeper, ran, waited, done, stopped string) {
		t.Helper()
		if got := s.now(t, ran); got.Status != protocol.TaskInterrupted || got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
			t.Fatalf("ran: %+v", got)
		}
		if got := s.now(t, waited); got.Status != protocol.TaskInterrupted || got.CutOff != nil || got.LastError != askGone {
			t.Fatalf("waited: %+v", got)
		}
		if got := s.now(t, done); got.Status != protocol.TaskIdle || got.CutOff != nil {
			t.Fatalf("done: %+v", got)
		}
		if got := s.now(t, stopped); got.Status != protocol.TaskInterrupted || got.CutOff != nil {
			t.Fatalf("stopped: %+v", got)
		}
		s.goOn(t, s.now(t, ran))
		if spec := s.ad.last().spec; !spec.Resume || !strings.Contains(s.ad.last().told(), "重启") {
			t.Fatalf("%+v told %q", spec, s.ad.last().told())
		}
		// The one that waited goes on with a word of the user.
		s.send(t, waited, "接着做")
		if got := s.now(t, waited); got.Status != protocol.TaskRunning {
			t.Fatalf("%+v", got)
		}
	}
	begin := func(t *testing.T, s *sleeper) (ran, waited, done, stopped string, asking *taped) {
		done = s.create(t, protocol.PermissionAsk, "做完").ID
		s.say(t, done, says, goodEnd)
		stopped = s.create(t, protocol.PermissionAsk, "停下").ID
		if err := s.m.Interrupt(ctx, stopped); err != nil {
			t.Fatal(err)
		}
		s.say(t, stopped, badEnd)
		waited = s.create(t, protocol.PermissionAsk, "等着").ID
		s.say(t, waited, asksFor)
		s.wait(t, waited, protocol.TaskWaiting)
		asking = s.ad.last()
		return s.create(t, protocol.PermissionAsk, "在跑").ID, waited, done, stopped, asking
	}
	t.Run("riftd stops as it should", func(t *testing.T) {
		s := newSleeper(t)
		ran, waited, done, stopped, asking := begin(t, s)
		s.m.closing.Store(true)
		asking.events <- asks
		s.m.Close()
		s.m = s.newManager(t)
		check(t, s, ran, waited, done, stopped)
	})
	t.Run("the computer is gone at once", func(t *testing.T) {
		s := newSleeper(t)
		ran, waited, done, stopped, _ := begin(t, s)
		before := []protocol.Task{s.now(t, ran), s.now(t, waited)}
		s.m.Close()
		for _, x := range before {
			if _, err := s.st.UpdateTask(ctx, x); err != nil {
				t.Fatal(err)
			}
		}
		s.m = s.newManager(t)
		check(t, s, ran, waited, done, stopped)
	})
}

func TestTheQueueGoesOnWithIt(t *testing.T) {
	s := newSleeper(t)
	task := s.create(t, protocol.PermissionAuto, "做")
	s.enqueue(t, task.ID, "然后写说明")
	cut := s.cut(t, task.ID)
	if q, paused := s.lastQueue(t, task.ID); len(q) != 1 || !paused || !cut.CutOff.HeldQueue {
		t.Fatalf("queue %v paused %v, %+v", q, paused, cut.CutOff)
	}
	s.goOn(t, cut)
	s.say(t, task.ID, says, goodEnd)
	eventuallyTrue(t, "the queued message goes out", func() bool { return strings.HasSuffix(s.ad.last().told(), "然后写说明") })

	// One the user had stopped before stays as it was.
	s.enqueue(t, task.ID, "再写一段")
	if err := s.m.Interrupt(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	s.say(t, task.ID, badEnd)
	s.wait(t, task.ID, protocol.TaskInterrupted)
	s.send(t, task.ID, "先做这个")
	cut = s.cut(t, task.ID)
	s.goOn(t, cut)
	if _, paused := s.lastQueue(t, task.ID); !paused || cut.CutOff.HeldQueue {
		t.Fatalf("paused %v, %+v", paused, cut.CutOff)
	}
}

// What came for a task while it was cut off waits for the user as well, also over a restart, and is then done in turn.
func TestWhatCameWhileItWasCutOffSurvivesARestart(t *testing.T) {
	restart := func(s *sleeper) { s.m.Close(); s.m = s.newManager(t) }
	give := func(s *sleeper, id string, texts ...string) {
		t.Helper()
		x, err := s.m.lock(id)
		if err != nil {
			t.Fatal(err)
		}
		defer x.mu.Unlock()
		for _, text := range texts {
			if _, _, err := s.m.pass(context.Background(), x, store.Stop{ByTask: "t_boss"}, protocol.MessageFrom{TaskID: "t_boss", Title: "小北", Kind: protocol.MessageNote}, text); err != nil {
				t.Fatal(err)
			}
		}
	}
	waits := func(s *sleeper, id string, n int) {
		t.Helper()
		time.Sleep(50 * time.Millisecond)
		if q, _ := s.lastQueue(t, id); s.now(t, id).Status != protocol.TaskInterrupted || len(q) != n || len(s.userTexts(t, id)) != 1 {
			t.Fatalf("it went on by itself: %s, queue %v, %v", s.now(t, id).Status, q, s.userTexts(t, id))
		}
	}
	t.Run("messages of its boss", func(t *testing.T) {
		s := newSleeper(t)
		cut := s.cut(t, s.create(t, protocol.PermissionAuto, "做").ID)
		give(s, cut.ID, "第一条", "第二条")
		// Twice: what was found out at the first start must hold at the second.
		for range 2 {
			restart(s)
			waits(s, cut.ID, 2)
		}
		s.goOn(t, cut)
		for i, want := range []string{"第一条", "第二条"} {
			s.say(t, cut.ID, says, goodEnd)
			eventuallyTrue(t, want+" is next", func() bool { return s.ad.last().count() == i+2 })
			if told := s.ad.last().told(); !strings.HasSuffix(told, want) {
				t.Fatalf("told %q, want %q last", told, want)
			}
		}
		s.say(t, cut.ID, says, goodEnd)
		s.wait(t, cut.ID, protocol.TaskIdle)
		if got := s.userTexts(t, cut.ID); !slices.Equal(got, []string{"做", resumed, "第一条", "第二条"}) {
			t.Fatalf("messages %q", got)
		}
	})
	t.Run("a queue the user had stopped", func(t *testing.T) {
		s := newSleeper(t)
		task := s.create(t, protocol.PermissionAuto, "做")
		s.enqueue(t, task.ID, "先留着")
		if err := s.m.Interrupt(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		s.say(t, task.ID, badEnd)
		s.wait(t, task.ID, protocol.TaskInterrupted)
		s.send(t, task.ID, "先做这个")
		cut := s.cut(t, task.ID)
		restart(s)
		s.goOn(t, cut)
		s.say(t, task.ID, says, goodEnd)
		s.wait(t, task.ID, protocol.TaskIdle)
		if q, paused := s.lastQueue(t, task.ID); len(q) != 1 || !paused || s.ad.last().count() != 1 {
			t.Fatalf("queue %v paused %v, told %q", q, paused, s.ad.last().told())
		}
	})
}

func TestAWaitingScriptIsRunAgain(t *testing.T) {
	s := newSleeper(t)
	script := "sleep 20"
	if _, err := s.m.UpdateProject(context.Background(), protocol.UpdateProjectRequest{Path: s.workdir, InitScript: script}); err != nil {
		t.Fatal(err)
	}
	task := s.create(t, protocol.PermissionAuto, "做")
	s.m.Close()
	s.m = s.newManager(t)
	got := s.now(t, task.ID)
	if got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
		t.Fatalf("%+v", got)
	}
	script = "true"
	if _, err := s.m.UpdateProject(context.Background(), protocol.UpdateProjectRequest{Path: s.workdir, InitScript: script}); err != nil {
		t.Fatal(err)
	}
	s.goOn(t, got)
	eventuallyTrue(t, "the agent gets the first message", func() bool { s.ad.mu.Lock(); defer s.ad.mu.Unlock(); return len(s.ad.all) == 1 })
	if spec, told := s.ad.last().spec, s.ad.last(); spec.Resume {
		t.Fatalf("%+v", spec)
	} else {
		eventuallyTrue(t, "it is the user's", func() bool { return told.told() == "做" })
	}
}

func TestWhatTheLastTurnWasAbout(t *testing.T) {
	evs := []protocol.Event{
		{Seq: 1, Type: protocol.EventUserMessage, Text: "原来的事", From: []protocol.MessageFrom{{TaskID: "t_b"}}},
		{Seq: 2, Type: protocol.EventToolCall, ToolUseID: "a", Tool: "Bash"},
		{Seq: 3, Type: protocol.EventUserMessage, Text: resumed, Resumed: true},
		{Seq: 4, Type: protocol.EventToolCall, ToolUseID: "b", Tool: "Bash"},
		{Seq: 5, Type: protocol.EventToolCall, ToolUseID: "c", Tool: "Edit"},
		{Seq: 6, Type: protocol.EventToolResult, ToolUseID: "c"},
	}
	msg, open := lastTurn(evs)
	if msg.Text != "原来的事" || len(msg.From) != 1 || len(open) != 1 || open[0].ToolUseID != "b" {
		t.Fatalf("%+v %+v", msg, open)
	}
	if msg, open := lastTurn(nil); msg.Text != "" || len(open) != 0 {
		t.Fatal("something of nothing")
	}
}

// slept has h's computer sleep and the fake agent's connection not come back.
func (h *hubEnv) slept(t *testing.T, b *bed, id string) protocol.Task {
	t.Helper()
	h.waitEvent(t, id, "a retry", isType(protocol.EventAPIRetry))
	b.asleep(8 * time.Hour)
	got := h.wait(t, id, protocol.TaskInterrupted)
	if got.CutOff == nil {
		t.Fatalf("not cut off: %+v", got)
	}
	return got
}

func TestTheBossKnowsThatWorkWasCutOff(t *testing.T) {
	h := newHub(t)
	b := &bed{wall: time.Now()}
	h.m.Close()
	h.opt.Clock = b.clock
	h.m = h.newManager(t)
	child := h.begin(t, protocol.PermissionAuto, "[[retry 0 10 100]]", lineage{parent: h.boss.ID})
	cut := h.slept(t, b, child.ID)
	note := h.waitEvent(t, h.boss.ID, "a notice", isType(protocol.EventNotice))
	if !strings.Contains(note.Text, "被打断了") || len(note.From) != 1 || note.From[0].TaskID != child.ID || note.From[0].Kind != protocol.MessageCut {
		t.Fatalf("noted as %+v", note)
	}
	// What it is told with the next message of the user it need not ask for.
	h.send(t, h.boss.ID, "怎么样了")
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	for _, action := range []protocol.HubAction{protocol.HubList, protocol.HubRead} {
		out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: action, TaskID: child.ID})
		if !strings.Contains(out, "等用户决定要不要继续，不要另派一份") {
			t.Fatalf("%s: %s", action, out)
		}
	}
	h.send(t, h.boss.ID, "[[recall]]")
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	if ev := h.waitEvent(t, h.boss.ID, "what it was told", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventAssistantText && strings.Contains(ev.Text, "怎么样了")
	}); !strings.Contains(ev.Text, "不要另派一份") {
		t.Fatalf("told %q", ev.Text)
	}
	// Neither a restart nor anything else tells it twice, or that the work is over.
	h.m.Close()
	h.m = h.newManager(t)
	time.Sleep(200 * time.Millisecond)
	if n, told := len(find(h.events(t, h.boss.ID), protocol.EventNotice)), h.told(t, h.boss.ID); n != 1 || len(told) != 0 {
		t.Fatalf("%d notices, told %+v", n, told)
	}
	if got, err := h.m.Continue(context.Background(), child.ID, cut.CutOff.ID); err != nil || got.Status != protocol.TaskRunning {
		t.Fatalf("%+v %v", got, err)
	}
	got := h.waitTold(t, h.boss.ID, 1)
	if got[0].From[0].TaskID != child.ID || got[0].From[0].Kind != protocol.MessageDone {
		t.Fatalf("told %+v", got[0].From)
	}
}

func TestABossGoesOnToo(t *testing.T) {
	h := newHub(t)
	b := &bed{wall: time.Now()}
	h.m.Close()
	h.opt.Clock = b.clock
	h.m = h.newManager(t)
	h.send(t, h.boss.ID, "[[retry 0 10 100]]")
	cut := h.slept(t, b, h.boss.ID)
	if _, err := h.m.Continue(context.Background(), h.boss.ID, cut.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	h.wait(t, h.boss.ID, protocol.TaskIdle)
}

func TestWorkOnAnotherDeviceIsCutOff(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(fmt.Sprint("giver on an older riftd: ", old), func(t *testing.T) {
			l := newLan(t, "desk", "box")
			b := &bed{wall: time.Now()}
			l.devs["box"].opt.Clock = b.clock
			l.set(l.old, "desk", old)
			l.restart("box")
			box := l.devs["box"]
			child := box.begin(t, protocol.PermissionAuto, "[[retry 0 10 100]]", lineage{parent: l.devs["desk"].boss.ID, device: "d_desk", giver: protocol.RoleBoss})
			if err := l.devs["desk"].st.PutAway(context.Background(), store.Away{TaskID: child.ID, ParentID: l.devs["desk"].boss.ID, DeviceID: "d_box"}); err != nil {
				t.Fatal(err)
			}
			cut := box.slept(t, b, child.ID)
			noted := func() bool {
				return slices.ContainsFunc(l.devs["desk"].events(t, l.devs["desk"].boss.ID), func(ev protocol.Event) bool {
					return ev.Type == protocol.EventNotice && strings.Contains(ev.Text, "被打断了")
				})
			}
			if old {
				time.Sleep(300 * time.Millisecond)
				if noted() || strings.Contains(strings.Join(l.calls, "\n"), `"cut"`) {
					t.Fatal("an older riftd was sent what it does not know")
				}
			} else {
				eventuallyTrue(t, "the boss has a line about it", noted)
				if busy, err := l.devs["desk"].st.AwayAtWork(context.Background()); err != nil || len(busy) != 0 {
					t.Fatalf("it still counts as at work: %+v %v", busy, err)
				}
			}
			if l.told("desk") != "" {
				t.Fatalf("told that it is over: %s", l.told("desk"))
			}
			if _, err := box.m.Continue(context.Background(), child.ID, cut.CutOff.ID); err != nil {
				t.Fatal(err)
			}
			eventuallyTrue(t, "the boss is told that it is done", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
		})
	}
}

// lines is how many the boss of a device has in its conversation about work that was cut off.
func (l *lan) lines(n string) int {
	l.t.Helper()
	c := 0
	for _, ev := range find(l.devs[n].events(l.t, l.devs[n].boss.ID), protocol.EventNotice) {
		if strings.Contains(ev.Text, "被打断了") {
			c++
		}
	}
	return c
}

// A riftd that has just started, as after the restart that cut its work off, has not seen the others yet.
func TestWordOfACutWaitsForADeviceNotSeenYet(t *testing.T) {
	for _, goesOn := range []bool{false, true} {
		t.Run(fmt.Sprint("it has gone on by then: ", goesOn), func(t *testing.T) {
			l := newLan(t, "desk", "box")
			b := &bed{wall: time.Now()}
			box, boss := l.devs["box"], l.devs["desk"].boss.ID
			box.opt.Clock = b.clock
			l.restart("box")
			child := box.begin(t, protocol.PermissionAuto, "[[retry 0 10 100]]", lineage{parent: boss, device: "d_desk", giver: protocol.RoleBoss})
			if err := l.devs["desk"].st.PutAway(context.Background(), store.Away{TaskID: child.ID, ParentID: boss, DeviceID: "d_box"}); err != nil {
				t.Fatal(err)
			}
			l.set(l.gone, "desk", true)
			cut := box.slept(t, b, child.ID)
			eventuallyTrue(t, "it is on its record", func() bool {
				got, err := box.m.Task(context.Background(), child.ID)
				return err == nil && got.CutOff != nil && got.CutOff.Noted
			})
			if goesOn {
				if _, err := box.m.Continue(context.Background(), child.ID, cut.CutOff.ID); err != nil {
					t.Fatal(err)
				}
				box.wait(t, child.ID, protocol.TaskIdle)
			}
			l.set(l.gone, "desk", false)
			if goesOn {
				eventuallyTrue(t, "the boss is told that it is done", func() bool { box.m.Seen(context.Background()); return strings.Contains(l.told("desk"), "d_box done") })
				if n := l.lines("desk"); n != 0 {
					t.Fatalf("told %d times of what is over", n)
				}
				eventuallyTrue(t, "nothing is left to be sent", func() bool {
					out, err := box.st.Out(context.Background(), time.Hour)
					return err == nil && len(out) == 0
				})
				return
			}
			box.m.Seen(context.Background())
			eventuallyTrue(t, "the boss has a line about it", func() bool { return l.lines("desk") == 1 })
			box.m.Seen(context.Background())
			time.Sleep(200 * time.Millisecond)
			if n := l.lines("desk"); n != 1 {
				t.Fatalf("told %d times", n)
			}
		})
	}
}

// The boss moves to a device with an older riftd while word of a cut waits for it: that must not hold up the results
// behind it, and the boss gets it once its device is updated.
func TestWhatAnOlderDeviceRefusesHoldsNothingUp(t *testing.T) {
	l := one(t, "desk", "box", "rack")
	b, ctx := &bed{wall: time.Now()}, context.Background()
	box, rack := l.devs["box"], l.devs["rack"]
	box.opt.Clock = b.clock
	l.has("box", docs)
	give := func(text string) protocol.Task {
		t.Helper()
		before := l.children("box", "desk")
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
			t.Fatal(err)
		}
		for _, x := range l.children("box", "desk") {
			if !slices.ContainsFunc(before, func(y protocol.Task) bool { return y.ID == x.ID }) {
				return x
			}
		}
		t.Fatal("not given")
		return protocol.Task{}
	}
	waiting := func(n int) func() bool {
		return func() bool { out, err := box.st.Out(ctx, time.Hour); return err == nil && len(out) == n }
	}
	// Giving it away adds words, which the last argument takes.
	first := give("[[retry 0 10 100 x]]")
	l.set(l.off, "desk", true)
	box.slept(t, b, first.ID)
	eventuallyTrue(t, "word of the cut waits", waiting(1))
	second := give("查文档")
	box.wait(t, second.ID, protocol.TaskIdle)
	eventuallyTrue(t, "so does the result", waiting(2))

	next, err := rack.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	rack.boss = next
	l.set(l.old, "rack", true)
	l.agree("rack", "desk")
	l.agree("rack", "box")
	t.Setenv("HOME", rack.opt.DataDir)
	rack.send(t, next.ID, "你好")
	rack.wait(t, next.ID, protocol.TaskIdle)
	box.m.Seen(ctx)
	eventuallyTrue(t, "the result gets through", func() bool { return strings.Contains(l.told("rack"), "d_box done") })
	l.mu.Lock()
	sent := slices.ContainsFunc(l.calls, func(s string) bool { return strings.HasPrefix(s, "rack ") && strings.Contains(s, `"kind":"cut"`) })
	l.mu.Unlock()
	if sent || l.lines("rack") != 0 {
		t.Fatal("an older riftd was sent what it does not know")
	}

	l.set(l.old, "rack", false)
	box.m.Seen(ctx)
	eventuallyTrue(t, "the boss has a line about the other", func() bool { return l.lines("rack") == 1 })
	eventuallyTrue(t, "nothing is left to be sent", waiting(0))
}

// Whatever a device turns down, for reasons of its own, the rest for it goes on.
func TestOneRefusedReportHoldsNothingUp(t *testing.T) {
	l := newLan(t, "desk", "box")
	ctx := context.Background()
	box, boss := l.devs["box"], l.devs["desk"].boss.ID
	for i, kind := range []protocol.MessageKind{"of-a-later-version", protocol.MessageDone} {
		if err := box.st.PassOn(ctx, fmt.Sprint("r_", i), "d_desk", boss, protocol.MessageFrom{TaskID: fmt.Sprint("t_", i), Title: "x", Kind: kind}, "结果"); err != nil {
			t.Fatal(err)
		}
	}
	box.m.Seen(ctx)
	eventuallyTrue(t, "the other gets through", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
	if out, err := box.st.Out(ctx, time.Hour); err != nil || len(out) != 1 || out[0].ID != "r_0" {
		t.Fatalf("still to be sent: %+v %v", out, err)
	}
}

// The answer that work was begun on box may have been lost, so that desk knows of it only from what box says.
func TestACutIsToldOnceOfWorkNotKnownHere(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk, ctx := l.devs["desk"], context.Background()
	for _, c := range []struct {
		id   string
		want int
	}{{"c_1", 1}, {"c_1", 1}, {"c_2", 2}} {
		r := protocol.HubReport{ID: c.id, ParentTaskID: desk.boss.ID, From: protocol.MessageFrom{TaskID: "t_far", Title: "x", Kind: protocol.MessageCut}}
		if err := desk.m.TakeReport(ctx, "d_box", r); err != nil {
			t.Fatal(err)
		}
		if n := l.lines("desk"); n != c.want {
			t.Fatalf("after %s: %d lines, want %d", c.id, n, c.want)
		}
	}
	if busy, err := desk.st.AwayAtWork(ctx); err != nil || len(busy) != 0 {
		t.Fatalf("it counts as at work: %+v %v", busy, err)
	}
	r := protocol.HubReport{ID: "r_1", ParentTaskID: desk.boss.ID, From: protocol.MessageFrom{TaskID: "t_far", Title: "x", Kind: protocol.MessageDone}, Text: "做好了"}
	if err := desk.m.TakeReport(ctx, "d_box", r); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "its result is told all the same", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
	// The user deleted the one that gave it.
	r = protocol.HubReport{ID: "c_3", ParentTaskID: "t_nobody", From: protocol.MessageFrom{TaskID: "t_far2", Title: "x", Kind: protocol.MessageCut}}
	if err := desk.m.TakeReport(ctx, "d_box", r); err != nil {
		t.Fatal(err)
	}
	if _, known, err := desk.st.AwayTask(ctx, "t_far2"); err != nil || known {
		t.Fatalf("noted for nobody: %v %v", known, err)
	}
}

func TestAProviderOutOfReachAfterSleep(t *testing.T) {
	r := newProviderRig(t)
	b := &bed{wall: time.Now()}
	r.m.Close()
	r.opt.Clock = b.clock
	r.m = r.newManager(t)
	task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via"})
	if err != nil {
		t.Fatal(err)
	}
	b.asleep(time.Hour)
	if err := r.m.RelayFailed(context.Background(), task.ID, "那台设备离线"); err != nil {
		t.Fatal(err)
	}
	got := r.wait(t, task.ID, protocol.TaskInterrupted)
	if got.CutOff == nil || got.CutOff.Cause != protocol.CutUnknown {
		t.Fatalf("%+v", got)
	}
}
