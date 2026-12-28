package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

func named(s string) protocol.TodoChange { return protocol.TodoChange{Title: &s} }

func turned(s protocol.TodoState) protocol.TodoChange { return protocol.TodoChange{State: &s} }

func (h *hubEnv) add(t *testing.T, ch protocol.TodoChange) protocol.Todo {
	t.Helper()
	ch.Project = &h.workdir
	x, err := h.m.AddTodo(context.Background(), ch)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (h *hubEnv) todo(t *testing.T, id string) protocol.Todo {
	t.Helper()
	list, err := h.m.Todos(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list.Todos {
		if x.ID == id {
			return x
		}
	}
	return protocol.Todo{}
}

// stands waits until the thing shows in a column for a reason.
func (h *hubEnv) stands(t *testing.T, id string, col protocol.TodoColumn, why protocol.TodoWait) protocol.Todo {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		x := h.todo(t, id)
		if x.Column == col && x.Wait == why {
			return x
		}
		if time.Now().After(end) {
			t.Fatalf("it is in %q for %q, want %q for %q: %+v", x.Column, x.Wait, col, why, x)
		}
	}
}

func (h *hubEnv) board(id string, req protocol.AgentHubRequest) (string, error) {
	return h.call(id, req)
}

func TestUserKeepsTheBoard(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	x := h.add(t, named("登录改成手机号"))
	if x.Column != protocol.ColumnNext || x.AddedBy != nil || x.Version != 1 {
		t.Fatalf("%+v", x)
	}
	major := "会影响老用户"
	x, err := h.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: x.Version, Major: &major})
	if err != nil || x.Column != protocol.ColumnYou || x.Wait != protocol.WaitMajor {
		t.Fatalf("%+v %v", x, err)
	}
	if _, err := h.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: 1, Major: &major}); !isUserError(err) {
		t.Errorf("changed from an old look at it: %v", err)
	}
	yes := true
	if _, err := h.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Approved: &yes}); !isUserError(err) {
		t.Errorf("approved without having looked: %v", err)
	}
	if x, _ = h.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: x.Version, Approved: &yes}); x.Column != protocol.ColumnNext {
		t.Errorf("approved: %+v", x)
	}
	day := h.m.now().Format(time.DateOnly)
	later := turned(protocol.TodoLater)
	later.RemindAt = &day
	if x, _ = h.m.ChangeTodo(ctx, x.ID, later); x.Column != protocol.ColumnYou || x.Wait != protocol.WaitRemind {
		t.Errorf("on the day: %+v", x)
	}
	tomorrow := h.m.now().AddDate(0, 0, 1).Format(time.DateOnly)
	if x, _ = h.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{RemindAt: &tomorrow}); x.Column != protocol.ColumnLater {
		t.Errorf("before the day: %+v", x)
	}
	if x, _ = h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoDone)); x.Column != protocol.ColumnDone || x.DoneAt == "" {
		t.Errorf("done: %+v", x)
	}
	if x, _ = h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoDropped)); h.todo(t, x.ID).ID != "" {
		t.Error("what is dropped still shows")
	}
	if list, _ := h.m.Dropped(ctx); len(list) != 1 {
		t.Errorf("dropped: %+v", list)
	}
	if err := h.m.DeleteTodo(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.m.DeleteTodo(ctx, x.ID); !errors.Is(err, store.ErrNoTodo) {
		t.Errorf("deleted twice: %v", err)
	}
	secret, long, bad := "用 ghp_abcdefghijklmnopqrstuvwxyz0123456789 登录", strings.Repeat("长", todoTitle+1), "明天"
	for name, ch := range map[string]protocol.TodoChange{
		"no title": {}, "too long": named(long), "a secret": {Title: &day, Text: &secret}, "no such day": {Title: &day, RemindAt: &bad}, "no such project": {Title: &day, Project: &bad},
	} {
		if _, err := h.m.AddTodo(ctx, ch); !isUserError(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDoneThingsArePagedAndFound(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	for _, n := range []string{"登录", "注册", "支付"} {
		x := h.add(t, named(n+"改好"))
		if _, err := h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoDone)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := h.m.Todos(ctx, "", 2)
	if err != nil || len(list.Todos) != 2 || !list.MoreDone || list.Todos[0].Title != "支付改好" {
		t.Errorf("%+v %v", list, err)
	}
	if list, _ = h.m.Todos(ctx, "注册", 2); len(list.Todos) != 1 || list.MoreDone {
		t.Errorf("found %+v", list)
	}
	if list, _ = h.m.Todos(ctx, "100%", 2); len(list.Todos) != 0 {
		t.Errorf("found %+v", list)
	}
}

// Two that take it at once: one has it.
func TestOnlyOneTakesAThing(t *testing.T) {
	h := newHub(t)
	x := h.add(t, named("登录改成手机号"))
	a, b := h.working(t), h.working(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, id := range []string{a.ID, b.ID} {
		wg.Go(func() {
			_, errs[i] = h.board(id, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("taken by: %v, %v", errs[0], errs[1])
	}
	who := a.ID
	if errs[0] != nil {
		who = b.ID
	}
	if got := h.stands(t, x.ID, protocol.ColumnNow, ""); got.TaskID != who {
		t.Errorf("done by %s, want %s", got.TaskID, who)
	}
	other := h.add(t, named("另一件事情"))
	if _, err := h.board(who, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: other.ID}); !isUserError(err) {
		t.Errorf("two at once: %v", err)
	}
	if err := h.m.Interrupt(context.Background(), who); err != nil {
		t.Fatal(err)
	}
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitStopped)
	if _, err := h.m.Delete(context.Background(), who, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := h.stands(t, x.ID, protocol.ColumnNext, ""); got.TaskID != "" {
		t.Errorf("its task is gone, but %+v", got)
	}
}

func TestWhatAgentsMayNotDoToTheBoard(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	users := h.add(t, named("登录改成手机号"))
	a := h.working(t)
	ask := func(req protocol.AgentHubRequest) error {
		_, err := h.board(a.ID, req)
		return err
	}
	major, empty, note, yes, words := "会影响老用户", "", "以后再说", true, "换个说法"
	addMajor := named("把旧数据全部删掉")
	addMajor.Major = &major
	if err := ask(protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &addMajor}); err != nil {
		t.Fatal(err)
	}
	var mine protocol.Todo
	list, _ := h.m.Todos(ctx, "", 0)
	for _, x := range list.Todos {
		if x.Title == "把旧数据全部删掉" {
			mine = x
		}
	}
	if mine.AddedBy == nil || mine.AddedBy.TaskID != a.ID || mine.Wait != protocol.WaitMajor {
		t.Fatalf("%+v", mine)
	}
	change := func(id string, ch protocol.TodoChange) protocol.AgentHubRequest {
		return protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &ch}
	}
	put := turned(protocol.TodoLater)
	put.Note = &note
	for name, req := range map[string]protocol.AgentHubRequest{
		"approve what is major":              change(mine.ID, protocol.TodoChange{Approved: &yes}),
		"make it ordinary":                   change(mine.ID, protocol.TodoChange{Major: &empty}),
		"begin what is major":                {Action: protocol.HubTodoTake, TodoID: mine.ID},
		"put the user's aside":               change(users.ID, put),
		"write over the user's words":        change(users.ID, protocol.TodoChange{Text: &words}),
		"say that another's is done":         change(users.ID, turned(protocol.TodoDone)),
		"say what came of what is not its":   change(users.ID, protocol.TodoChange{Result: &words}),
		"decide that it is not to be done":   change(mine.ID, turned(protocol.TodoDropped)),
		"put aside without a reason":         change(mine.ID, turned(protocol.TodoLater)),
		"change what is not there":           change("todo_nope", protocol.TodoChange{Text: &words}),
		"add what is there in other words":   {Action: protocol.HubTodoAdd, Todo: ptr(named("登录改成手机号。"))},
		"add without a word on what it is":   {Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Text: &words}},
		"give away what the user must agree": {Action: protocol.HubStart, Text: "删", Project: "proj", TodoID: mine.ID},
	} {
		if err := ask(req); !isUserError(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ask(change(mine.ID, put)); err != nil {
		t.Errorf("put aside its own: %v", err)
	}
	if err := ask(change(mine.ID, turned(protocol.TodoNext))); !isUserError(err) {
		t.Errorf("take up what was put aside: %v", err)
	}
	// What the user decided against is not brought up again.
	drop := turned(protocol.TodoDropped)
	drop.Note = &note
	if _, err := h.m.ChangeTodo(ctx, users.ID, drop); err != nil {
		t.Fatal(err)
	}
	if err := ask(protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: ptr(named("登录改成手机号"))}); !isUserError(err) || !strings.Contains(err.Error(), note) {
		t.Errorf("brought up again: %v", err)
	}
	for i := range maxAdded - 1 {
		if err := ask(protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: ptr(named(strings.Repeat(string(rune('甲'+i)), 3)))}); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := ask(protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: ptr(named("最后一件"))}); !isUserError(err) {
		t.Errorf("one too many: %v", err)
	}
}

// Work a boss gives away is on the board until the user has tried it, and stays the same thing when sent back.
func TestWorkOfABossGoesOverTheBoard(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[edit login.go package x]]", Title: "登录不再掉线", Project: "proj"})
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	list, _ := h.m.Todos(ctx, "", 0)
	if len(list.Todos) != 1 || list.Todos[0].Title != "登录不再掉线" {
		t.Fatalf("%+v", list)
	}
	x := h.stands(t, list.Todos[0].ID, protocol.ColumnNow, "")
	if x.Shows != protocol.ColumnFinished || !x.Rested || x.Result == "" {
		t.Errorf("what came of it: %q", x.Result)
	}
	how := "退出再登录一次，等一小时"
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &protocol.TodoChange{Ready: &how}})
	x = h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	if _, err := h.m.TodoBack(ctx, x.ID, " "); !isUserError(err) {
		t.Errorf("sent back without a word: %v", err)
	}
	if _, err := h.m.TodoBack(ctx, x.ID, "还是会掉"); err != nil {
		t.Fatal(err)
	}
	h.waitTold(t, h.boss.ID, 2)
	back := h.stands(t, x.ID, protocol.ColumnNow, "")
	if back.TaskID != x.TaskID || !strings.Contains(back.Result, "还是会掉") {
		t.Errorf("%+v", back)
	}
	evs := find(h.events(t, x.TaskID), protocol.EventUserMessage)
	if last := evs[len(evs)-1]; last.Text != "还是会掉" || len(last.From) != 0 {
		t.Errorf("the task heard %+v", last)
	}
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "合在一起", OffBoard: true, Project: "proj"})
	if list, _ := h.m.Todos(ctx, "", 0); len(list.Todos) != 1 {
		t.Errorf("a merge is on the board: %+v", list.Todos)
	}
}

func TestATaskOfTheUsersDoesAThing(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	why := "会影响老用户"
	ch := named("登录改成手机号")
	ch.Major = &why
	x := h.add(t, ch)
	req := protocol.CreateTaskRequest{Workdir: h.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: "做这件事", ClientMsgID: "x1", TodoID: x.ID}
	if _, err := h.m.CreateAs(ctx, Creator{UserID: "u_amy"}, req); !isUserError(err) {
		t.Errorf("for a shared user: %v", err)
	}
	bad := req
	bad.Workdir, bad.ClientMsgID = "/nowhere", "x0"
	if _, err := h.m.Create(ctx, bad); err == nil {
		t.Fatal("made in no project")
	}
	if got := h.todo(t, x.ID); got.Wait != protocol.WaitMajor {
		t.Errorf("no task came of it, but %+v", got)
	}
	task, err := h.m.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest); got.TaskID != task.ID || got.Ready != lookAndSay {
		t.Errorf("%+v", got)
	}
	req.ClientMsgID = "x2"
	if _, err := h.m.Create(ctx, req); !isUserError(err) {
		t.Errorf("a second task for it: %v", err)
	}
	// What was begun goes on where it was once it is taken up again.
	if _, err := h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoLater)); err != nil {
		t.Fatal(err)
	}
	if got, err := h.m.ChangeTodo(ctx, x.ID, turned(protocol.TodoNext)); err != nil || got.State != protocol.TodoDoing || got.TaskID != task.ID {
		t.Errorf("%+v %v", got, err)
	}
}

// Nothing is over because its agent says so: the user has a look first, and before them the boss that gave the work.
func TestAnAgentSaysItIsDone(t *testing.T) {
	h := newHub(t)
	own := h.begin(t, protocol.PermissionAuto, "[[slow 20000]]", lineage{})
	h.wait(t, own.ID, protocol.TaskRunning)
	for name, a := range map[string]protocol.Task{"the user's own": own, "for a boss": h.working(t)} {
		x := h.add(t, named(name))
		h.must(t, a.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
		done := turned(protocol.TodoDone)
		req := protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &done}
		if _, err := h.call(a.ID, req); !isUserError(err) {
			t.Errorf("%s: done, without a word on what came of it: %v", name, err)
		}
		done.Result = ptr("不再掉线")
		h.must(t, a.ID, req)
		if a.ID == own.ID {
			h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
		} else if got := h.stands(t, x.ID, protocol.ColumnNow, ""); got.Shows != protocol.ColumnNow || got.Result != "不再掉线" {
			t.Errorf("it is still at it: %+v", got)
		}
	}
}

func TestTheBoardSurvivesARestart(t *testing.T) {
	h := newHub(t)
	x, held := h.add(t, named("登录改成手机号")), h.add(t, named("注册加提示"))
	a := h.working(t)
	h.must(t, a.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
	if _, _, err := h.m.holdTodo(context.Background(), held.ID, true); err != nil {
		t.Fatal(err)
	}
	h.m.Close()
	h.m = h.newManager(t)
	h.stands(t, x.ID, protocol.ColumnYou, protocol.WaitStopped)
	h.stands(t, held.ID, protocol.ColumnNext, "")
	if h.m.doingTodo(a.ID) != x.ID {
		t.Error("nobody knows who does it")
	}
}

func TestBoardsOfCategoriesAreApart(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	add := func(name, project string) protocol.Todo {
		ch := named(name)
		ch.Project = &project
		x, err := b.m.AddTodo(ctx, ch)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	work, loose := add("工作上的事", b.app), add("没归类的事", b.workdir)
	out := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodos})
	if !strings.Contains(out, work.ID) || strings.Contains(out, loose.ID) {
		t.Errorf("the boss of work sees:\n%s", out)
	}
	words := "x"
	for _, req := range []protocol.AgentHubRequest{
		{Action: protocol.HubTodoChange, TodoID: loose.ID, Todo: &protocol.TodoChange{Note: &words}},
		{Action: protocol.HubStart, Text: "做", Project: "app", TodoID: loose.ID},
	} {
		if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "没有这件事") {
			t.Errorf("%s: %v", req.Action, err)
		}
	}
	if x := b.todo(t, work.ID); x.CategoryID != "work" {
		t.Errorf("%+v", x)
	}
}

func TestAskingAboutAThing(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	answer := func(id string, n int) protocol.TodoTalk {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			list, err := h.m.TodoTalk(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(list) == n && list[n-1].Answer != "" {
				return list[n-1]
			}
			if time.Now().After(end) {
				t.Fatalf("no answer: %+v", list)
			}
		}
	}
	before, _ := h.m.Tasks(ctx)
	x := h.add(t, named("登录改成手机号"))
	if _, err := h.m.AskTodo(ctx, x.ID, "这是什么意思"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.AskTodo(ctx, x.ID, "还有呢"); !isUserError(err) {
		t.Errorf("two questions at once: %v", err)
	}
	// Nobody did it yet, so a new one answers, and leaves no task behind.
	if a := answer(x.ID, 1); a.Failed || a.From != nil || !strings.Contains(a.Answer, "这是什么意思") {
		t.Errorf("%+v", a)
	}
	if after, _ := h.m.Tasks(ctx); len(after) != len(before) {
		t.Errorf("%d tasks, there were %d", len(after), len(before))
	}
	a := h.working(t)
	out := h.must(t, a.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
	if !strings.Contains(out, "这是什么意思") {
		t.Errorf("who does it does not hear what was asked:\n%s", out)
	}
	if _, err := h.m.AskTodo(ctx, x.ID, "做到哪了"); err != nil {
		t.Fatal(err)
	}
	if got := answer(x.ID, 2); got.From == nil || got.From.TaskID != a.ID || got.Failed {
		t.Errorf("%+v", got)
	}
	none, err := h.m.AddTodo(ctx, named("没有项目的事"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.AskTodo(ctx, none.ID, "？"); !isUserError(err) {
		t.Errorf("nobody could answer: %v", err)
	}
	if _, err := h.m.TodoTalk(ctx, "todo_nope"); !errors.Is(err, store.ErrNoTodo) {
		t.Errorf("no such thing: %v", err)
	}
}

// Two tasks at work on the same file hear of it, once.
func TestTwoTasksOnOneFile(t *testing.T) {
	h := newHub(t)
	x := h.add(t, named("登录改成手机号"))
	a, b := h.working(t), h.working(t)
	h.must(t, a.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
	edit := func(id, file string) {
		t.Helper()
		y, err := h.m.lock(id)
		if err != nil {
			t.Fatal(err)
		}
		defer y.mu.Unlock()
		if err := h.m.emit(context.Background(), y, protocol.Event{Type: protocol.EventToolCall, Tool: "Edit", Input: map[string]any{"file_path": h.workdir + "/" + file}}); err != nil {
			t.Fatal(err)
		}
	}
	notes := func(id string) (out []string) {
		for _, ev := range find(h.events(t, id), protocol.EventNotice) {
			out = append(out, ev.Text)
		}
		return out
	}
	edit(a.ID, "login.go")
	edit(b.ID, "other.go")
	edit(b.ID, "login.go")
	edit(b.ID, "login.go")
	edit(a.ID, "login.go")
	for end := time.Now().Add(10 * time.Second); len(notes(a.ID)) == 0 || len(notes(b.ID)) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("they did not hear of it")
		}
	}
	time.Sleep(100 * time.Millisecond)
	for _, id := range []string{a.ID, b.ID} {
		if n := notes(id); len(n) != 1 || !strings.Contains(n[0], "login.go") {
			t.Errorf("%s heard %v", id, n)
		}
	}
	got := h.todo(t, x.ID).Clash
	if !slices.ContainsFunc(got, func(c protocol.TodoClash) bool { return c.TaskID == b.ID && c.File == "login.go" }) || len(got) != 1 {
		t.Errorf("the board says %+v", got)
	}
}
