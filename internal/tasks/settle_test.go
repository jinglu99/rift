package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// settles has the boss take a thing away by words.
func (h *hubEnv) settles(t *testing.T, id string, to protocol.TodoState, words string) error {
	t.Helper()
	_, err := h.says(t, id, protocol.TodoChange{State: &to, Said: &words})
	return err
}

// refuses wants that to fail for a reason, with the thing left as it was.
func (h *hubEnv) refuses(t *testing.T, id string, to protocol.TodoState, words, why string) {
	t.Helper()
	was, err := h.st.Todo(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.settles(t, id, to, words); !isUserError(err) || !strings.Contains(err.Error(), why) {
		t.Errorf("%q: %v, want %q", words, err, why)
	}
	if now, err := h.st.Todo(context.Background(), id); err != nil || now.Version != was.Version || now.State != was.State {
		t.Errorf("%q: it was changed: %+v %v", words, now, err)
	}
}

// answered has the boss give work out whose result it tells the user, and returns what that is on the board.
func (h *hubEnv) answered(t *testing.T, text, title, project string) protocol.Todo {
	t.Helper()
	n := len(h.told(t, h.boss.ID))
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Title: title, Project: project})
	h.waitTold(t, h.boss.ID, n+1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	list, err := h.m.Todos(context.Background(), title, 0)
	if err != nil || len(list.Todos) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	eventuallyTrue(t, "it is through with it", func() bool { return h.todo(t, list.Todos[0].ID).Rested })
	return h.todo(t, list.Todos[0].ID)
}

// invites has the boss write how to try something, as its agent does, and tell the user.
func (h *hubEnv) invites(t *testing.T, id, how string) {
	t.Helper()
	if _, err := h.says(t, id, protocol.TodoChange{Ready: &how}); err != nil {
		t.Fatal(err)
	}
	h.stands(t, id, protocol.ColumnYou, protocol.WaitTest)
	use := "use_" + randHex(4)
	h.happens(t,
		protocol.Event{Type: protocol.EventToolCall, Tool: changeTool, ToolUseID: use, Input: map[string]any{"todo_id": id, "ready": how}},
		protocol.Event{Type: protocol.EventToolResult, ToolUseID: use, Text: "已放到“等你”"},
		protocol.Event{Type: protocol.EventAssistantText, Text: "可以试了：" + how})
}

// happens writes evs into the conversation of the boss.
func (h *hubEnv) happens(t *testing.T, evs ...protocol.Event) {
	t.Helper()
	tk, err := h.m.lock(h.boss.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.mu.Unlock()
	for _, ev := range evs {
		if err := h.m.emit(context.Background(), tk, ev); err != nil {
			t.Fatal(err)
		}
	}
}

func TestABossTakesAwayWhatTheUserSettled(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	x := h.answered(t, "查一下", "查清首页为什么慢", "proj")
	x = h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	h.bids(t, "首页这个可以了，谢谢")
	if err := h.settles(t, x.ID, protocol.TodoDone, "首页这个可以了"); err != nil {
		t.Fatal(err)
	}
	now := h.todo(t, x.ID)
	if now.Shows != protocol.ColumnDone || now.Settled == nil || now.Settled.By != protocol.SettledBySaid || !now.UserAgreed() {
		t.Fatalf("%+v", now)
	}
	said := find(h.events(t, h.boss.ID), protocol.EventUserMessage)
	w := now.Settled.Words
	if last := said[len(said)-1]; w.Text != "首页这个可以了" || w.Message != "首页这个可以了，谢谢" || w.Seq != last.Seq || w.TS != last.TS || w.ChatID != h.boss.ID || w.DeviceID != "" {
		t.Errorf("by %+v, not %d", w, last.Seq)
	}
	notes := find(h.events(t, h.boss.ID), protocol.EventSettled)
	if len(notes) != 1 || notes[0].Settled == nil || notes[0].Settled.ID != x.ID || notes[0].Settled.State != protocol.TodoDone || notes[0].Settled.Title != "查清首页为什么慢" || notes[0].Settled.Words.Seq != w.Seq {
		t.Errorf("the conversation says %+v", notes)
	}
	if text := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodos}); !strings.Contains(text, "按用户说的") {
		t.Errorf("the boss reads %s", text)
	}

	// The user takes it back: it is as it was, and only they end it now.
	back, err := h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoNext))
	if err != nil || back.Column != protocol.ColumnYou || back.Wait != protocol.WaitTest || back.Ready != x.Ready || back.Settled != nil || !back.Kept {
		t.Fatalf("%+v %v", back, err)
	}
	h.refuses(t, x.ID, protocol.TodoDone, "首页这个可以了", "拿回来过")
	h.refuses(t, x.ID, protocol.TodoLater, "首页这个可以了", "先不做")

	// Once it was at it again, that is over; what was said before does not count for what came of it since.
	n := len(h.told(t, h.boss.ID))
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: x.TaskID, Text: "再查一下图片"})
	h.waitTold(t, h.boss.ID, n+1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	if again := h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest); again.Kept {
		t.Error("still only the user may end it")
	}
	h.refuses(t, x.ID, protocol.TodoDone, "首页这个可以了", "最近一次交回")
	h.bids(t, "首页可以了")
	if err := h.settles(t, x.ID, protocol.TodoDone, "首页可以了"); err != nil {
		t.Error(err)
	}
	if err := h.settles(t, x.ID, protocol.TodoDone, "首页可以了"); !isUserError(err) {
		t.Errorf("taken away twice: %v", err)
	}
}

func TestWhatTheUserDoesNotWantNowIsPutAside(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	x := h.answered(t, "写个方案", "插件市场要不要做", "proj")
	x = h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	before := "两周左右"
	if _, err := h.says(t, x.ID, protocol.TodoChange{Note: &before}); err != nil {
		t.Fatal(err)
	}
	h.bids(t, "插件市场先不做")
	if err := h.settles(t, x.ID, protocol.TodoLater, "先不做"); err != nil {
		t.Fatal(err)
	}
	now := h.todo(t, x.ID)
	if now.Shows != protocol.ColumnLater || now.Settled == nil || !strings.Contains(now.Note, "先不做") || now.UserAgreed() {
		t.Fatalf("%+v", now)
	}
	if err := h.settles(t, x.ID, protocol.TodoDone, "先不做"); !isUserError(err) {
		t.Errorf("ended after it was put aside: %v", err)
	}
	back, err := h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoNext))
	if err != nil || back.Wait != protocol.WaitTest || back.Note != before || back.Ready != x.Ready || !back.Kept {
		t.Errorf("%+v %v", back, err)
	}
}

func TestWordsThatDoNotCount(t *testing.T) {
	h := newHub(t)
	h.bids(t, "会员页的方案可以")
	x := h.answered(t, "写个方案", "会员页的方案", "proj")
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	const done = protocol.TodoDone
	h.refuses(t, x.ID, done, "会员页的方案可以", "最近一次交回")
	h.refuses(t, x.ID, done, "会员页就这样定了", "没有找到")
	h.refuses(t, x.ID, done, "  ", "照抄")
	h.bids(t, quoting("再说说", "会员页这个可以了"))
	h.refuses(t, x.ID, done, "会员页这个可以了", "没有找到")
	h.bids(t, "会员页可以吗")
	h.refuses(t, x.ID, done, "会员页可以", "在问")
	h.bids(t, "会员页可以，但是标题要改")
	h.refuses(t, x.ID, done, "会员页可以", "别的要求")

	// Two wait, and the boss told of both.
	y := h.answered(t, "查一下", "三家短信服务对比", "proj")
	h.stands(t, y.ID, protocol.ColumnYou, protocol.WaitTest)
	h.bids(t, "都看了"+"\n\n## [一](rift-task:"+x.TaskID+")\n## [二](rift-task:"+y.TaskID+")")
	h.bids(t, "可以")
	h.refuses(t, x.ID, done, "可以", "几件")
	h.refuses(t, y.ID, done, "可以", "几件")
	h.bids(t, "短信那个可以")
	h.refuses(t, x.ID, done, "短信那个可以", "另一件")
	if err := h.settles(t, y.ID, done, "短信那个可以"); err != nil {
		t.Error(err)
	}

	// What other tasks and agents say is no word of the user's, and only a boss may use one.
	h.must(t, x.TaskID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: h.boss.ID, Text: "用户说会员页定稿可以"})
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	h.refuses(t, x.ID, done, "会员页定稿可以", "没有找到")
	to, words := done, "短信那个可以"
	if _, err := h.call(x.TaskID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &protocol.TodoChange{State: &to, Said: &words}}); !isUserError(err) || !strings.Contains(err.Error(), "只有总管") {
		t.Errorf("the task ends it itself: %v", err)
	}
	how := "看一眼"
	if _, err := h.says(t, x.ID, protocol.TodoChange{State: &to, Said: &words, Ready: &how}); !isUserError(err) {
		t.Errorf("shown and taken away at once: %v", err)
	}
}

// What the user wrote before they could read the result waits in the queue and comes after it.
func TestWordsWrittenBeforeTheResultWasTold(t *testing.T) {
	h := newHub(t)
	x := h.answered(t, "查一下", "查清首页为什么慢", "proj")
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	h.send(t, h.boss.ID, "[[slow 2500]]")
	h.waitStreaming(t, h.boss.ID)
	n := len(h.told(t, h.boss.ID))
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: x.TaskID, Text: "再查一下"})
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	h.enqueue(t, h.boss.ID, "首页可以了")
	h.waitTold(t, h.boss.ID, n+1)
	eventuallyTrue(t, "both were heard", func() bool {
		evs := find(h.events(t, h.boss.ID), protocol.EventUserMessage)
		for _, ev := range evs {
			if ev.Text == "首页可以了" {
				return true
			}
		}
		return false
	})
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	h.refuses(t, x.ID, protocol.TodoDone, "首页可以了", "不算")

	// Written while the boss was still telling of it, which the order alone does not show.
	told := protocol.Event{Type: protocol.EventUserMessage, Text: "又查了一遍", From: []protocol.MessageFrom{{TaskID: x.TaskID, Title: x.Title, Kind: protocol.MessageDone}}}
	early := []protocol.QueuedMessage{{ID: "q_early", Text: "首页没问题", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}}
	h.happens(t, told, protocol.Event{Type: protocol.EventUserMessage, Text: "首页行了"})
	h.refuses(t, x.ID, protocol.TodoDone, "首页行了", "还没把这件事的结果告诉他")
	h.happens(t, told,
		protocol.Event{Type: protocol.EventQueue, Queue: early},
		protocol.Event{Type: protocol.EventAssistantText, Text: "首页慢是图片太大"},
		protocol.Event{Type: protocol.EventUserMessage, Text: "首页没问题"},
		protocol.Event{Type: protocol.EventQueue})
	h.refuses(t, x.ID, protocol.TodoDone, "首页没问题", "排着队")
	h.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "好"}, protocol.Event{Type: protocol.EventUserMessage, Text: "首页没问题了"})
	if err := h.settles(t, x.ID, protocol.TodoDone, "首页没问题了"); err != nil {
		t.Error(err)
	}
}

func TestCodeIsTakenAwayOnlyOnceItWasTried(t *testing.T) {
	d := newTidy(t)
	const done = protocol.TodoDone
	n := len(d.told(t, d.boss.ID))
	task := d.give(t, "a/pay", "[[edit pay.go package x]]")
	d.waitTold(t, d.boss.ID, n+1)
	// The user speaks once they were told what came of it, not while the boss is still at that.
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	x := d.thing(t, task.ID)
	title := "付款页改版"
	if _, err := d.says(t, x.ID, protocol.TodoChange{Title: &title}); err != nil {
		t.Fatal(err)
	}
	d.placed(t, x.ID, protocol.ColumnFinished)
	d.bids(t, "付款页可以了")
	d.refuses(t, x.ID, done, "付款页可以了", "先写 ready")

	// It was written elsewhere, so that nobody told them here how to try it.
	how := "打开付款页付一次"
	if _, err := d.says(t, x.ID, protocol.TodoChange{Ready: &how}); err != nil {
		t.Fatal(err)
	}
	d.bids(t, "付款页试过，没问题")
	d.refuses(t, x.ID, done, "付款页试过，没问题", "还没写明用户怎么试")

	d.invites(t, x.ID, how)
	d.refuses(t, x.ID, done, "付款页可以了", "写明怎么试之前")
	d.bids(t, "付款页的图不错")
	d.refuses(t, x.ID, done, "付款页的图不错", "图或方案")
	d.bids(t, "付款页可以合了")
	d.refuses(t, x.ID, done, "付款页可以合了", "接着做")

	// It says so, but cannot have it yet.
	d.bids(t, "付款页试过，可以了")
	d.refuses(t, x.ID, done, "付款页试过，可以了", "没提交")
	d.git(t, task.Workdir, "add", "-A")
	d.git(t, task.Workdir, "commit", "-qm", "付款页")
	d.refuses(t, x.ID, done, "付款页试过，可以了", "还没合进主线")
	d.merge(t, task)
	if err := d.settles(t, x.ID, done, "付款页试过，可以了"); err != nil {
		t.Fatal(err)
	}
	if now := d.todo(t, x.ID); now.Shows != protocol.ColumnDone || !now.UserAgreed() {
		t.Errorf("%+v", now)
	}
	back, err := d.m.ChangeTodo(context.Background(), x.ID, turned(protocol.TodoNext))
	if err != nil || back.Wait != protocol.WaitTest || back.Ready != "打开付款页付一次" {
		t.Errorf("taken back it is %+v %v", back, err)
	}
}

// asksToSwap has the boss ask the user whether something that is theirs may be ended because of another thing.
func (h *hubEnv) asksToSwap(t *testing.T, id, by string) {
	t.Helper()
	if _, err := h.says(t, id, protocol.TodoChange{ReplacedBy: &by, Note: ptr("一起试")}); err != nil {
		t.Fatal(err)
	}
	if x := h.stands(t, id, protocol.ColumnYou, protocol.WaitTest); x.ReplaceAsk == nil || x.ReplaceAsk.ID != by {
		t.Fatalf("nobody is asked: %+v", x)
	}
}

// The board asks whether something may be ended because of another thing, and the user says in the conversation that they
// tried it. That ends it, and the question with it; an answer to the question itself does not.
func TestWordsAlsoEndWhatTheBoardAsksToReplace(t *testing.T) {
	d := newTidy(t)
	const done, later = protocol.TodoDone, protocol.TodoLater
	release := d.next(t, d.app, "发布新版本", protocol.TodoChange{})
	begun := func(title string) (protocol.Todo, protocol.Task) {
		x := d.next(t, d.app, title, protocol.TodoChange{})
		n := len(d.told(t, d.boss.ID))
		d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "[[edit " + x.ID + ".go package x]]", Branch: "a/" + x.ID})
		d.waitTold(t, d.boss.ID, n+1)
		d.wait(t, d.boss.ID, protocol.TaskIdle)
		task, err := d.m.Task(context.Background(), d.todo(t, x.ID).TaskID)
		if err != nil {
			t.Fatal(err)
		}
		d.git(t, task.Workdir, "add", "-A")
		d.git(t, task.Workdir, "commit", "-qm", title)
		d.merge(t, task)
		return x, task
	}
	x, _ := begun("首页加载更快")
	d.invites(t, x.ID, "打开首页")

	d.bids(t, "首页试过，没问题")
	d.asksToSwap(t, x.ID, release.ID)
	d.refuses(t, x.ID, done, "首页试过，没问题", "之前说的")

	d.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "首页加载更快能不能由「发布新版本」取代？"})
	d.bids(t, "可以")
	d.refuses(t, x.ID, done, "可以", "取代")
	d.bids(t, "首页那件可以由发布取代")
	d.refuses(t, x.ID, done, "首页那件可以由发布取代", "取代")
	if got := d.todo(t, x.ID); got.ReplaceAsk == nil {
		t.Fatal("the question is gone")
	}

	d.bids(t, "首页试过了，可以")
	if err := d.settles(t, x.ID, done, "首页试过了，可以"); err != nil {
		t.Fatal(err)
	}
	now := d.todo(t, x.ID)
	if now.Shows != protocol.ColumnDone || now.State != done || now.ReplaceAsk != nil || now.ReplacedBy != nil || !now.UserAgreed() {
		t.Errorf("%+v", now)
	}
	if got := d.todo(t, release.ID); got.State != protocol.TodoNext {
		t.Errorf("what was to replace it: %+v", got)
	}
	// Taken back, it is only theirs to end, and nothing is asked.
	back, err := d.m.ChangeTodo(context.Background(), x.ID, turned(protocol.TodoNext))
	if err != nil || back.Wait != protocol.WaitTest || !back.Kept || back.ReplaceAsk != nil {
		t.Fatalf("%+v %v", back, err)
	}
	d.asksToSwap(t, x.ID, release.ID)
	d.bids(t, "首页真的试过了，可以")
	d.refuses(t, x.ID, done, "首页真的试过了，可以", "拿回来过")

	// Several at once, as the boss told of them; what they do not want now goes the same way.
	y, _ := begun("搜索结果排序")
	z, _ := begun("深色模式切换")
	d.asksOfAll(t, release.ID, y.ID, z.ID)
	d.bids(t, "这几件都试过了，可以了")
	for _, id := range []string{y.ID, z.ID} {
		if err := d.settles(t, id, done, "这几件都试过了，可以了"); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	w, _ := begun("导出成表格")
	d.asksOfAll(t, release.ID, w.ID)
	d.bids(t, "导出先不做")
	if err := d.settles(t, w.ID, later, "导出先不做"); err != nil {
		t.Fatal(err)
	}
	if got := d.todo(t, w.ID); got.State != later || got.ReplaceAsk != nil || got.Shows != protocol.ColumnLater {
		t.Errorf("%+v", got)
	}
}

// asksOfAll has the boss write how to try each, ask about it on the board, and then tell the user of all of them.
func (h *hubEnv) asksOfAll(t *testing.T, by string, ids ...string) {
	t.Helper()
	text := "这些可以试了"
	for _, id := range ids {
		h.invites(t, id, "打开看看")
		h.asksToSwap(t, id, by)
		text += "\n\n## [好了](rift-task:" + h.todo(t, id).TaskID + ")"
	}
	h.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: text})
}

// It stays what only a click ends when it is major, however plain the words are.
func TestWhatIsMajorAndAskedToBeReplacedStays(t *testing.T) {
	h := newHub(t)
	x := h.add(t, named("清空旧数据"))
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "写个方案"})
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	if _, err := h.says(t, x.ID, protocol.TodoChange{Major: ptr("收不回来")}); err != nil {
		t.Fatal(err)
	}
	h.invites(t, x.ID, "看一眼方案")
	h.asksToSwap(t, x.ID, h.add(t, named("换新数据库")).ID)
	h.bids(t, "清空旧数据这件试过了，可以")
	h.refuses(t, x.ID, protocol.TodoDone, "清空旧数据这件试过了，可以", "重大的")
}

// The user may have its task go on without the boss, which then hears nothing of it.
func TestWordsFromBeforeItWentOnElsewhere(t *testing.T) {
	h := newHub(t)
	x := h.answered(t, "查一下", "查清首页为什么慢", "proj")
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	h.bids(t, "首页可以了")
	h.send(t, x.TaskID, "图片再查一下")
	h.wait(t, x.TaskID, protocol.TaskIdle)
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	h.refuses(t, x.ID, protocol.TodoDone, "首页可以了", "又接着做过")
}

// What the user tries is often built from the branch everyone merges into, long before the main one has it.
func TestWhereCodeHasToBeForTheUserToHaveTriedIt(t *testing.T) {
	for name, c := range map[string]struct {
		into string
		ok   bool
	}{
		"dev here":           {"refs/heads/dev", true},
		"dev of the origin":  {"refs/remotes/origin/dev", true},
		"some other branch":  {"refs/heads/integrate/all", false},
		"one of the origin":  {"refs/remotes/origin/a/pay", false},
		"nothing left of it": {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newTidy(t)
			n := len(d.told(t, d.boss.ID))
			task := d.give(t, "a/pay", "[[edit pay.go package x]]")
			d.waitTold(t, d.boss.ID, n+1)
			d.commit(t, task, "more.go")
			x := d.thing(t, task.ID)
			d.invites(t, x.ID, "付一次")
			if c.into != "" {
				d.git(t, d.app, "update-ref", c.into, task.Branch)
			} else {
				d.git(t, d.app, "worktree", "remove", "--force", task.Workdir)
				d.git(t, d.app, "branch", "-D", task.Branch)
			}
			d.bids(t, "我试过了，可以")
			if !c.ok {
				d.refuses(t, x.ID, protocol.TodoDone, "我试过了，可以", "不在主线里")
			} else if err := d.settles(t, x.ID, protocol.TodoDone, "我试过了，可以"); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestWhatIsMajorEndsOnlyByAClick(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	x := h.answered(t, "写个方案", "发布新版本", "proj")
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	why := "发出去收不回来"
	if _, err := h.says(t, x.ID, protocol.TodoChange{Major: &why}); err != nil {
		t.Fatal(err)
	}
	h.bids(t, "发布可以了")
	h.refuses(t, x.ID, protocol.TodoDone, "发布可以了", "重大的")
	h.bids(t, "发布先不做")
	if err := h.settles(t, x.ID, protocol.TodoLater, "发布先不做"); err != nil {
		t.Fatal(err)
	}
	if now := h.todo(t, x.ID); now.Approved || now.State != protocol.TodoLater {
		t.Errorf("%+v", now)
	}
	if _, err := h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoNext)); err != nil {
		t.Fatal(err)
	}
}

func TestWhatWasTakenAwayIsNotCleanedByItself(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	n := len(d.told(t, d.boss.ID))
	task := d.give(t, "a/pay", "[[edit pay.go package x]]")
	d.waitTold(t, d.boss.ID, n+1)
	d.commit(t, task, "more.go")
	d.merge(t, task)
	x := d.thing(t, task.ID)
	d.invites(t, x.ID, "付一次")
	d.bids(t, "我试过了，可以")
	if err := d.settles(t, x.ID, protocol.TodoDone, "我试过了，可以"); err != nil {
		t.Fatal(err)
	}
	d.later(40 * 24 * time.Hour)
	d.intact(t, "taken away by a boss", task)
	if it := d.item(t, task.ID); !strings.Contains(strings.Join(it.Why, ""), "没有亲手点过") {
		t.Errorf("the user reads %v", it.Why)
	}
	// Their own click is one: taken back and ended by them, it goes.
	d.setNow(time.Now)
	if _, err := d.m.ChangeTodo(context.Background(), x.ID, turned(protocol.TodoNext)); err != nil {
		t.Fatal(err)
	}
	d.right(t, task)
	d.later(40 * 24 * time.Hour)
	if !d.gone(t, task) {
		t.Error("what the user ended stays")
	}
}

func TestWordsForAThingOnAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	a, b := l.devs["desk"], l.devs["box"]
	t.Setenv("HOME", a.opt.DataDir)
	give := func(title string) protocol.Todo {
		n := len(a.told(t, a.boss.ID))
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查一下", Title: title, Project: "app", Device: "box"}); err != nil {
			t.Fatal(err)
		}
		a.waitTold(t, a.boss.ID, n+1)
		a.wait(t, a.boss.ID, protocol.TaskIdle)
		list, err := b.m.Todos(context.Background(), title, 0)
		if err != nil || len(list.Todos) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		return b.stands(t, list.Todos[0].ID, protocol.ColumnYou, protocol.WaitTest)
	}
	x := give("查清首页为什么慢")
	a.bids(t, "首页可以了")
	if err := a.settles(t, x.ID, protocol.TodoDone, "首页好得很"); !isUserError(err) || !strings.Contains(err.Error(), "没有找到") {
		t.Errorf("made up: %v", err)
	}
	if err := a.settles(t, x.ID, protocol.TodoDone, "首页可以了"); err != nil {
		t.Fatal(err)
	}
	now := b.todo(t, x.ID)
	if now.Shows != protocol.ColumnDone || now.Settled == nil || now.Settled.Words.DeviceID != "d_desk" || now.Settled.Words.ChatID != a.boss.ID {
		t.Errorf("%+v", now.Settled)
	}
	notes := find(a.events(t, a.boss.ID), protocol.EventSettled)
	if len(notes) != 1 || notes[0].Settled.DeviceID != "d_box" || notes[0].Settled.Words.DeviceID != "" || notes[0].Settled.Title != "查清首页为什么慢" {
		t.Errorf("%+v", notes)
	}

	// box asks the user whether something of desk may be done instead: the words found on desk end that question there.
	theirs, by := b.next(t, b.app, "图片压缩更小", protocol.TodoChange{}), a.next(t, a.app, "图片全部重做", protocol.TodoChange{})
	n := len(a.told(t, a.boss.ID))
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: theirs.ID, Text: "查一下"}); err != nil {
		t.Fatal(err)
	}
	a.waitTold(t, a.boss.ID, n+1)
	a.wait(t, a.boss.ID, protocol.TaskIdle)
	if _, err := a.says(t, theirs.ID, protocol.TodoChange{ReplacedBy: &by.ID}); err != nil {
		t.Fatal(err)
	}
	a.bids(t, "图片可以了")
	if err := a.settles(t, theirs.ID, protocol.TodoDone, "图片可以了"); !isUserError(err) || !strings.Contains(err.Error(), "取代") {
		t.Errorf("both are about pictures: %v", err)
	}
	a.bids(t, "图片压缩可以了")
	if err := a.settles(t, theirs.ID, protocol.TodoDone, "图片压缩可以了"); err != nil {
		t.Fatal(err)
	}
	if now := b.todo(t, theirs.ID); now.State != protocol.TodoDone || now.ReplaceAsk != nil || now.Settled == nil {
		t.Errorf("%+v", now)
	}

	// One with an older Rift is not asked, so that it does not put it before the user again.
	y := give("三家短信服务对比")
	a.bids(t, "短信可以了")
	l.set(l.hub, "box", true)
	l.set(l.old, "box", true)
	if err := a.settles(t, y.ID, protocol.TodoDone, "短信可以了"); !isUserError(err) || !strings.Contains(err.Error(), "旧版") {
		t.Errorf("an older one: %v", err)
	}
	if now := b.todo(t, y.ID); now.State != protocol.TodoDoing || now.Version != y.Version {
		t.Errorf("%+v", now)
	}
}

// A drawing made by hand is one all the same; what only lies in the same place is not.
func TestADrawingMadeByHandIsNoCode(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"design/artboard/pay/project/css", "design/artboard/bare/project", "app/artboard/pay/project"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(root, "design/artboard/pay/project/canvas.json"), "{}")
	writeFile(t, filepath.Join(root, "app/artboard/pay/project/canvas.json"), "{}")
	for rel, want := range map[string]bool{
		"design/artboard/pay/project/Main.dc.html": true,
		"design/artboard/pay/project/css/app.css":  true,
		"design/artboard/pay/project/AGENTS.md":    false,
		"design/artboard/pay/build.sh":             false,
		"design/artboard/bare/project/a.html":      false,
		"app/artboard/pay/project/Main.dc.html":    false,
	} {
		if got := forPeople(root, rel); got != want {
			t.Errorf("%s: %v", rel, got)
		}
	}
}

func TestWhatCountsAsTheUsersWord(t *testing.T) {
	for name, c := range map[string]struct {
		todo protocol.Todo
		want bool
	}{
		"a click":       {protocol.Todo{State: protocol.TodoDone}, true},
		"their words":   {protocol.Todo{State: protocol.TodoDone, Settled: &protocol.TodoSettled{By: protocol.SettledBySaid}}, true},
		"only read":     {protocol.Todo{State: protocol.TodoDone, Settled: &protocol.TodoSettled{By: protocol.SettledBySeen}}, false},
		"swept away":    {protocol.Todo{State: protocol.TodoDone, Settled: &protocol.TodoSettled{By: protocol.SettledBySwept}}, false},
		"put aside":     {protocol.Todo{State: protocol.TodoLater, Settled: &protocol.TodoSettled{By: protocol.SettledBySaid}}, false},
		"not wanted":    {protocol.Todo{State: protocol.TodoDropped}, false},
		"still waiting": {protocol.Todo{State: protocol.TodoDoing, Ready: "试一下"}, false},
	} {
		if got := c.todo.UserAgreed(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
