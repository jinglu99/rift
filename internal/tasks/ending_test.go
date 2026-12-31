package tasks

import (
	"context"
	"errors"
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
)

// parting is an agent whose process takes until let is closed to end once it is told to, and says last before that.
type parting struct {
	taped
	let    chan struct{}
	last   []protocol.Event
	ending atomic.Bool
	end    sync.Once
	freed  sync.Once
}

func (s *parting) free() { s.freed.Do(func() { close(s.let) }) }

func (s *parting) Send(ctx context.Context, in agent.UserInput) error {
	if s.ending.Load() {
		return agent.ErrClosed
	}
	return s.taped.Send(ctx, in)
}

func (s *parting) Close() error {
	s.ending.Store(true)
	s.end.Do(func() {
		<-s.let
		for _, ev := range s.last {
			s.events <- ev
		}
		close(s.events)
		close(s.done)
	})
	return nil
}

// partings starts them; only the first takes its time to end.
type partings struct {
	stubAdapter
	mu  sync.Mutex
	all []*parting
}

func (a *partings) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := &parting{let: make(chan struct{}), taped: taped{stubSession: stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}}}
	if len(a.all) > 0 {
		s.free()
	}
	a.all = append(a.all, s)
	return s, nil
}

func (a *partings) nth(i int) *parting {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i >= len(a.all) {
		return nil
	}
	return a.all[i]
}

// first is the one that takes its time, though not longer than the test.
func (a *partings) first(t *testing.T) *parting {
	s := a.nth(0)
	t.Cleanup(s.free)
	return s
}

// tookUp waits until a second process was given text, and checks that the one on its way out was not.
func (a *partings) tookUp(t *testing.T, text string) {
	t.Helper()
	eventuallyTrue(t, "another process gets the message", func() bool { s := a.nth(1); return s != nil && s.told() == text })
	if n := a.nth(0).count(); n != 1 {
		t.Fatalf("the one on its way out was told %d things", n)
	}
}

func within(t *testing.T, what string, do func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); do() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("stuck: %s", what)
	}
}

// Something other than a stop ends the turn; until the process is gone nobody is on record as having stopped it.
func TestWritingToATaskThatSomethingElseIsEnding(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	ad.sess.events <- protocol.Event{Type: protocol.EventError, Status: protocol.TaskInterrupted, Text: "分享已经收回"}
	eventuallyTrue(t, "it is ending", func() bool {
		ct, err := h.m.lock(child.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer ct.mu.Unlock()
		return ct.interrupting
	})
	for _, out := range []string{h.tellTo(t, child.ID, "一"), h.apartTo(t, child.ID, "二")} {
		mentions(t, out, "没有开始", "正在停下", "分享已经收回", "先问用户", "“继续”")
	}
	// Nor can the boss make it its own stop by coming later.
	h.stop(t, child.ID)
	mentions(t, h.apartTo(t, child.ID, "三"), "没有开始", "分享已经收回", "3 条")
	_ = ad.sess.Close()
	if x := h.wait(t, child.ID, protocol.TaskInterrupted); x.LastError != "分享已经收回" {
		t.Errorf("it says %q", x.LastError)
	}
	h.staysAt(t, child.ID, protocol.TaskInterrupted)
	h.queueIs(t, child.ID, true, queuedTexts(t, h.env, child.ID)...)
	if err := h.m.ResumeQueue(context.Background(), child.ID); err != nil {
		t.Fatal(err)
	}
	h.staysAt(t, child.ID, protocol.TaskRunning, "一")
}

func TestRelayFailedDoesNotWaitForItself(t *testing.T) {
	ad := &partings{}
	e := setup(t, ad)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	first := ad.first(t)
	// More than its channel holds: the process only ends once somebody reads that.
	first.last = slices.Repeat([]protocol.Event{{Type: protocol.EventTextDelta, Text: "1"}}, 20)
	within(t, "ending the process", func() {
		if err := e.m.RelayFailed(ctx, task.ID, "那台设备离线"); err != nil {
			t.Error(err)
		}
	})
	sent := make(chan error, 1)
	go func() {
		_, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "再来", ClientMsgID: "again"})
		sent <- err
	}()
	// A second request of the same process fails too.
	if err := e.m.RelayFailed(ctx, task.ID, "那台设备离线"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := e.is(t, task.ID); got != protocol.TaskRunning || ad.nth(1) != nil {
		t.Fatalf("%s, and another process runs beside it: %v", got, ad.nth(1) != nil)
	}
	first.free()
	if err := result(t, sent); err != nil {
		t.Fatal(err)
	}
	ad.tookUp(t, "再来")
	if evs := find(e.events(t, task.ID), protocol.EventStatus); !slices.ContainsFunc(evs, func(ev protocol.Event) bool {
		return ev.Status == protocol.TaskInterrupted && ev.Text == "那台设备离线"
	}) {
		t.Fatalf("it never said why it stopped: %+v", evs)
	}
}

func TestRelayFailedAndTheTurnEndsBeforeTheProcess(t *testing.T) {
	ad := &partings{}
	e := setup(t, ad)
	task := e.create(t, protocol.PermissionAsk, "hi")
	first := ad.first(t)
	within(t, "ending the process", func() {
		if err := e.m.RelayFailed(context.Background(), task.ID, "那台设备离线"); err != nil {
			t.Error(err)
		}
	})
	first.events <- badEnd
	if got := e.wait(t, task.ID, protocol.TaskInterrupted); got.LastError != "那台设备离线" {
		t.Fatalf("%+v", got)
	}
	e.send(t, task.ID, "再来")
	ad.tookUp(t, "再来")
}

func TestAMessageWhileAnIdleProcessIsClosed(t *testing.T) {
	ad := &partings{}
	e := setup(t, ad)
	e.m.Close()
	e.opt.IdleTimeout = 50 * time.Millisecond
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "hi")
	first := ad.first(t)
	first.events <- goodEnd
	eventuallyTrue(t, "it is closed for being idle", first.ending.Load)
	e.send(t, task.ID, "还在吗")
	ad.tookUp(t, "还在吗")
	first.free()
	time.Sleep(50 * time.Millisecond)
	if got := e.is(t, task.ID); got != protocol.TaskRunning {
		t.Fatalf("%s once the old process was gone", got)
	}
	ad.nth(1).events <- goodEnd
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestAMessageWhileItIsArchived(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name    string
		create  func(t *testing.T, e *env) (protocol.Task, error)
		archive func(e *env, id string) (protocol.Task, error)
	}{
		{"a chat", func(t *testing.T, e *env) (protocol.Task, error) { return e.m.Create(ctx, chatReq("hi")) },
			func(e *env, id string) (protocol.Task, error) { return e.m.SetArchived(ctx, id, true, true) }},
		{"a worktree", func(t *testing.T, e *env) (protocol.Task, error) {
			gitRepo(t, e.workdir)
			return e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/a"}, false)
		}, func(e *env, id string) (protocol.Task, error) { return e.m.ArchiveWithWorktree(ctx, id) }},
	} {
		for _, writes := range []bool{true, false} {
			name := c.name
			if !writes {
				name += ", and nobody writes"
			}
			t.Run(name, func(t *testing.T) {
				ad := &partings{}
				e := setup(t, ad)
				e.m.Close()
				home := filepath.Dir(e.workdir)
				e.opt.ChatRoot, e.opt.WorktreeRoot = filepath.Join(home, "chats"), filepath.Join(home, "worktrees")
				e.m = e.newManager(t)
				task, err := c.create(t, e)
				if err != nil {
					t.Fatal(err)
				}
				first := ad.first(t)
				for _, ev := range []protocol.Event{{Type: protocol.EventToolCall, Tool: "Bash", ToolUseID: "u"},
					{Type: protocol.EventTaskStarted, ToolUseID: "u", AgentTaskID: "b", Background: true}, goodEnd} {
					first.events <- ev
				}
				e.wait(t, task.ID, protocol.TaskIdle)
				type answer struct {
					task protocol.Task
					err  error
				}
				archived := make(chan answer, 1)
				go func() { got, err := c.archive(e, task.ID); archived <- answer{got, err} }()
				eventuallyTrue(t, "its process is closed", first.ending.Load)
				if writes {
					e.send(t, task.ID, "等等")
					ad.tookUp(t, "等等")
				}
				first.free()
				got := <-archived
				if !writes {
					if got.err != nil || !got.task.Archived || got.task.BackgroundRunning != 0 {
						t.Fatalf("%+v %v", got.task, got.err)
					}
					e.waitEvent(t, task.ID, "the command ends with the process", isType(protocol.EventTaskFinished))
					return
				}
				if !errors.Is(got.err, ErrArchiveRunning) {
					t.Fatalf("archived under the new turn: %+v %v", got.task, got.err)
				}
				if _, err := os.Stat(task.Workdir); err != nil {
					t.Fatalf("its folder: %v", err)
				}
				if s := e.is(t, task.ID); s != protocol.TaskRunning {
					t.Fatal(s)
				}
			})
		}
	}
}

// A command that asked to call riftd waited for the user as riftd stopped; the agent knows nothing of that request.
func TestARestartWhileACallOfRiftWaits(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[slow 20000]]")
	c := e.calls(context.Background(), task.ID)
	e.apiRequest(t, task.ID, 1)
	e.wait(t, task.ID, protocol.TaskWaiting)
	e.m.Close()
	if err := result(t, c); !denied(err) {
		t.Fatal(err)
	}
	e.m = e.newManager(t)
	if got := e.wait(t, task.ID, protocol.TaskInterrupted); got.LastError != askGone || got.CutOff != nil {
		t.Fatalf("%+v", got)
	}
	if open := openRequests(e.events(t, task.ID)); len(open) != 0 {
		t.Fatalf("still asks for %v", open)
	}
}

func TestAProcessThatEndsWithoutAWordIsSaidToHave(t *testing.T) {
	for device, want := range map[string]string{"": "Agent 的进程自己结束了", "dev_b": "另一台设备上的 Agent 会话结束了"} {
		r := newProviderRig(t)
		task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{AgentDeviceID: device})
		if err != nil {
			t.Fatal(err)
		}
		tt, err := r.m.lock(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		sess := tt.sess
		tt.mu.Unlock()
		_ = sess.Close()
		if got := r.wait(t, task.ID, protocol.TaskInterrupted); !strings.Contains(got.LastError, want) {
			t.Errorf("on %q it says %q, want %q", device, got.LastError, want)
		}
	}
}

func TestTheBossIsToldWhoStoppedIt(t *testing.T) {
	for _, c := range []struct {
		name  string
		end   func(t *testing.T, h *hubEnv, ad *scriptedAdapter, id string)
		want  []string
		never string
	}{
		{"the user", func(t *testing.T, h *hubEnv, ad *scriptedAdapter, id string) {
			if err := h.m.Interrupt(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			ad.sess.events <- badEnd
		}, []string{"用户停下了它"}, "意外"},
		{"the boss", func(t *testing.T, h *hubEnv, ad *scriptedAdapter, id string) {
			h.stop(t, id)
			ad.sess.events <- badEnd
		}, []string{"由任务「"}, "用户停下"},
		{"nobody", func(t *testing.T, h *hubEnv, ad *scriptedAdapter, id string) { _ = ad.sess.Close() },
			[]string{"意外中断了，不是用户停下的", "没有说明原因"}, "用户停下了它"},
		{"nobody, for a reason", func(t *testing.T, h *hubEnv, ad *scriptedAdapter, id string) {
			ad.sess.events <- protocol.Event{Type: protocol.EventError, Status: protocol.TaskInterrupted, Text: "分享已经收回"}
			ad.sess.events <- badEnd
		}, []string{"不是用户停下的", "分享已经收回"}, "用户停下了它"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ad := &scriptedAdapter{}
			h, child := scriptedHub(t, ad)
			c.end(t, h, ad, child.ID)
			told := h.waitTold(t, h.boss.ID, 1)[0]
			mentions(t, told.Text, c.want...)
			if strings.Contains(told.Text, c.never) {
				t.Errorf("%q says %q", told.Text, c.never)
			}
		})
	}
}

func TestTheAgentIsToldWhoseStopItWas(t *testing.T) {
	ad := &scriptedAdapter{}
	h, _ := scriptedHub(t, ad)
	for _, who := range []string{"user", "boss"} {
		child := h.begin(t, protocol.PermissionAsk, "干活", lineage{parent: h.boss.ID})
		var why string
		ad.sess.why = func(message string) { why = message }
		ad.sess.events <- asksFor
		h.wait(t, child.ID, protocol.TaskWaiting)
		if who == "boss" {
			h.stop(t, child.ID)
			if !strings.Contains(why, "由任务「") || strings.Contains(why, "用户") {
				t.Errorf("stopped by the boss, it is told %q", why)
			}
			continue
		}
		if err := h.m.Interrupt(context.Background(), child.ID); err != nil {
			t.Fatal(err)
		}
		if why != "用户中断了任务" {
			t.Errorf("stopped by the user, it is told %q", why)
		}
	}
}

// What it was stopped for is under way again before anybody hears of the stop.
func TestARestartDoesNotReportAStopThatIsOver(t *testing.T) {
	h := newHub(t)
	child := h.busyChild(t)
	// riftd goes down before the turn has ended.
	h.m.closing.Store(true)
	h.stop(t, child.ID)
	mentions(t, h.tellTo(t, child.ID, "一"), "正在停下")
	h.restart(t)
	h.waitGot(t, child.ID, "一")
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	time.Sleep(200 * time.Millisecond)
	for _, ev := range h.told(t, h.boss.ID) {
		if ev.From[0].Kind != protocol.MessageDone {
			t.Errorf("told %s: %q", ev.From[0].Kind, ev.Text)
		}
	}
}
