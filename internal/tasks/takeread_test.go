package tasks

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

// reader is a boss that told the user of something with nothing in it but something to read.
type reader struct {
	*bossed
	x protocol.Todo
}

const compared = "三家短信服务比完了：乙家最便宜，到达率也最高。"

func newReader(t *testing.T, change ...func(*Options)) *reader {
	t.Helper()
	b := newBossed(t, append([]func(*Options){func(o *Options) { o.ReadEvery = time.Hour }}, change...)...)
	x := b.answered(t, "比一比三家短信服务", "三家短信服务对比", "app")
	r := &reader{b, b.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)}
	r.decides(t, "")
	r.tells(t, compared)
	return r
}

// decides has the boss write what the user has to decide.
func (r *reader) decides(t *testing.T, what string) {
	t.Helper()
	if _, err := r.says(t, r.x.ID, protocol.TodoChange{Decide: &what}); err != nil {
		t.Fatal(err)
	}
}

// tells has the result of the thing come to the boss, which says texts of it.
func (r *reader) tells(t *testing.T, texts ...string) {
	t.Helper()
	evs := []protocol.Event{r.result()}
	for _, s := range texts {
		evs = append(evs, protocol.Event{Type: protocol.EventAssistantText, Text: s})
	}
	r.happens(t, evs...)
}

func (r *reader) result() protocol.Event {
	return protocol.Event{Type: protocol.EventUserMessage, Text: "比完了", From: []protocol.MessageFrom{{TaskID: r.x.TaskID, Title: r.x.Title, Kind: protocol.MessageDone}}}
}

func (r *reader) replies(t *testing.T, id string) []int64 {
	t.Helper()
	var out []int64
	for _, ev := range find(r.events(t, id), protocol.EventAssistantText) {
		out = append(out, ev.Seq)
	}
	return out
}

// shows has the user see the last n replies in a conversation as a whole, all of them when n is 0.
func (r *reader) shows(t *testing.T, id string, n int) {
	t.Helper()
	all := r.replies(t, id)
	if n > 0 {
		all = all[len(all)-n:]
	}
	if _, err := r.m.SetSeen(context.Background(), id, protocol.SetSeenRequest{Shown: all}); err != nil {
		t.Fatal(err)
	}
}

// after looks again once that much time is over.
func (r *reader) after(by time.Duration) {
	r.setNow(func() time.Time { return time.Now().Add(by) })
	r.m.takeRead(context.Background())
}

func (r *reader) went(t *testing.T) bool {
	t.Helper()
	x := r.todo(t, r.x.ID)
	if x.State != protocol.TodoDone {
		if x.State != protocol.TodoDoing || x.Column != protocol.ColumnYou && x.Column != protocol.ColumnNow {
			t.Errorf("it is neither gone nor as it was: %+v", x)
		}
		return false
	}
	if x.Settled == nil || x.Settled.By != protocol.SettledBySeen || x.Settled.Ready != lookAndSay || x.Settled.Words != nil || x.UserAgreed() {
		t.Errorf("gone as %+v", x.Settled)
	}
	return true
}

// goes lets ten minutes pass twice over from now on, with a look at the start, and says whether it went.
func (r *reader) goes(t *testing.T) bool {
	t.Helper()
	r.after(0)
	if r.went(t) {
		t.Fatal("it went at once")
	}
	r.after(21 * time.Minute)
	return r.went(t)
}

func TestWhatWasReadGoesTenMinutesLater(t *testing.T) {
	r := newReader(t)
	if got := r.todo(t, r.x.ID); got.Decide == nil || *got.Decide != "" || got.Unsaid {
		t.Fatalf("%+v", got)
	}
	// Nobody has read it: it stays, however long.
	r.after(0)
	r.after(30 * 24 * time.Hour)
	if r.went(t) {
		t.Fatal("it went unread")
	}
	if got := r.todo(t, r.x.ID).Read; got != protocol.ReadGoes {
		t.Errorf("clients are told %q", got)
	}
	r.shows(t, r.boss.ID, 0)
	r.after(0)
	r.after(10*time.Minute - 5*time.Second)
	if r.went(t) {
		t.Fatal("it went too soon")
	}
	n := len(r.events(t, r.boss.ID))
	r.after(10*time.Minute + 5*time.Second)
	if !r.went(t) {
		t.Fatal("it stays")
	}
	// It says nothing in the conversation, which would be something new to read.
	if got := len(r.events(t, r.boss.ID)); got != n {
		t.Errorf("%d more events", got-n)
	}
	was := r.todo(t, r.x.ID)
	r.after(time.Hour)
	if now := r.todo(t, r.x.ID); now.Version != was.Version {
		t.Error("it was taken away twice")
	}
	if text := r.must(t, r.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodos}); !strings.Contains(text, "不等于他同意") {
		t.Errorf("the boss reads %s", text)
	}

	// Taken back it stays, until its task was at it again.
	ctx := context.Background()
	back, err := r.m.ChangeTodo(ctx, r.x.ID, turned(protocol.TodoNext))
	if err != nil || back.Column != protocol.ColumnYou || back.Ready != lookAndSay || !back.Kept || back.Settled != nil {
		t.Fatalf("%+v %v", back, err)
	}
	r.after(2 * time.Hour)
	r.after(30 * 24 * time.Hour)
	if r.went(t) {
		t.Fatal("it went although they took it back")
	}
	r.setNow(time.Now)
	told := len(r.told(t, r.boss.ID))
	r.must(t, r.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: r.x.TaskID, Text: "再比一次"})
	r.waitTold(t, r.boss.ID, told+1)
	r.wait(t, r.boss.ID, protocol.TaskIdle)
	r.x = r.stands(t, r.x.ID, protocol.ColumnYou, protocol.WaitTest)
	if r.x.Kept || r.x.Decide != nil || !r.x.Unsaid {
		t.Errorf("what was said of it before still counts: %+v", r.x)
	}
	r.decides(t, "")
	r.tells(t, compared)
	r.shows(t, r.boss.ID, 0)
	if !r.goes(t) {
		t.Error("done again and read again it stays")
	}
}

// Opening its task and reading the end of it is as good as hearing of it from the boss.
func TestItsOwnTaskMayBeWhereItWasRead(t *testing.T) {
	r := newReader(t)
	r.shows(t, r.x.TaskID, 1)
	if !r.goes(t) {
		t.Error("it stays")
	}
}

func TestWhatDoesNotGoByItself(t *testing.T) {
	set := func(change func(x *protocol.Todo)) func(*testing.T, *reader) {
		return func(t *testing.T, r *reader) {
			if _, err := r.st.ChangeTodo(context.Background(), r.x.ID, 0, func(x *protocol.Todo) error { change(x); return nil }); err != nil {
				t.Fatal(err)
			}
		}
	}
	at := func(id func(*reader) string, do func(m *Manager, tk *task) error) func(*testing.T, *reader) {
		return func(t *testing.T, r *reader) {
			tk, err := r.m.lock(id(r))
			if err != nil {
				t.Fatal(err)
			}
			defer tk.mu.Unlock()
			if err := do(r.m, tk); err != nil {
				t.Fatal(err)
			}
		}
	}
	itsTask := func(r *reader) string { return r.x.TaskID }
	theBoss := func(r *reader) string { return r.boss.ID }
	status := func(s protocol.TaskStatus, why string) func(m *Manager, tk *task) error {
		return func(m *Manager, tk *task) error { return m.setStatus(context.Background(), tk, s, why) }
	}
	for name, c := range map[string]struct {
		change func(*testing.T, *reader)
		// unseen leaves it to change what the user has seen.
		unseen bool
	}{
		"the boss did not say that there is nothing to decide": {change: set(func(x *protocol.Todo) { x.Decide, x.Unsaid = nil, true })},
		"there is something to decide":                         {change: func(t *testing.T, r *reader) { r.decides(t, "三家里用哪家") }},
		"its result asks something":                            {change: set(func(x *protocol.Todo) { x.Result = "比完了，要不要换成乙家？" })},
		"the boss asks something": {change: func(t *testing.T, r *reader) {
			r.tells(t, compared+"要不要现在就换？")
		}},
		"the boss wants them to choose": {change: func(t *testing.T, r *reader) {
			r.tells(t, compared+"你定一下用哪家。")
		}},
		"it is major":        {change: set(func(x *protocol.Todo) { x.Major = "要花钱" })},
		"they took it back":  {change: set(func(x *protocol.Todo) { x.Kept = true })},
		"it is to be tried":  {change: set(func(x *protocol.Todo) { x.Ready = "收一条短信试试" })},
		"may it be replaced": {change: set(func(x *protocol.Todo) { x.ReplaceAsk = &protocol.TodoRef{ID: "y", Title: "换一家短信服务"} })},
		"its task is stuck": {change: func(t *testing.T, r *reader) {
			_, _ = r.st.SetCard(context.Background(), r.x.TaskID, protocol.TaskCard{Blocked: "没有账号"})
		}},
		"its task failed":         {change: at(itsTask, status(protocol.TaskError, "断了"))},
		"its task was stopped":    {change: at(itsTask, status(protocol.TaskInterrupted, ""))},
		"its task asks for a yes": {change: at(itsTask, status(protocol.TaskWaiting, ""))},
		"its task was cut off": {change: at(itsTask, func(m *Manager, tk *task) error {
			return m.setState(context.Background(), tk, protocol.TaskInterrupted, "", &protocol.CutOff{ID: "c", Cause: "sleep"})
		})},
		"nobody can tell what it changed": {change: func(t *testing.T, r *reader) {
			tk, err := r.m.lock(r.x.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			defer tk.mu.Unlock()
			// The rest of what it says is the same, so that only this keeps it.
			_ = r.m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventToolCall, Tool: "mcp__other__write", ToolUseID: "u1", Input: map[string]any{}})
			_ = r.m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventAssistantText, Text: "比完了"})
		}},
		"it changed code": {change: func(t *testing.T, r *reader) {
			tk, err := r.m.lock(r.x.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			defer tk.mu.Unlock()
			_ = r.m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventToolCall, Tool: "Write", ToolUseID: "u1", Input: map[string]any{"file_path": r.app + "/pay.js"}})
			_ = r.m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventAssistantText, Text: "比完了"})
		}},
		"something waits for its task": {change: func(t *testing.T, r *reader) {
			_, _ = r.st.Enqueue(context.Background(), r.x.TaskID, "q_1", "再比一家")
		}},
		"the boss is still at it": {change: at(theBoss, status(protocol.TaskRunning, ""))},

		// What is no reading of it.
		"only its title was seen": {unseen: true},
		"all was marked as seen, and the conversations opened": {unseen: true, change: func(t *testing.T, r *reader) {
			for _, id := range []string{r.boss.ID, r.x.TaskID} {
				now, err := r.m.Task(context.Background(), id)
				if err != nil {
					t.Fatal(err)
				}
				at := time.Now().UTC().Format(time.RFC3339Nano)
				if _, err := r.m.SetSeen(context.Background(), id, protocol.SetSeenRequest{SeenAt: now.UpdatedAt, ReadTo: now.UpdatedAt, OpenedAt: at}); err != nil {
					t.Fatal(err)
				}
			}
		}},
		"only the end of what was said of it": {unseen: true, change: func(t *testing.T, r *reader) {
			r.tells(t, compared, "明细在下面。")
			r.shows(t, r.boss.ID, 1)
		}},
		"what was said of it before": {unseen: true, change: func(t *testing.T, r *reader) {
			r.shows(t, r.boss.ID, 0)
			r.tells(t, "又比了一遍，还是乙家。")
		}},
		"a reply that is about another thing": {unseen: true, change: func(t *testing.T, r *reader) {
			both := r.result()
			both.From = append(both.From, protocol.MessageFrom{TaskID: "t_other", Title: "首页", Kind: protocol.MessageDone})
			r.happens(t, both, protocol.Event{Type: protocol.EventAssistantText, Text: "首页快了一倍。"})
			r.shows(t, r.boss.ID, 0)
		}},
		"nothing was said of it": {unseen: true, change: func(t *testing.T, r *reader) {
			r.happens(t, r.result())
			r.shows(t, r.boss.ID, 0)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReader(t)
			if c.change != nil {
				c.change(t, r)
			}
			if !c.unseen {
				r.shows(t, r.boss.ID, 0)
				r.shows(t, r.x.TaskID, 0)
			}
			if r.goes(t) {
				t.Error("it went")
			}
		})
	}
}

// Told of several at once, it counts once all of that was seen and names it.
func TestOneOfSeveralGoesOnceAllOfItWasSeen(t *testing.T) {
	for name, says := range map[string]string{
		"by its title": "都好了。\n\n## 三家短信服务对比\n乙家最便宜。\n\n## 首页\n快了一倍。",
		"by its task":  "都好了。\n\n## [乙家最便宜](rift-task:%)\n\n## 首页\n快了一倍。",
	} {
		t.Run(name, func(t *testing.T) {
			r := newReader(t)
			both := r.result()
			both.From = append(both.From, protocol.MessageFrom{TaskID: "t_other", Title: "首页", Kind: protocol.MessageDone})
			r.happens(t, both, protocol.Event{Type: protocol.EventAssistantText, Text: strings.ReplaceAll(says, "%", r.x.TaskID)})
			r.shows(t, r.boss.ID, 1)
			if !r.goes(t) {
				t.Error("it stays")
			}
		})
	}
}

// What the user writes meanwhile may be about it: then the ten minutes begin anew, once the boss has answered and they
// have read that.
func TestWritingAgainKeepsIt(t *testing.T) {
	ctx := context.Background()
	answers := func(t *testing.T, r *reader, id, text string) {
		t.Helper()
		tk, err := r.m.lock(id)
		if err != nil {
			t.Fatal(err)
		}
		defer tk.mu.Unlock()
		if err := r.m.emit(ctx, tk, protocol.Event{Type: protocol.EventAssistantText, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	writes := func(t *testing.T, r *reader, id string) {
		t.Helper()
		tk, err := r.m.lock(id)
		if err != nil {
			t.Fatal(err)
		}
		defer tk.mu.Unlock()
		if err := r.m.emit(ctx, tk, protocol.Event{Type: protocol.EventUserMessage, Text: "到达率怎么算的"}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("to the boss", func(t *testing.T) {
		r := newReader(t)
		r.shows(t, r.boss.ID, 0)
		r.after(0)
		r.after(9 * time.Minute)
		writes(t, r, r.boss.ID)
		r.after(12 * time.Minute)
		r.after(40 * time.Minute)
		if r.went(t) {
			t.Fatal("it went without an answer")
		}
		answers(t, r, r.boss.ID, "按三天里收到的算。")
		r.after(41 * time.Minute)
		r.after(80 * time.Minute)
		if r.went(t) {
			t.Fatal("it went before they saw the answer")
		}
		r.shows(t, r.boss.ID, 1)
		r.after(81 * time.Minute)
		r.after(89 * time.Minute)
		if r.went(t) {
			t.Fatal("the time did not begin anew")
		}
		r.after(92 * time.Minute)
		if !r.went(t) {
			t.Error("it stays for good")
		}
	})
	t.Run("and the answer asks something", func(t *testing.T) {
		r := newReader(t)
		r.shows(t, r.boss.ID, 0)
		r.after(0)
		writes(t, r, r.boss.ID)
		answers(t, r, r.boss.ID, "按三天里收到的算。要我再测一周吗？")
		r.shows(t, r.boss.ID, 0)
		r.after(time.Minute)
		r.after(time.Hour)
		if r.went(t) {
			t.Error("it went with a question open")
		}
	})
	t.Run("in a talk beside it", func(t *testing.T) {
		r := newReader(t)
		talk, err := r.m.StartBossChat(ctx, "work")
		if err != nil {
			t.Fatal(err)
		}
		r.shows(t, r.boss.ID, 0)
		r.after(0)
		r.after(9 * time.Minute)
		writes(t, r, talk.ID)
		answers(t, r, talk.ID, "好")
		r.after(11 * time.Minute)
		if r.went(t) {
			t.Fatal("it went although they wrote")
		}
		r.after(22 * time.Minute)
		if !r.went(t) {
			t.Error("it stays for good")
		}
	})
	t.Run("on the board", func(t *testing.T) {
		r := newReader(t)
		r.shows(t, r.boss.ID, 0)
		r.after(0)
		r.after(9 * time.Minute)
		if _, err := r.st.AddTalk(ctx, r.x.ID, protocol.TodoTalk{Question: "到达率怎么算的"}); err != nil {
			t.Fatal(err)
		}
		r.after(11 * time.Minute)
		if r.went(t) {
			t.Fatal("it went although they asked about it")
		}
	})
	t.Run("and it waits in the queue", func(t *testing.T) {
		r := newReader(t)
		r.shows(t, r.boss.ID, 0)
		r.after(0)
		if _, err := r.st.Enqueue(ctx, r.boss.ID, "q_1", "到达率怎么算的"); err != nil {
			t.Fatal(err)
		}
		r.after(time.Hour)
		if r.went(t) {
			t.Error("it went although something they wrote waits")
		}
	})
}

// A riftd that begins anew knows what was read, waits anew, and takes nothing twice.
func TestReadOverARestart(t *testing.T) {
	r := newReader(t)
	r.shows(t, r.boss.ID, 0)
	r.after(0)
	r.after(9 * time.Minute)
	r.m.Close()
	r.m = r.newManager(t)
	r.after(9*time.Minute + time.Second)
	r.after(11 * time.Minute)
	if r.went(t) {
		t.Fatal("it did not wait anew")
	}
	r.after(22 * time.Minute)
	if !r.went(t) {
		t.Fatal("what was read before is forgotten")
	}
	was := r.todo(t, r.x.ID)
	r.m.Close()
	r.m = r.newManager(t)
	r.after(23 * time.Minute)
	r.after(time.Hour)
	if now := r.todo(t, r.x.ID); now.Version != was.Version || now.Settled == nil {
		t.Errorf("%+v", now)
	}
	if back, err := r.m.ChangeTodo(context.Background(), r.x.ID, turned(protocol.TodoNext)); err != nil || back.Wait != protocol.WaitTest || !back.Kept {
		t.Errorf("it cannot be taken back: %+v %v", back, err)
	}
}

// Several clients say at once what the user saw, and the user may end it at that very moment.
func TestReadOnSeveralClientsAtOnce(t *testing.T) {
	r := newReader(t)
	ctx := context.Background()
	all := r.replies(t, r.boss.ID)
	var wg sync.WaitGroup
	for _, seq := range all {
		for range 3 {
			wg.Go(func() {
				if _, err := r.m.SetSeen(ctx, r.boss.ID, protocol.SetSeenRequest{Shown: []int64{seq}}); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if got, err := r.st.Shown(ctx, r.boss.ID); err != nil || !slices.Equal(got, all) {
		t.Fatalf("%v, want %v (%v)", got, all, err)
	}
	r.after(0)
	was := r.todo(t, r.x.ID)
	r.setNow(func() time.Time { return time.Now().Add(11 * time.Minute) })
	for range 4 {
		wg.Go(func() { r.m.takeRead(ctx) })
	}
	wg.Wait()
	if now := r.todo(t, r.x.ID); !r.went(t) || now.Version != was.Version+1 {
		t.Errorf("changed %d times", now.Version-was.Version)
	}
}

func TestReadOfWorkOnAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	a, b := l.devs["desk"], l.devs["box"]
	ctx := context.Background()
	t.Setenv("HOME", a.opt.DataDir)
	n := len(a.told(t, a.boss.ID))
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "比一比三家短信服务", Title: "三家短信服务对比", Project: "app", Device: "box"}); err != nil {
		t.Fatal(err)
	}
	a.waitTold(t, a.boss.ID, n+1)
	a.wait(t, a.boss.ID, protocol.TaskIdle)
	list, err := b.m.Todos(ctx, "三家短信服务对比", 0)
	if err != nil || len(list.Todos) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	there := &reader{b, b.stands(t, list.Todos[0].ID, protocol.ColumnYou, protocol.WaitTest)}
	here := &reader{a, there.x}
	here.decides(t, "")
	if got := there.todo(t, there.x.ID); got.Decide == nil {
		t.Fatal("the other device did not hear what there is to decide")
	}
	said := here.result()
	said.From[0].DeviceID = "d_box"
	a.happens(t, said, protocol.Event{Type: protocol.EventAssistantText, Text: compared})
	there.after(0)
	there.after(30 * time.Minute)
	if there.went(t) {
		t.Fatal("it went unread")
	}
	here.shows(t, a.boss.ID, 0)

	// They read its own conversation as well. The device of the boss is off: nobody can tell whether they wrote there
	// since. An older one cannot either.
	there.shows(t, there.x.TaskID, 0)
	for name, set := range map[string]map[string]bool{"off": l.off, "old": l.old, "mute": l.mute} {
		l.set(set, "desk", true)
		there.after(time.Hour)
		there.after(2 * time.Hour)
		if there.went(t) {
			t.Fatalf("it went while the other device is %s", name)
		}
		l.set(set, "desk", false)
	}
	there.after(3 * time.Hour)
	there.after(3*time.Hour + 9*time.Minute)
	a.happens(t, protocol.Event{Type: protocol.EventUserMessage, Text: "到达率怎么算的"}, protocol.Event{Type: protocol.EventAssistantText, Text: "按三天里收到的算。"})
	here.shows(t, a.boss.ID, 0)
	there.after(3*time.Hour + 11*time.Minute)
	if there.went(t) {
		t.Fatal("it went although they wrote on the other device")
	}
	there.after(3*time.Hour + 22*time.Minute)
	if !there.went(t) {
		t.Fatal("it stays")
	}
	if back, err := b.m.ChangeTodo(ctx, there.x.ID, turned(protocol.TodoNext)); err != nil || !back.Kept || back.Wait != protocol.WaitTest {
		t.Errorf("%+v %v", back, err)
	}

	// Only what it was given may it ask about.
	k, _ := b.m.kinship(there.x.TaskID)
	call := protocol.HubCall{Caller: b.m.callerOf(protocol.Task{ID: there.x.TaskID, PermissionMode: protocol.PermissionAuto}, k, "work", ""), Read: []string{there.x.TaskID, "t_other"}}
	if ans, err := a.m.HubCall(ctx, "d_box", call); err != nil || len(ans.Read) != 1 {
		t.Errorf("%+v %v", ans, err)
	}
	if ans, _ := a.m.HubCall(ctx, "d_rack", call); len(ans.Read) != 0 {
		t.Errorf("a third device hears %+v", ans.Read)
	}
}

// What was read before there was any of this is not taken away by itself: the user has all of it go at once.
func TestWhatWasReadLongAgoWaitsForAClick(t *testing.T) {
	r := newReader(t)
	ctx := context.Background()
	if _, err := r.st.ChangeTodo(ctx, r.x.ID, 0, func(x *protocol.Todo) error { x.Decide, x.Unsaid = nil, false; return nil }); err != nil {
		t.Fatal(err)
	}
	sweep := func() (protocol.Todo, error) {
		return r.m.ChangeTodo(ctx, r.x.ID, protocol.TodoChange{State: ptr(protocol.TodoDone), Read: true})
	}
	r.after(0)
	if got := r.todo(t, r.x.ID).Read; got != "" {
		t.Errorf("never opened it is %q", got)
	}
	if _, err := sweep(); !isUserError(err) {
		t.Errorf("taken away unread: %v", err)
	}
	now, err := r.m.Task(ctx, r.boss.ID)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := r.m.SetSeen(ctx, r.boss.ID, protocol.SetSeenRequest{SeenAt: now.UpdatedAt, ReadTo: now.UpdatedAt, OpenedAt: at}); err != nil {
		t.Fatal(err)
	}
	r.shows(t, r.boss.ID, 0)
	r.after(time.Minute)
	r.after(30 * 24 * time.Hour)
	if r.went(t) {
		t.Fatal("it went by itself")
	}
	if got := r.todo(t, r.x.ID).Read; got != protocol.ReadLong {
		t.Fatalf("clients are told %q", got)
	}
	got, err := sweep()
	if err != nil || got.State != protocol.TodoDone || got.Settled == nil || got.Settled.By != protocol.SettledBySwept || got.UserAgreed() {
		t.Fatalf("%+v %v", got, err)
	}
	back, err := r.m.ChangeTodo(ctx, r.x.ID, turned(protocol.TodoNext))
	if err != nil || back.Ready != lookAndSay || !back.Kept {
		t.Errorf("%+v %v", back, err)
	}
	r.after(31 * 24 * time.Hour)
	if got := r.todo(t, r.x.ID).Read; got != "" {
		t.Errorf("taken back it is offered again: %q", got)
	}

	// One whose boss has yet to say what there is to decide is none of those, nor is one with a question open.
	r.setNow(time.Now)
	for want, unsaid := range map[protocol.TodoRead]bool{"": true, protocol.ReadLong: false} {
		if _, err := r.st.ChangeTodo(ctx, r.x.ID, 0, func(x *protocol.Todo) error { x.Kept, x.Unsaid = false, unsaid; return nil }); err != nil {
			t.Fatal(err)
		}
		r.after(time.Minute)
		if got := r.todo(t, r.x.ID).Read; got != want {
			t.Errorf("unsaid %v: %q", unsaid, got)
		}
	}
	if _, err := r.st.ChangeTodo(ctx, r.x.ID, 0, func(x *protocol.Todo) error { x.Unsaid = false; return nil }); err != nil {
		t.Fatal(err)
	}
	r.setNow(time.Now)
	r.tells(t, "比完了。用哪家？")
	if now, err = r.m.Task(ctx, r.boss.ID); err != nil {
		t.Fatal(err)
	}
	at = time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := r.m.SetSeen(ctx, r.boss.ID, protocol.SetSeenRequest{SeenAt: now.UpdatedAt, ReadTo: now.UpdatedAt, OpenedAt: at}); err != nil {
		t.Fatal(err)
	}
	r.after(time.Minute)
	if got := r.todo(t, r.x.ID).Read; got != "" {
		t.Errorf("with a question open it is %q", got)
	}
}

func TestOnlyABossSaysWhatThereIsToDecide(t *testing.T) {
	r := newReader(t)
	none := ""
	if _, err := r.call(r.x.TaskID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: r.x.ID, Todo: &protocol.TodoChange{Decide: &none}}); !isUserError(err) {
		t.Errorf("its task says so itself: %v", err)
	}
	if _, err := r.m.ChangeTodo(context.Background(), r.x.ID, protocol.TodoChange{Decide: ptr("三家里用哪家")}); err != nil {
		t.Fatal(err)
	}
	if got := r.todo(t, r.x.ID); *got.Decide != "" {
		t.Error("a client changed what the boss said")
	}
	r.decides(t, "三家里用哪家")
	if got := r.todo(t, r.x.ID); got.Decide == nil || *got.Decide != "三家里用哪家" || got.Read != "" {
		t.Errorf("%+v", got)
	}
}

func TestWhatWasReadIsNotCleanedByItself(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	task := d.give(t, "a/look", "看一下首页为什么慢")
	x := d.thing(t, task.ID)
	if _, err := d.st.ChangeTodo(context.Background(), x.ID, 0, func(x *protocol.Todo) error {
		x.Settled, x.State, x.Ready = &protocol.TodoSettled{By: protocol.SettledBySeen}, protocol.TodoDone, ""
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d.later(40 * 24 * time.Hour)
	d.intact(t, "only read", task)
	if it := d.item(t, task.ID); !strings.Contains(strings.Join(it.Why, ""), "你看过后收走的") {
		t.Errorf("the user reads %v", it.Why)
	}
}

func TestWhatAsksTheUser(t *testing.T) {
	for text, want := range map[string]bool{
		compared:                      false,
		"没有要你定的。":                     false,
		"不用你确认，看看就行。":                 false,
		"细节见 https://a.example/b?c=d": false,
		"用 `a ? b : c` 写的":            false,
		"":                            false,
		"你看用哪版？":                      true,
		"which one?":                  true,
		"三张里你定一张。":                    true,
		"要你定：用哪家":                     true,
		"等你确认后再换":                     true,
		"没有要你定的。另外请确认一下域名": true,
		"这个你定。":     true,
		"你选的那家已经停了": false,
		"二选一，告诉我就行": true,
	} {
		if got := asksThem(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
