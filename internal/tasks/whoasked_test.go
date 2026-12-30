package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// asking is a hub whose agents do only what a test has them do, with a talk beside the boss's own conversation.
type asking struct {
	*hubEnv
	ad   *tape
	bed  *bed
	chat protocol.Task
}

func newAsking(t *testing.T) *asking {
	t.Helper()
	a := &asking{ad: &tape{kind: protocol.AgentClaudeCode}, bed: &bed{wall: time.Now()}}
	e := setup(t, a.ad)
	e.m.Close()
	e.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	e.opt.ReportDelay = 20 * time.Millisecond
	e.opt.Clock = a.bed.clock
	e.m = e.newManager(t)
	a.hubEnv = &hubEnv{env: e}
	a.boss = a.begin(t, protocol.PermissionAuto, "安排事情", lineage{role: protocol.RoleBoss})
	a.ends(t, a.boss.ID, "好")
	a.chat = a.begin(t, protocol.PermissionAuto, "单独聊", lineage{role: protocol.RoleBossChat})
	a.ends(t, a.chat.ID, "好")
	return a
}

// does has the agent of id do something.
func (a *asking) does(t *testing.T, id string, evs ...protocol.Event) {
	t.Helper()
	a.lockAny(t, id, func(x *task) {
		for _, ev := range evs {
			x.sess.(*taped).events <- ev
		}
	})
}

func (a *asking) lockAny(t *testing.T, id string, do func(*task)) {
	t.Helper()
	x, err := a.m.lock(id)
	if err != nil {
		t.Fatal(err)
	}
	defer x.mu.Unlock()
	do(x)
}

func saying(text string) protocol.Event {
	return protocol.Event{Type: protocol.EventAssistantText, Text: text}
}

// ends has the agent of id say something and be done with its turn.
func (a *asking) ends(t *testing.T, id, text string) {
	t.Helper()
	a.does(t, id, saying(text), goodEnd)
	a.waitEvent(t, id, "it says "+text, func(ev protocol.Event) bool { return ev.Type == protocol.EventAssistantText && ev.Text == text })
	a.wait(t, id, protocol.TaskIdle)
}

func (a *asking) writes(t *testing.T, by, id, text string) string {
	t.Helper()
	return a.must(t, by, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text})
}

// given waits until id was given text.
func (a *asking) given(t *testing.T, id, text string) {
	t.Helper()
	a.waitEvent(t, id, "it is given "+text, func(ev protocol.Event) bool {
		return ev.Type == protocol.EventUserMessage && strings.Contains(ev.Text, text)
	})
}

// results is all that conversation id was told, or waits to be told, of what became of work.
func results(t *testing.T, h *hubEnv, id string) string {
	t.Helper()
	// A message leaves the queue only after its agent has it, so in between it is in both places.
	if k, err := h.m.lock(id); err == nil {
		defer k.mu.Unlock()
	}
	var b strings.Builder
	for _, ev := range h.told(t, id) {
		b.WriteString(ev.Text + "\n")
	}
	q, err := h.st.Queue(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range q {
		if len(x.From) > 0 {
			b.WriteString(x.Text + "\n")
		}
	}
	left, err := h.st.Reports(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range left {
		b.WriteString(r.Text + "\n")
	}
	return b.String()
}

// hear checks that each of these was told of word once, and then that nobody else in the hub was.
func (a *asking) hear(t *testing.T, word string, who ...string) {
	t.Helper()
	for _, id := range who {
		eventuallyTrue(t, "the "+a.name(id)+" hears of "+word, func() bool { return strings.Contains(results(t, a.hubEnv, id), word) })
	}
	time.Sleep(60 * time.Millisecond)
	for _, id := range []string{a.boss.ID, a.chat.ID} {
		want := 0
		if slices.Contains(who, id) {
			want = 1
		}
		if n := strings.Count(results(t, a.hubEnv, id), word); n != want {
			t.Errorf("the %s was told of %s %d times, want %d", a.name(id), word, n, want)
		}
	}
}

func (a *asking) name(id string) string {
	return map[string]string{a.boss.ID: "boss's own conversation", a.chat.ID: "talk beside it"}[id]
}

func (a *asking) job(t *testing.T, by string) protocol.Task {
	t.Helper()
	return a.begin(t, protocol.PermissionAll, "干活", lineage{parent: by})
}

// leaves has an agent leave a command running; over is what comes when that is done.
var (
	leaves = []protocol.Event{{Type: protocol.EventToolCall, Tool: "Bash", ToolUseID: "u"}, {Type: protocol.EventTaskStarted, ToolUseID: "u", AgentTaskID: "b", Background: true}}
	over   = protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "u", AgentTaskID: "b", StepStatus: protocol.StepCompleted}
)

func TestAResultGoesToWhoeverAskedForIt(t *testing.T) {
	for _, chatFirst := range []bool{false, true} {
		a := newAsking(t)
		first, second := a.boss.ID, a.chat.ID
		if chatFirst {
			first, second = second, first
		}
		job := a.job(t, first)
		a.ends(t, job.ID, "结果一")
		a.hear(t, "结果一", first)
		a.writes(t, second, job.ID, "再补个测试")
		a.ends(t, job.ID, "结果二")
		a.hear(t, "结果二", second)
		a.writes(t, first, job.ID, "再改改")
		a.ends(t, job.ID, "结果三")
		a.hear(t, "结果三", first)
	}
}

// One asks while the task is at what the other wants: each hears of its own round.
func TestWhatIsQueuedIsReportedToWhoeverQueuedIt(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.writes(t, a.chat.ID, job.ID, "单聊要的")
	a.does(t, job.ID, saying("结果一"), goodEnd)
	a.given(t, job.ID, "单聊要的")
	a.hear(t, "结果一", a.boss.ID)
	if a.waitTold(t, a.boss.ID, 1)[0].From[0].More {
		t.Error("the boss is to wait for what is not its own")
	}
	a.ends(t, job.ID, "结果二")
	a.hear(t, "结果二", a.chat.ID)
}

// Said into the turn it cannot be told apart from the rest: both hear all of it.
func TestBothHearOfATurnBothSpokeInto(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.must(t, a.chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "单聊要的", Steer: true})
	a.given(t, job.ID, "单聊要的")
	a.ends(t, job.ID, "结果一")
	a.hear(t, "结果一", a.boss.ID, a.chat.ID)
	// That is settled: what comes next is only for who asks next.
	a.writes(t, a.chat.ID, job.ID, "还要")
	a.ends(t, job.ID, "结果二")
	a.hear(t, "结果二", a.chat.ID)
}

// While a command of the first goes on, what comes later may be about either.
func TestWhatRunsInTheBackgroundIsStillOwed(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.does(t, job.ID, append(slices.Clone(leaves), saying("先放后台"), goodEnd)...)
	a.hear(t, "先放后台", a.boss.ID)
	a.writes(t, a.chat.ID, job.ID, "单聊要的")
	a.ends(t, job.ID, "结果一")
	a.hear(t, "结果一", a.boss.ID, a.chat.ID)
	a.does(t, job.ID, over, saying("跑完了"), goodEnd)
	a.hear(t, "跑完了", a.boss.ID, a.chat.ID)
}

// What the agent does by itself after its turn is news to whoever heard of that turn.
func TestGoingOnAloneIsReportedToWhoeverAskedLast(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.ends(t, job.ID, "结果一")
	a.hear(t, "结果一", a.boss.ID)
	a.writes(t, a.chat.ID, job.ID, "单聊要的")
	a.does(t, job.ID, append(slices.Clone(leaves), saying("先放后台"), goodEnd)...)
	a.hear(t, "先放后台", a.chat.ID)
	a.does(t, job.ID, over, saying("跑完了"), goodEnd)
	a.hear(t, "跑完了", a.chat.ID)
}

func TestFailedAndStoppedWorkIsReportedToWhoeverAsked(t *testing.T) {
	for _, how := range []string{"fails", "is stopped"} {
		a := newAsking(t)
		job := a.job(t, a.boss.ID)
		a.ends(t, job.ID, "结果一")
		a.hear(t, "结果一", a.boss.ID)
		a.writes(t, a.chat.ID, job.ID, "单聊要的")
		if how == "is stopped" {
			if err := a.m.Interrupt(context.Background(), job.ID); err != nil {
				t.Fatal(err)
			}
		}
		a.does(t, job.ID, saying("做到一半"), badEnd)
		a.hear(t, "做到一半", a.chat.ID)
	}
}

// What was queued is not started on after a failure: whoever waits for that has to know.
func TestWhoeverWaitsInTheQueueHearsOfAFailure(t *testing.T) {
	a := newAsking(t)
	ctx := context.Background()
	job := a.job(t, a.boss.ID)
	a.writes(t, a.chat.ID, job.ID, "单聊要的")
	a.does(t, job.ID, saying("做到一半"), badEnd)
	a.hear(t, "做到一半", a.boss.ID, a.chat.ID)
	// The user has it go on, and what then comes of it is for the one who wanted that.
	if err := a.m.ResumeQueue(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	a.given(t, job.ID, "单聊要的")
	a.ends(t, job.ID, "结果二")
	a.hear(t, "结果二", a.chat.ID)
}

func TestARestartForgetsNotWhoAsked(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.ends(t, job.ID, "结果一")
	a.hear(t, "结果一", a.boss.ID)
	a.writes(t, a.chat.ID, job.ID, "单聊要的")
	a.restart(t)
	cut := a.wait(t, job.ID, protocol.TaskInterrupted)
	if cut.CutOff == nil {
		t.Fatalf("not cut off: %+v", cut)
	}
	cutLine := func(id string) (n int) {
		for _, ev := range find(a.events(t, id), protocol.EventNotice) {
			if len(ev.From) == 1 && ev.From[0].TaskID == job.ID && ev.From[0].Kind == protocol.MessageCut {
				n++
			}
		}
		return n
	}
	eventuallyTrue(t, "the talk has a line on it", func() bool { return cutLine(a.chat.ID) == 1 })
	if n := cutLine(a.boss.ID); n != 0 {
		t.Errorf("the boss's own conversation has %d lines on what it did not ask for", n)
	}
	if _, err := a.m.Continue(context.Background(), job.ID, cut.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	a.ends(t, job.ID, "结果二")
	a.hear(t, "结果二", a.chat.ID)
}

// Work the user goes on with directly is reported to nobody, as before; asked again, it is.
func TestWhatTheUserSaysThereIsReportedToNobody(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.ends(t, job.ID, "结果一")
	a.hear(t, "结果一", a.boss.ID)
	a.send(t, job.ID, "用户直接说的")
	a.ends(t, job.ID, "结果二")
	a.hear(t, "结果二")
	a.writes(t, a.chat.ID, job.ID, "单聊要的")
	a.ends(t, job.ID, "结果三")
	a.hear(t, "结果三", a.chat.ID)
}

// Those who may write to a task without having given it its work hear nothing of what comes of that.
func TestOthersWhoWriteHearNothing(t *testing.T) {
	a := newAsking(t)
	job := a.job(t, a.boss.ID)
	a.ends(t, job.ID, "结果一")
	a.hear(t, "结果一", a.boss.ID)
	other := a.create(t, protocol.PermissionAll, "别的任务")
	a.ends(t, other.ID, "好")
	a.writes(t, other.ID, job.ID, "给你说一声")
	a.ends(t, job.ID, "结果二")
	a.hear(t, "结果二")
	if got := results(t, a.hubEnv, other.ID); got != "" {
		t.Errorf("told %s", got)
	}
}

// beside is a talk beside the boss that the user has said words in.
func (b *bossed) beside(t *testing.T, words string) protocol.Task {
	t.Helper()
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, chat.ID, words)
	b.wait(t, chat.ID, protocol.TaskIdle)
	return chat
}

func hears(t *testing.T, h *hubEnv, id, word string) {
	t.Helper()
	eventuallyTrue(t, id+" hears of "+word, func() bool { return strings.Contains(results(t, h, id), word) })
	time.Sleep(100 * time.Millisecond)
	if n := strings.Count(results(t, h, id), word); n != 1 {
		t.Errorf("%s was told of %s %d times", id, word, n)
	}
}

func hearsNothing(t *testing.T, h *hubEnv, id, word string) {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	if got := results(t, h, id); strings.Contains(got, word) {
		t.Errorf("%s was told of %s: %s", id, word, got)
	}
}

// linesOn counts the lines in the boss's own conversation on what came back to a talk beside it.
func (b *bossed) linesOn(t *testing.T, chat string) (n int) {
	t.Helper()
	for _, ev := range find(b.events(t, b.boss.ID), protocol.EventNotice) {
		if len(ev.From) == 1 && ev.From[0].TaskID == chat && strings.Contains(ev.Text, "在单独聊的") {
			n++
		}
	}
	return n
}

// What the user reported: a task of the boss's own conversation is asked for more in a talk beside it.
func TestATalkHearsOfWhatItAskedOfWorkGivenAwayBefore(t *testing.T) {
	b := newBossed(t)
	b.bids(t, "查一下方向")
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "写份建议", Project: "app", Title: "方向建议"})
	job := b.workers(t)[0]
	hears(t, b.hubEnv, b.boss.ID, "写份建议")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	chat := b.beside(t, "先说说要不要兼顾别家")
	b.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
	hears(t, b.hubEnv, chat.ID, "补上别家的")
	hearsNothing(t, b.hubEnv, b.boss.ID, "补上别家的")
	eventuallyTrue(t, "the boss's own conversation has a line on it", func() bool { return b.linesOn(t, chat.ID) == 1 })
	// What it shows of the user's words is what they said there.
	got := askedFrom(b.told(t, chat.ID)[0], job.ID)
	wantWords(t, got, "先说说要不要兼顾别家")
	if got[0].ChatID != "" {
		t.Errorf("leads to %+v", got[0])
	}
	// Whose work it is stays as it was.
	if now, err := b.m.Task(context.Background(), job.ID); err != nil || now.ParentTaskID != b.boss.ID {
		t.Errorf("it is said to be of %s: %v", now.ParentTaskID, err)
	}
}

func TestATalkThatIsNoMoreIsStoodInForByTheBoss(t *testing.T) {
	for _, how := range []string{"archived", "deleted"} {
		b := newBossed(t)
		ctx := context.Background()
		b.workdir = b.app
		b.bids(t, "主对话里说的")
		b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 900]]", Project: "app", Title: "方向建议"})
		job := b.workers(t)[0]
		chat := b.beside(t, "单聊里说的")
		b.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
		var err error
		if how == "archived" {
			_, err = b.m.SetArchived(ctx, chat.ID, true, false)
		} else {
			_, err = b.m.Delete(ctx, chat.ID, DeleteOptions{StopBackground: true})
		}
		if err != nil {
			t.Fatal(err)
		}
		hears(t, b.hubEnv, b.boss.ID, "补上别家的")
		// The words it shows are those said there, never what was said here before; of a talk that is gone, none.
		told := b.told(t, b.boss.ID)
		got := askedFrom(told[len(told)-1], job.ID)
		if how == "deleted" {
			wantWords(t, got)
		} else if wantWords(t, got, "单聊里说的"); got[0].ChatID != chat.ID {
			t.Errorf("leads to %+v", got[0])
		}
		b.wait(t, b.boss.ID, protocol.TaskIdle)
		b.bids(t, "怎么样了\n\n## [好了](rift-task:"+job.ID+")\n好了")
		if said := askedFrom(b.lastSaid(t, b.boss.ID), job.ID); !slices.Equal(texts(said), texts(got)) {
			t.Errorf("%s: what the boss says of it shows %q, the report %q", how, texts(said), texts(got))
		}
		if n := b.linesOn(t, chat.ID); n != 0 {
			t.Errorf("%s: %d lines on what it was told itself", how, n)
		}
	}
}

// far gives work of desk's boss to box and waits until desk heard of it.
func (l *lan) far(t *testing.T, text string) protocol.Task {
	t.Helper()
	desk := l.devs["desk"]
	t.Setenv("HOME", desk.opt.DataDir)
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Project: "app", Device: "box", Title: "远处的事"}); err != nil {
		t.Fatal(err)
	}
	job := l.children("box", "desk")[0]
	hears(t, desk.hubEnv, desk.boss.ID, text)
	desk.wait(t, desk.boss.ID, protocol.TaskIdle)
	return job
}

func TestATalkHearsOfWhatItAskedOfAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk := l.devs["desk"]
	job := l.far(t, "写份建议")
	chat := desk.beside(t, "单聊里说的")
	desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
	hears(t, desk.hubEnv, chat.ID, "补上别家的")
	hearsNothing(t, desk.hubEnv, desk.boss.ID, "补上别家的")
	eventuallyTrue(t, "the boss's own conversation has a line on it", func() bool { return desk.linesOn(t, chat.ID) == 1 })
	wantWords(t, askedFrom(desk.told(t, chat.ID)[0], job.ID), "单聊里说的")
	// And back again.
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "主对话要的"}); err != nil {
		t.Fatal(err)
	}
	hears(t, desk.hubEnv, desk.boss.ID, "主对话要的")
	hearsNothing(t, desk.hubEnv, chat.ID, "主对话要的")
}

func TestATalkOfAnotherDeviceThatIsNoMore(t *testing.T) {
	for _, how := range []string{"archived", "deleted"} {
		l := newLan(t, "desk", "box")
		desk, ctx := l.devs["desk"], context.Background()
		job := l.far(t, "写份建议")
		chat := desk.beside(t, "单聊里说的")
		l.set(l.deaf, "desk", true)
		desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
		eventuallyTrue(t, "it is on its way", func() bool {
			out, err := l.devs["box"].st.Out(ctx, time.Hour)
			return err == nil && len(out) == 1
		})
		var err error
		if how == "archived" {
			_, err = desk.m.SetArchived(ctx, chat.ID, true, false)
		} else {
			_, err = desk.m.Delete(ctx, chat.ID, DeleteOptions{StopBackground: true})
		}
		if err != nil {
			t.Fatal(err)
		}
		l.set(l.deaf, "desk", false)
		l.devs["box"].m.Seen(ctx)
		hears(t, desk.hubEnv, desk.boss.ID, "补上别家的")
	}
}

// The boss moves to rack; the talk on desk goes on there and asks a task on box that rack's boss has now.
func TestATalkGoesOnWhereItWasAfterTheBossMoved(t *testing.T) {
	l := one(t, "desk", "box", "rack")
	desk, ctx := l.devs["desk"], context.Background()
	job := l.far(t, "写份建议")
	chat := desk.beside(t, "单聊里说的")
	was := desk.boss.ID
	next, err := l.devs["rack"].m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	l.devs["rack"].boss = next
	l.agree("rack", "desk")
	l.agree("rack", "box")
	eventuallyTrue(t, "desk puts its own away", func() bool { return l.archived("desk", was) })
	desk.lockTask(t, chat.ID, func(x *task) {
		x.hubOK = map[string]bool{hubKey(protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID}): true}
	})
	desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
	hears(t, desk.hubEnv, chat.ID, "补上别家的")
	// Without it, whoever is boss now hears, though the task is not known there.
	l.set(l.deaf, "desk", true)
	desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "再补一处"})
	eventuallyTrue(t, "it is on its way", func() bool {
		out, err := l.devs["box"].st.Out(ctx, time.Hour)
		return err == nil && len(out) == 1
	})
	if _, err := desk.m.Delete(ctx, chat.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	l.set(l.deaf, "desk", false)
	l.devs["box"].m.Seen(ctx)
	hears(t, l.devs["rack"].hubEnv, next.ID, "再补一处")
}

// A report both were to get and the talk has not been told of yet is not told to the boss again when the talk is put away.
func TestWhatBothWereToHearIsNotToldTwice(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	b.workdir = b.app
	job := b.begin(t, protocol.PermissionAuto, "[[slow 1500]]", lineage{parent: b.boss.ID})
	chat := b.beside(t, "单聊里说的")
	// Stopped by the user, it is told of nothing until they go on with it.
	b.send(t, chat.ID, "[[slow 20000]]")
	b.waitStreaming(t, chat.ID)
	b.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
	for _, id := range []string{chat.ID, job.ID} {
		if err := b.m.Interrupt(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	b.wait(t, chat.ID, protocol.TaskInterrupted)
	eventuallyTrue(t, "it waits to be told", func() bool {
		r, err := b.st.Reports(ctx, chat.ID)
		return err == nil && len(r) == 1
	})
	b.waitTold(t, b.boss.ID, 1)
	if n := b.linesOn(t, chat.ID); n != 0 {
		t.Errorf("%d lines on what it was told itself", n)
	}
	if _, err := b.m.SetArchived(ctx, chat.ID, true, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(b.told(t, b.boss.ID)); n != 1 {
		t.Errorf("the boss was told %d times", n)
	}
}

// Both wait for one turn on another device: a Rift that knows of it tells each, one from before tells the boss, once.
func TestBothHearFromAnotherDevice(t *testing.T) {
	for _, old := range []bool{false, true} {
		l := newLan(t, "desk", "box")
		desk, box := l.devs["desk"], l.devs["box"]
		job := l.far(t, "写份建议")
		chat := desk.beside(t, "单聊里说的")
		box.send(t, job.ID, "[[slow 20000]]")
		box.waitStreaming(t, job.ID)
		for _, id := range []string{desk.boss.ID, chat.ID} {
			desk.must(t, id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "都要的"})
		}
		if old {
			l.set(l.old, "desk", true)
			l.set(l.hub, "desk", true)
		}
		// What is queued is held, so that both have to know.
		if err := box.m.Interrupt(context.Background(), job.ID); err != nil {
			t.Fatal(err)
		}
		hears(t, desk.hubEnv, desk.boss.ID, "被停下了")
		if old {
			hearsNothing(t, desk.hubEnv, chat.ID, "被停下了")
			eventuallyTrue(t, "nothing is left to be sent", func() bool {
				out, err := box.st.Out(context.Background(), time.Hour)
				return err == nil && len(out) == 0
			})
		} else {
			hears(t, desk.hubEnv, chat.ID, "被停下了")
		}
		if n := desk.linesOn(t, chat.ID); n != 0 {
			t.Errorf("older %v: %d lines on what it was told itself", old, n)
		}
	}
}

// A task on a device with an older Rift reports to whoever gave it its work, whoever asks: that is said right away.
func TestAnOlderDeviceTellsOnlyWhoeverGaveTheWork(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk := l.devs["desk"]
	job := l.far(t, "写份建议")
	chat := desk.beside(t, "单聊里说的")
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	leavesOut(t, desk.must(t, desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "主对话要的"}), "旧版，结果会回到")
	mentions(t, desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"}), "旧版，结果会回到最早派出它的那段对话")
}

// Word from another device gets to nobody but the boss whose work it is, and the talks beside it.
func TestAReportNamesNoOtherBoss(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk, ctx := l.devs["desk"], context.Background()
	job := l.far(t, "写份建议")
	other, err := desk.m.StartBoss(ctx, "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	r := protocol.HubReport{ID: "r_x", ParentTaskID: other.ID, From: protocol.MessageFrom{TaskID: job.ID, Title: "x", Kind: protocol.MessageDone}, Text: "NOT-YOURS"}
	if err := desk.m.TakeReport(ctx, "d_box", r); err != nil {
		t.Fatal(err)
	}
	hears(t, desk.hubEnv, desk.boss.ID, "NOT-YOURS")
	hearsNothing(t, desk.hubEnv, other.ID, "NOT-YOURS")
}

// The sleep of another device cuts off a turn of the boss's while the talk waits in the queue: both know, and each gets
// its own result once the user has it go on.
func TestATalkKnowsThatWorkElsewhereWasCutOff(t *testing.T) {
	l := newLan(t, "desk", "box")
	b := &bed{wall: time.Now()}
	desk, box := l.devs["desk"], l.devs["box"]
	box.opt.Clock = b.clock
	l.restart("box")
	box.workdir = box.app
	job := box.begin(t, protocol.PermissionAuto, "[[retry 0 10 100]]", lineage{parent: desk.boss.ID, device: "d_desk", giver: protocol.RoleBoss})
	if err := desk.st.PutAway(context.Background(), store.Away{TaskID: job.ID, ParentID: desk.boss.ID, DeviceID: "d_box"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", desk.opt.DataDir)
	chat := desk.beside(t, "单聊里说的")
	desk.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
	cut := box.slept(t, b, job.ID)
	lines := func(id string) (n int) {
		for _, ev := range find(desk.events(t, id), protocol.EventNotice) {
			if strings.Contains(ev.Text, "被打断了") {
				n++
			}
		}
		return n
	}
	for _, id := range []string{desk.boss.ID, chat.ID} {
		eventuallyTrue(t, "it has a line on it", func() bool { return lines(id) == 1 })
	}
	if _, err := box.m.Continue(context.Background(), job.ID, cut.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	hears(t, desk.hubEnv, chat.ID, "补上别家的")
	hearsNothing(t, desk.hubEnv, desk.boss.ID, "补上别家的")
	eventuallyTrue(t, "the boss hears of its own", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
}

// The boss of a device moves while both the one that was and the one that is have asked: that is one conversation now.
func TestTheBossThatWasAndTheOneThatIsHearOnce(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	b.workdir = b.app
	job := b.begin(t, protocol.PermissionAuto, "[[slow 2500]]", lineage{parent: b.boss.ID})
	next, err := b.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, next.ID, "你好")
	b.wait(t, next.ID, protocol.TaskIdle)
	b.must(t, next.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "补上别家的"})
	if err := b.m.Interrupt(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	hears(t, b.hubEnv, next.ID, "被停下了")
	hearsNothing(t, b.hubEnv, b.boss.ID, "被停下了")
}
