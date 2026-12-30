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

// placed waits until a thing is in a column, as clients that know all of them put it.
func (h *hubEnv) placed(t *testing.T, id string, col protocol.TodoColumn) protocol.Todo {
	t.Helper()
	var x protocol.Todo
	eventuallyTrue(t, "it shows as "+string(col), func() bool {
		x = h.todo(t, id)
		return x.Shows == col
	})
	return x
}

// thing is what a task does on the board.
func (h *hubEnv) thing(t *testing.T, task string) protocol.Todo {
	t.Helper()
	list, err := h.st.TodosOf(context.Background(), task)
	if err != nil || len(list) == 0 {
		t.Fatal("not on the board: ", err)
	}
	return list[0]
}

func (h *hubEnv) says(t *testing.T, id string, ch protocol.TodoChange) (string, error) {
	t.Helper()
	return h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &ch})
}

// What a task of a boss is through with is for the boss to check, unless it plainly changed no code.
func TestWhereTheWorkOfABossShows(t *testing.T) {
	d := newTidy(t)
	if _, err := d.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: ptr(protocol.PermissionAll)}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(d.app, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(d.app, "docs", "old.md"), "旧的")
	d.git(t, d.app, "add", "-A")
	d.git(t, d.app, "commit", "-qm", "文档")
	for name, c := range map[string]struct {
		branch, text string
		// more is what the user then has it do.
		more string
		want protocol.TodoColumn
	}{
		"an answer":                      {"a/answer", "查一下", "", protocol.ColumnYou},
		"a plan":                         {"a/plan", "[[edit docs/plan.md 方案]]", "", protocol.ColumnYou},
		"code":                           {"a/code", "[[edit main.go package x]]", "", protocol.ColumnFinished},
		"orders for agents":              {"a/orders", "[[edit AGENTS.md 规矩]]", "", protocol.ColumnFinished},
		"a file nobody can tell about":   {"a/odd", "[[edit kept.txt 改]]", "", protocol.ColumnFinished},
		"an answer, in the project":      {"", "查一下", "", protocol.ColumnYou},
		"a look around, in the project":  {"", "看一下", "[[bash ls]]", protocol.ColumnYou},
		"some command, in the project":   {"", "看一下", "[[bash make things]]", protocol.ColumnFinished},
		"code, in the project":           {"", "[[edit other.go package x]]", "", protocol.ColumnFinished},
		"a plan, in the project":         {"", "[[edit docs/here.md 方案]]", "", protocol.ColumnYou},
		"code, in the project of others": {"a/away", "[[edit " + filepath.Join(d.blog, "b.go") + " package x]]", "", protocol.ColumnFinished},
	} {
		t.Run(name, func(t *testing.T) {
			before, _ := d.m.Tasks(context.Background())
			d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: d.app, Branch: c.branch, Text: c.text, Title: name})
			task := d.newest(t, before)
			if c.more != "" {
				d.send(t, task.ID, c.more)
				eventuallyTrue(t, "it is through with that too", func() bool {
					return len(find(d.events(t, task.ID), protocol.EventTurnDone)) == 2 && d.todo(t, d.thing(t, task.ID).ID).Rested
				})
			}
			x := d.placed(t, d.thing(t, task.ID).ID, c.want)
			if old := map[bool]protocol.TodoColumn{true: protocol.ColumnYou, false: protocol.ColumnNow}[c.want == protocol.ColumnYou]; x.Column != old {
				t.Errorf("clients from before see it in %q, want %q", x.Column, old)
			}
			if c.want == protocol.ColumnYou && (x.Wait != protocol.WaitTest || x.Ready != lookAndSay) {
				t.Errorf("%+v", x)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(d.blog, "b.go")); err != nil {
		t.Errorf("nothing was written in the project of others: %v", err)
	}
}

// Everything about what is finished: how it gets to the user, goes on, and is put aside.
func TestFinishedWorkGoesOn(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	task := d.give(t, "a/login", "[[edit login.go package x]]")
	id := d.thing(t, task.ID).ID
	d.placed(t, id, protocol.ColumnFinished)

	over := turned(protocol.TodoDone)
	if _, err := d.says(t, id, over); !isUserError(err) || !strings.Contains(err.Error(), "怎么试") {
		t.Errorf("the boss ends code without a word on how to try it: %v", err)
	}
	how := "退出再登录一次"
	if _, err := d.call(task.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{Ready: &how}}); !isUserError(err) {
		t.Errorf("the task says itself that its code can be tried: %v", err)
	}
	d.placed(t, id, protocol.ColumnFinished)

	// Told more to do, it is at it again.
	d.send(t, task.ID, "[[slow 20000]]")
	d.wait(t, task.ID, protocol.TaskRunning)
	if x := d.placed(t, id, protocol.ColumnNow); x.Result != "" || x.Rested {
		t.Errorf("%+v", x)
	}
	// Stopped, it waits for the user, whoever did it.
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: task.ID})
	if x := d.stands(t, id, protocol.ColumnYou, protocol.WaitStopped); x.Halt == nil || x.Halt.Why != protocol.HaltTask || x.Halt.By == "" || x.Shows != protocol.ColumnYou {
		t.Errorf("stopped by the boss: %+v", x.Halt)
	}
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: task.ID, Text: "接着做"})
	d.placed(t, id, protocol.ColumnFinished)

	if _, err := d.says(t, id, protocol.TodoChange{Ready: &how}); err != nil {
		t.Fatal(err)
	}
	d.stands(t, id, protocol.ColumnYou, protocol.WaitTest)
	// Put aside and taken up again it is as it was, and the user still knows how to try it.
	if x, err := d.m.ChangeTodo(ctx, id, turned(protocol.TodoLater)); err != nil || x.Shows != protocol.ColumnLater {
		t.Fatalf("%+v %v", x, err)
	}
	if x, err := d.m.ChangeTodo(ctx, id, turned(protocol.TodoNext)); err != nil || x.Wait != protocol.WaitTest || x.Ready != how {
		t.Errorf("%+v %v", x, err)
	}
	// Only the user ends it.
	if x, err := d.m.ChangeTodo(ctx, id, turned(protocol.TodoDone)); err != nil || x.Shows != protocol.ColumnDone {
		t.Errorf("%+v %v", x, err)
	}
}

// The user may end what nobody has checked, and take that back: it is as it was, for the boss to check.
func TestWhatTheUserEndedComesBack(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	task := d.give(t, "a/login", "[[edit login.go package x]]")
	was := d.placed(t, d.thing(t, task.ID).ID, protocol.ColumnFinished)
	end := turned(protocol.TodoDone)
	end.Version = was.Version
	over, err := d.m.ChangeTodo(ctx, was.ID, end)
	if err != nil || over.Shows != protocol.ColumnDone || over.DoneAt == "" {
		t.Fatalf("%+v %v", over, err)
	}
	back := turned(protocol.TodoNext)
	back.Version = was.Version
	if _, err := d.m.ChangeTodo(ctx, was.ID, back); !isUserError(err) {
		t.Errorf("taken back from an old look at it: %v", err)
	}
	back.Version = over.Version
	if _, err := d.m.ChangeTodo(ctx, was.ID, back); err != nil {
		t.Fatal(err)
	}
	x := d.placed(t, was.ID, protocol.ColumnFinished)
	if x.State != protocol.TodoDoing || x.TaskID != task.ID || x.Result != was.Result || !x.Rested || x.DoneAt != "" {
		t.Errorf("%+v, was %+v", x, was)
	}
	still(t, "it does not stay with what is finished", func() bool { return d.todo(t, was.ID).Shows == protocol.ColumnFinished })
	if now, _ := d.m.Task(ctx, task.ID); now.Status != protocol.TaskIdle {
		t.Errorf("the task went on: %s", now.Status)
	}
	// The boss goes on with it as if nothing had been.
	how := "退出再登录一次"
	if _, err := d.says(t, was.ID, protocol.TodoChange{Ready: &how}); err != nil {
		t.Fatal(err)
	}
	d.stands(t, was.ID, protocol.ColumnYou, protocol.WaitTest)
}

func TestWhyWorkStandsStill(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	begin := func(text string) (task, id string) {
		h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Title: text, Project: "proj"})
		list, _ := h.m.Todos(ctx, text, 5)
		return list.Todos[0].TaskID, list.Todos[0].ID
	}
	task, crashed := begin("会出错的")
	h.stands(t, crashed, protocol.ColumnYou, protocol.WaitTest)
	h.send(t, task, "[[crash]]")
	if x := h.stands(t, crashed, protocol.ColumnYou, protocol.WaitStopped); x.Halt == nil || x.Halt.Why != protocol.HaltError {
		t.Errorf("failed: %+v", x.Halt)
	}
	task, halted := begin("[[slow 20000]]")
	h.wait(t, task, protocol.TaskRunning)
	if err := h.m.Interrupt(ctx, task); err != nil {
		t.Fatal(err)
	}
	if x := h.stands(t, halted, protocol.ColumnYou, protocol.WaitStopped); x.Halt == nil || x.Halt.Why != protocol.HaltUser {
		t.Errorf("stopped by the user: %+v", x.Halt)
	}
	task, cut := begin("[[slow 30000]]")
	h.wait(t, task, protocol.TaskRunning)
	h.m.Close()
	h.m = h.newManager(t)
	x := h.stands(t, cut, protocol.ColumnYou, protocol.WaitStopped)
	if x.Halt == nil || x.Halt.Why != protocol.HaltCut || x.Halt.Cause != protocol.CutRestart {
		t.Errorf("cut off: %+v", x.Halt)
	}
	// That it is not to be brought up again changes nothing about where it belongs.
	now, _ := h.m.Task(ctx, task)
	if _, err := h.m.ContinueLater(ctx, task, now.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	if x := h.todo(t, cut); x.Shows != protocol.ColumnYou {
		t.Errorf("put off: %+v", x)
	}
	if x := h.todo(t, halted); x.Halt == nil || x.Halt.Why != protocol.HaltUser {
		t.Errorf("after a restart: %+v", x.Halt)
	}
}

// One that says it is stuck is not through with its work.
func TestStuckWorkIsNotFinished(t *testing.T) {
	h := newHub(t)
	task := h.start(t, "[[slow 300]]")
	stuck := "等接口文档"
	h.must(t, task.ID, protocol.AgentHubRequest{Action: protocol.HubStatus, Blocked: &stuck})
	h.waitTold(t, h.boss.ID, 1)
	id := h.thing(t, task.ID).ID
	eventuallyTrue(t, "it rests", func() bool { return h.todo(t, id).Rested })
	still(t, "it passes for finished", func() bool { return h.todo(t, id).Shows == protocol.ColumnNow })
}

// Before 0.1.7 only the result told that a task was through.
func TestWhatWasFinishedBefore(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	code, plan := d.give(t, "a/code", "[[edit main.go package x]]"), d.give(t, "a/plan", "写方案")
	for _, x := range []protocol.Task{code, plan} {
		if _, err := d.st.ChangeTodo(ctx, d.thing(t, x.ID).ID, 0, func(t *protocol.Todo) error {
			t.Rested, t.Ready = false, ""
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if x := d.todo(t, d.thing(t, code.ID).ID); x.Shows != protocol.ColumnFinished || x.Column != protocol.ColumnNow {
		t.Errorf("%+v", x)
	}
	d.restart(t)
	d.placed(t, d.thing(t, plan.ID).ID, protocol.ColumnYou)
	d.placed(t, d.thing(t, code.ID).ID, protocol.ColumnFinished)
}

func TestReplacedThings(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	ctx := context.Background()
	old, by := d.give(t, "a/old", "[[edit old.go package x]]"), d.give(t, "a/new", "[[edit new.go package x]]")
	was, instead := d.placed(t, d.thing(t, old.ID).ID, protocol.ColumnFinished), d.thing(t, by.ID)
	users := d.add(t, named("用户加的事情"))
	if _, err := d.m.ChangeTodo(ctx, users.ID, protocol.TodoChange{Project: &d.app}); err != nil {
		t.Fatal(err)
	}
	why := "位置换了"
	replaced := func(by string) protocol.TodoChange { return protocol.TodoChange{ReplacedBy: &by, Note: &why} }
	for name, f := range map[string]func() error{
		"by itself":  func() error { _, err := d.says(t, was.ID, replaced(was.ID)); return err },
		"by nothing": func() error { _, err := d.says(t, was.ID, replaced("todo_nope")); return err },
		"said by its worker": func() error {
			ch := replaced(instead.ID)
			_, err := d.call(old.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: was.ID, Todo: &ch})
			return err
		},
	} {
		if err := f(); !isUserError(err) {
			t.Errorf("replaced %s: %v", name, err)
		}
	}
	d.send(t, old.ID, "[[slow 20000]]")
	d.wait(t, old.ID, protocol.TaskRunning)
	d.placed(t, was.ID, protocol.ColumnNow)
	if _, err := d.says(t, was.ID, replaced(instead.ID)); !isUserError(err) {
		t.Errorf("replaced while it is at it: %v", err)
	}
	if err := d.m.Interrupt(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	d.stands(t, was.ID, protocol.ColumnYou, protocol.WaitStopped)
	if _, err := d.says(t, was.ID, replaced(instead.ID)); err != nil {
		t.Fatal(err)
	}

	ended := func() map[string]protocol.Todo {
		list, err := d.m.Board(ctx, "", 50, true)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]protocol.Todo{}
		for _, x := range list.Todos {
			out[x.ID] = x
		}
		return out
	}
	if x := ended()[was.ID]; x.Shows != protocol.ColumnDone || x.State != protocol.TodoDropped || x.ReplacedBy == nil || x.ReplacedBy.ID != instead.ID || x.ReplacedBy.Why != why {
		t.Errorf("%+v", x)
	}
	if d.todo(t, was.ID).ID != "" {
		t.Error("a client from before gets it as something that is done")
	}
	// Nobody looked at what is in its folder: that stays until the user says so.
	d.git(t, old.Workdir, "add", "-A")
	d.git(t, old.Workdir, "commit", "-qm", "old")
	d.merge(t, old)
	d.later(0)
	d.intact(t, "replaced", old)
	if j, err := d.m.judge(ctx, old.ID, false); err != nil || j.approved || !strings.Contains(strings.Join(j.open, ""), "取代") {
		t.Errorf("%+v %v", j.open, err)
	}

	// What the user added is theirs to end.
	if _, err := d.says(t, users.ID, replaced(instead.ID)); err != nil {
		t.Fatal(err)
	}
	x := ended()[users.ID]
	if x.State != protocol.TodoNext || x.ReplaceAsk == nil || x.Note != "" || x.Shows != protocol.ColumnYou || x.Column != protocol.ColumnNext {
		t.Fatalf("%+v", x)
	}
	no := ""
	if x, _ = d.m.ChangeTodo(ctx, users.ID, protocol.TodoChange{Version: x.Version, ReplacedBy: &no}); x.ReplaceAsk != nil || x.Shows != protocol.ColumnNext {
		t.Errorf("kept: %+v", x)
	}
	if _, err := d.says(t, users.ID, replaced(instead.ID)); err != nil {
		t.Fatal(err)
	}
	yes := protocol.TodoChange{ReplacedBy: &instead.ID}
	yes.State = ptr(protocol.TodoDropped)
	if x, _ = d.m.ChangeTodo(ctx, users.ID, yes); x.ReplacedBy == nil || x.ReplacedBy.Why != why || x.Shows != protocol.ColumnDone {
		t.Errorf("agreed to: %+v", x)
	}
	if x, _ = d.m.ChangeTodo(ctx, users.ID, turned(protocol.TodoNext)); x.ReplacedBy != nil || x.Shows != protocol.ColumnNext {
		t.Errorf("taken back: %+v", x)
	}
	// Without a word on what replaces it, it is not to be done.
	if x, _ = d.m.ChangeTodo(ctx, users.ID, turned(protocol.TodoDropped)); x.ReplacedBy != nil || x.State != protocol.TodoDropped {
		t.Errorf("dropped: %+v", x)
	}
}

// Something major the user never agreed to is not to be had by replacing it and bringing it up again.
func TestReplacingIsNoWayAroundTheUser(t *testing.T) {
	d := newTidy(t)
	major := "收不回来"
	add := func(title, why string) (string, error) {
		ch := named(title)
		if ch.Project = &d.app; why != "" {
			ch.Major = &why
		}
		return d.call(d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &ch})
	}
	for title, why := range map[string]string{"把旧数据全部删掉": major, "清理一下日志": "", "换一种登录方式": ""} {
		if _, err := add(title, why); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]string{}
	list, _ := d.m.Todos(context.Background(), "", 0)
	for _, x := range list.Todos {
		ids[x.Title] = x.ID
	}
	by := ids["清理一下日志"]
	for _, title := range []string{"把旧数据全部删掉", "换一种登录方式"} {
		if _, err := d.says(t, ids[title], protocol.TodoChange{ReplacedBy: &by}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := add("把旧数据全部删掉", ""); !isUserError(err) {
		t.Errorf("brought up again without a yes: %v", err)
	}
	if _, err := d.call(d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: d.app, Text: "删", Title: "把旧数据全部删掉"}); !isUserError(err) {
		t.Errorf("given away without a yes: %v", err)
	}
	if _, err := add("换一种登录方式", ""); err != nil {
		t.Errorf("an ordinary one cannot come up again: %v", err)
	}
}

func TestRepoWithoutCode(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	art := func(t *testing.T, dir string) {
		for name, text := range map[string]string{"design/a/.artifact.json": "{}", "design/a/.gitignore": ".artifact.json\n", "design/a/Main.html": "<p>", "design/a/look.css": "p{}"} {
			if err := os.MkdirAll(filepath.Join(dir, "design/a"), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, name), text)
		}
	}
	for name, c := range map[string]struct {
		do   func(t *testing.T, dir, branch string)
		want bool
	}{
		"nothing": {func(*testing.T, string, string) {}, true},
		"a drawing": {func(t *testing.T, dir, _ string) {
			art(t, dir)
			d.git(t, dir, "add", "-A")
			d.git(t, dir, "commit", "-qm", "图")
		}, true},
		"a drawing and css":         {func(t *testing.T, dir, _ string) { art(t, dir); writeFile(t, filepath.Join(dir, "app.css"), "p{}") }, false},
		"a page that is no drawing": {func(t *testing.T, dir, _ string) { writeFile(t, filepath.Join(dir, "index.html"), "<p>") }, false},
		"merged code": {func(t *testing.T, dir, branch string) {
			writeFile(t, filepath.Join(dir, "main.go"), "package x")
			d.git(t, dir, "add", "-A")
			d.git(t, dir, "commit", "-qm", "码")
			d.git(t, d.app, "merge", "-q", "--no-edit", branch)
		}, false},
		"code put away": {func(t *testing.T, dir, _ string) {
			writeFile(t, filepath.Join(dir, "kept.txt"), "改")
			d.git(t, dir, "stash")
		}, false},
		"another branch": {func(t *testing.T, dir, _ string) { d.git(t, dir, "checkout", "-qb", "else") }, false},
		"a branch git has no notes on": {func(t *testing.T, _, branch string) {
			d.git(t, d.app, "reflog", "expire", "--expire=all", "refs/heads/"+branch)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			branch := "b" + strings.ReplaceAll(name, " ", "-")
			dir := filepath.Join(t.TempDir(), "w")
			d.git(t, d.app, "worktree", "add", "-q", "-b", branch, dir)
			c.do(t, dir, branch)
			if got := repoWithoutCode(ctx, d.app, dir, branch); got != c.want {
				t.Errorf("without code: %v, want %v", got, c.want)
			}
			d.git(t, d.app, "worktree", "remove", "--force", dir)
			if name == "another branch" {
				d.git(t, d.app, "branch", "-D", "else")
			}
		})
	}
}

// The board is changed with the only connection to the database in hand. Whoever holds the task may need that, too.
func TestTheBoardDoesNotWaitForATaskThatStoresSomething(t *testing.T) {
	d := newTidy(t)
	old, by := d.give(t, "a/old", "改 old"), d.give(t, "a/new", "改 new")
	was, instead := d.thing(t, old.ID), d.thing(t, by.ID)
	x, err := d.m.lock(old.ID)
	if err != nil {
		t.Fatal(err)
	}
	said := make(chan error, 1)
	go func() {
		_, err := d.says(t, was.ID, protocol.TodoChange{ReplacedBy: &instead.ID, Note: ptr("换了")})
		said <- err
	}()
	time.Sleep(200 * time.Millisecond)
	within(t, "the task stores an event", func() {
		defer x.mu.Unlock()
		if err := d.m.emit(context.Background(), x, protocol.Event{Type: protocol.EventNotice, Text: "一条"}); err != nil {
			t.Error(err)
		}
	})
	if err := <-said; err != nil {
		t.Error(err)
	}
	if x := d.thing(t, by.ID); x.ID != instead.ID {
		t.Errorf("%+v", x)
	}
}
