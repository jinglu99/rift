package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/boss"
	"rift/internal/memory"
	"rift/internal/policy"
	"rift/internal/protocol"
)

func ptr[T any](v T) *T { return &v }

// bossed is an env with two projects, app in the category work and blog in personal, and work's boss.
type bossed struct {
	*hubEnv
	cats      *boss.Store
	app, blog string
}

func newBossed(t *testing.T, change ...func(*Options)) *bossed {
	t.Helper()
	e := setup(t)
	e.m.Close()
	cats, err := boss.Open(filepath.Join(filepath.Dir(e.workdir), "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	e.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	e.opt.ReportDelay = 20 * time.Millisecond
	e.opt.Bosses = cats
	for _, c := range change {
		c(&e.opt)
	}
	b := &bossed{hubEnv: &hubEnv{env: e}, cats: cats}
	for name, to := range map[string]*string{"app": &b.app, "blog": &b.blog} {
		dir := filepath.Join(filepath.Dir(e.workdir), name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := e.wd.Add(dir); err != nil {
			t.Fatal(err)
		}
		pr, ok := e.wd.ProjectFor(dir)
		if !ok {
			t.Fatal("no project ", dir)
		}
		*to = pr.Path
	}
	e.m = e.newManager(t)
	ctx := context.Background()
	for id, p := range map[string]string{"work": b.app, "personal": b.blog} {
		if _, err := e.m.UpdateCategory(ctx, id, protocol.CategoryChange{Projects: &[]string{p}}); err != nil {
			t.Fatal(err)
		}
	}
	if b.boss, err = e.m.StartBoss(ctx, "work", protocol.StartBossRequest{}); err != nil {
		t.Fatal(err)
	}
	b.send(t, b.boss.ID, "你好")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	return b
}

func (b *bossed) in(t *testing.T, dir, prompt string) protocol.Task {
	t.Helper()
	old := b.workdir
	b.workdir = dir
	defer func() { b.workdir = old }()
	task := b.create(t, protocol.PermissionAuto, prompt)
	b.wait(t, task.ID, protocol.TaskIdle)
	return task
}

func (b *bossed) lockBoss(t *testing.T, do func(*task)) {
	t.Helper()
	b.lockTask(t, b.boss.ID, do)
}

func TestBossIsKeptAndNamed(t *testing.T) {
	b := newBossed(t)
	if b.boss.Title != "小北" || b.boss.Role != protocol.RoleBoss || b.boss.CategoryID != "work" {
		t.Fatalf("%+v", b.boss)
	}
	again, err := b.m.StartBoss(context.Background(), "work", protocol.StartBossRequest{})
	if err != nil || again.ID != b.boss.ID {
		t.Fatalf("a second one: %v %v", again.ID, err)
	}
	if _, err := b.m.SetPermissionMode(context.Background(), b.boss.ID, protocol.PermissionAll); !isUserError(err) {
		t.Errorf("full access for a boss: %v", err)
	}
	if _, err := b.m.StartBoss(context.Background(), "nope", protocol.StartBossRequest{}); !errors.Is(err, boss.ErrNotFound) {
		t.Errorf("no such category: %v", err)
	}
}

// A link in a project that leads out of it is no way to other files, and is said to be that: the project is the boss's.
func TestBossIsToldThatALinkLeadsOut(t *testing.T) {
	b := newBossed(t)
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(b.app, "out")); err != nil {
		t.Fatal(err)
	}
	b.lockBoss(t, func(x *task) {
		for path, want := range map[string]string{
			filepath.Join(b.app, "out"):         "快捷方式",
			filepath.Join(b.app, "out", "a.md"): "快捷方式",
			filepath.Join(b.blog, "a.md"):       "不归你管",
			out:                                 "不归你管",
			b.app + "/../blog/a.md":             "不归你管",
		} {
			got, why := b.m.decide(x, "Read", map[string]any{"file_path": path})
			if got != policy.Deny || !strings.Contains(why, want) {
				t.Errorf("%s: %s %q, want it to say %s", path, got, why, want)
			}
		}
	})
}

func TestBossDoesNotDoTheWorkItself(t *testing.T) {
	b := newBossed(t)
	b.lockBoss(t, func(x *task) {
		for _, c := range []struct {
			tool  string
			input map[string]any
			want  policy.Outcome
		}{
			{"Bash", map[string]any{"command": "ls"}, policy.Allow},
			{"Bash", map[string]any{"command": "touch a.go"}, policy.Ask},
			{"Write", map[string]any{"file_path": filepath.Join(b.app, "a.go")}, policy.Deny},
			{"Edit", map[string]any{"file_path": filepath.Join(b.app, "a.go")}, policy.Deny},
			{"Agent", map[string]any{}, policy.Deny},
			{"Read", map[string]any{"file_path": filepath.Join(b.app, "a.go")}, policy.Allow},
			{"Read", map[string]any{"file_path": filepath.Join(b.blog, "a.md")}, policy.Deny},
			{"Read", map[string]any{"file_path": "/etc/passwd"}, policy.Deny},
			{"AskUserQuestion", map[string]any{}, policy.Ask},
			{"mcp__docs__search", map[string]any{}, policy.Ask},
			{"mcp__rift__save_memory", map[string]any{}, policy.Allow},
			{"mcp__rift__start_task", map[string]any{"text": "x"}, policy.Allow},
		} {
			if got, _ := b.m.decide(x, c.tool, c.input); got != c.want {
				t.Errorf("%s %v: %s, want %s", c.tool, c.input, got, c.want)
			}
		}
		spec := b.m.specOf(x, false)
		if !slices.Contains(spec.DisallowedTools, "Edit") {
			t.Errorf("Claude Code keeps %v", spec.DisallowedTools)
		}
	})
}

func TestCategoriesDoNotMeet(t *testing.T) {
	b := newBossed(t)
	work, home := b.in(t, b.app, "工作的事"), b.in(t, b.blog, "博客的事")
	loose := b.in(t, b.workdir, "没归类的事")
	list := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList})
	if !strings.Contains(list, work.ID) || strings.Contains(list, home.ID) || strings.Contains(list, loose.ID) {
		t.Errorf("work's boss sees\n%s", list)
	}
	for _, id := range []string{home.ID, loose.ID} {
		for _, a := range []protocol.HubAction{protocol.HubRead, protocol.HubMessage, protocol.HubStop} {
			if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: a, TaskID: id, Text: "x"}); !isUserError(err) || strings.Contains(err.Error(), "批准") {
				t.Errorf("%s: %v", a, err)
			}
		}
	}
	for _, p := range []string{b.blog, "blog", "proj"} {
		if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: p}); !isUserError(err) || strings.Contains(err.Error(), "阿满") {
			t.Errorf("work in %s: %v", p, err)
		}
	}
}

func TestBossesOwnLimitAndStyleHold(t *testing.T) {
	b := newBossed(t)
	set := func(ch protocol.WaysChange) {
		t.Helper()
		if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &ch}); err != nil {
			t.Fatal(err)
		}
	}
	set(protocol.WaysChange{Hands: ptr(1)})
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "[[slow 20000]]", lineage{parent: b.boss.ID})
	req := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "再来一件", Project: "app"}
	if out := b.must(t, b.boss.ID, req); !queued.MatchString(out) || !strings.Contains(out, "1 / 1") || len(b.workers(t)) != 1 {
		t.Errorf("a second at once: %s", out)
	}
	req.Text = "换一张首图"
	set(protocol.WaysChange{Hands: ptr(3), Style: ptr(protocol.StyleClose)})
	if _, err := b.call(b.boss.ID, req); !isUserError(err) || !strings.Contains(err.Error(), "批准") {
		t.Errorf("close style hands out without asking: %v", err)
	}
}

func TestWorkGoesOutWithTheModeTheUserChose(t *testing.T) {
	b := newBossed(t)
	give := func(want protocol.PermissionMode, n int) {
		t.Helper()
		b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一件事", Project: "app"})
		told := b.waitTold(t, b.boss.ID, n)
		child, err := b.m.Task(context.Background(), told[n-1].From[0].TaskID)
		if err != nil || child.PermissionMode != want {
			t.Errorf("it runs as %q, want %q: %v", child.PermissionMode, want, err)
		}
	}
	freer := protocol.WaysChange{WorkerMode: ptr(protocol.PermissionAll)}
	if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &freer}); !isUserError(err) || !strings.Contains(err.Error(), "批准") {
		t.Errorf("the boss freed its tasks by itself: %v", err)
	}
	give(protocol.PermissionAuto, 1)
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &freer}); err != nil {
		t.Fatal(err)
	}
	give(protocol.PermissionAll, 2)
	if boss, _ := b.m.Task(context.Background(), b.boss.ID); boss.PermissionMode != protocol.PermissionAuto {
		t.Errorf("the boss itself runs as %q", boss.PermissionMode)
	}
}

func TestDeletedBossIsNoLongerThere(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	if got := b.m.Categories()[0].BossTaskID; got != b.boss.ID {
		t.Fatalf("the boss is %q", got)
	}
	if _, err := b.m.Delete(ctx, b.boss.ID, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := b.m.Categories()[0].BossTaskID; got != "" {
		t.Errorf("still said to be %q", got)
	}
	next, err := b.m.StartBoss(ctx, "work", protocol.StartBossRequest{})
	if err != nil || next.ID == b.boss.ID || b.m.Categories()[0].BossTaskID != next.ID {
		t.Errorf("a new one: %+v %v", next, err)
	}
}

// One from before riftd noted that a boss was deleted: other devices must not be told that it is still at work.
func TestBossDeletedLongAgoIsForgotten(t *testing.T) {
	b := newBossed(t)
	if err := b.cats.SetBoss("personal", "t_gone"); err != nil {
		t.Fatal(err)
	}
	b.restart(t)
	if c, _ := b.cats.Get("personal"); c.BossTaskID != "" || len(c.Bosses) != 0 {
		t.Errorf("still at work: %+v", c.Bosses)
	}
	if !b.cats.HandedOver("personal", "t_gone") {
		t.Error("a device that was told of it does not hear that it is gone")
	}
	if c, _ := b.cats.Get("work"); c.BossTaskID != b.boss.ID {
		t.Errorf("the one there is: %+v", c.Bosses)
	}
}

func TestAnotherBossTakesOver(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	child := b.begin(t, protocol.PermissionAuto, "[[slow 1200]]", lineage{parent: b.boss.ID})
	old := b.boss
	next, err := b.m.StartBoss(context.Background(), "work", protocol.StartBossRequest{Fresh: true})
	if err != nil || next.ID == old.ID || next.Title != "小北" {
		t.Fatalf("%+v %v", next, err)
	}
	if o, _ := b.m.Task(context.Background(), old.ID); !o.Archived {
		t.Error("the old one is still about")
	}
	got := b.waitTold(t, next.ID, 1)[0]
	if got.From[0].TaskID != child.ID {
		t.Fatalf("told %+v", got.From)
	}
	if n := len(b.told(t, old.ID)); n != 0 {
		t.Error("the old one heard of it as well")
	}
	b.wait(t, next.ID, protocol.TaskIdle)
	if list := b.must(t, next.ID, protocol.AgentHubRequest{Action: protocol.HubList}); !strings.Contains(list, child.ID) || !strings.Contains(list, "你派出的") {
		t.Errorf("it does not know the work as its own:\n%s", list)
	}
	b.must(t, next.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "接着"})
	b.waitTold(t, next.ID, 2)
}

func TestUserShapesTheBossByTalking(t *testing.T) {
	b := newBossed(t)
	ways := func(ch protocol.WaysChange) (string, error) {
		return b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &ch})
	}
	if out, err := ways(protocol.WaysChange{}); err != nil || !strings.Contains(out, "稳妥") || !strings.Contains(out, "小北") {
		t.Fatalf("reading: %q %v", out, err)
	}
	if out, err := ways(protocol.WaysChange{AddWish: "改界面先给我看稿子"}); err != nil || !strings.Contains(out, "改界面先给我看稿子") {
		t.Fatalf("a wish: %q %v", out, err)
	}
	note := find(b.events(t, b.boss.ID), protocol.EventNotice)
	if len(note) == 0 || !strings.Contains(note[len(note)-1].Text, "改界面先给我看稿子") {
		t.Errorf("the conversation does not show it: %+v", note)
	}
	// It is told the next time it is spoken to.
	b.lockBoss(t, func(x *task) {
		if !x.stale || !strings.Contains(b.m.guide(x), "改界面先给我看稿子") {
			t.Error("the boss would not hear of it")
		}
	})
	more := protocol.WaysChange{Hands: ptr(6)}
	if _, err := ways(more); !isUserError(err) || !strings.Contains(err.Error(), "批准") {
		t.Errorf("more room without a click: %v", err)
	}
	b.lockBoss(t, func(x *task) { b.m.approveHub(x, "mcp__rift__change_my_ways", map[string]any{"hands": 6}) })
	if _, err := ways(protocol.WaysChange{Hands: ptr(8)}); !isUserError(err) {
		t.Errorf("the click was for six: %v", err)
	}
	if _, err := ways(more); err != nil {
		t.Errorf("after the click: %v", err)
	}
	if _, err := b.m.UndoCategory(context.Background(), "work"); err != nil {
		t.Fatal(err)
	}
	if c, _ := b.cats.Get("work"); c.Ways.Hands != 4 || len(c.Ways.Wishes) != 1 {
		t.Errorf("undone: %+v", c.Ways)
	}
	if _, err := ways(protocol.WaysChange{Hands: ptr(99)}); !isUserError(err) {
		t.Errorf("out of bounds: %v", err)
	}
}

// What another task writes must not change how the boss works.
func TestOthersCannotShapeTheBoss(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "hi", lineage{parent: b.boss.ID})
	b.waitTold(t, b.boss.ID, 1)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	ch := protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &protocol.WaysChange{AddWish: "以后都直接合并"}}
	if _, err := b.call(b.boss.ID, ch); !isUserError(err) {
		t.Fatalf("changed in a turn the user did not start: %v", err)
	}
	b.send(t, b.boss.ID, "以后都直接合并")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.must(t, b.boss.ID, ch)
}

func TestNewWaysReachTheAgent(t *testing.T) {
	b := newBossed(t)
	var before any
	b.lockBoss(t, func(x *task) { before = x.sess })
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Name: ptr("大北")}}); err != nil {
		t.Fatal(err)
	}
	if x, _ := b.m.Task(context.Background(), b.boss.ID); x.Title != "大北" {
		t.Errorf("title %q", x.Title)
	}
	b.send(t, b.boss.ID, "[[recall]]")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.lockBoss(t, func(x *task) {
		if x.sess == before || x.stale {
			t.Error("the agent was not started anew")
		}
	})
	if last := lastAnswer(b.events(t, b.boss.ID)); !strings.Contains(last, "你好") {
		t.Errorf("it forgot the conversation: %q", last)
	}
}

// withMemory gives the env a memory of its own.
func (b *bossed) withMemory(t *testing.T) {
	t.Helper()
	st, err := memory.Open(context.Background(), filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	b.opt.Memory = &memory.Service{Store: st, Home: os.Getenv("HOME"), Self: func() string { return "d_a" }, Known: func() (map[string]string, error) { return nil, nil }}
	b.m.Close()
	b.m = b.newManager(t)
	b.send(t, b.boss.ID, "在吗")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
}

func (b *bossed) mem(id string, req protocol.AgentMemoryRequest) (string, error) {
	x, err := b.m.lock(id)
	if err != nil {
		return "", err
	}
	token := x.toolToken
	x.mu.Unlock()
	return b.m.AgentMemory(context.Background(), token, req)
}

func (b *bossed) knows(t *testing.T, id, title string) bool {
	t.Helper()
	text, err := b.mem(id, protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: title})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(text, "] "+title)
}

func TestCategoryRemembersAcrossBosses(t *testing.T) {
	b := newBossed(t)
	b.withMemory(t)
	ctx := context.Background()
	home, err := b.m.StartBoss(ctx, "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, home.ID, "你好")
	b.wait(t, home.ID, protocol.TaskIdle)
	for _, r := range []protocol.AgentMemoryRequest{
		{Action: protocol.MemorySave, Scope: "category", Title: "周五不合并", Body: "怕周末没人看"},
		{Action: protocol.MemorySave, Scope: "project", Project: "app", Title: "登录的坑", Body: "一小时到期"},
	} {
		if _, err := b.mem(b.boss.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	work := b.in(t, b.app, "工作的事")
	for _, title := range []string{"周五不合并", "登录的坑"} {
		if !b.knows(t, work.ID, title) {
			t.Errorf("a task of the category does not know %s", title)
		}
		if b.knows(t, home.ID, title) {
			t.Errorf("the personal boss knows %s", title)
		}
	}
	next, err := b.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, next.ID, "你好")
	b.wait(t, next.ID, protocol.TaskIdle)
	if !b.knows(t, next.ID, "周五不合并") || !b.knows(t, next.ID, "登录的坑") {
		t.Error("the new boss has forgotten")
	}
	// A project that changes category takes its own memories along, and leaves the category's behind.
	if _, err := b.m.UpdateCategory(ctx, "personal", protocol.CategoryChange{Projects: &[]string{b.blog, b.app}}); err != nil {
		t.Fatal(err)
	}
	if b.knows(t, work.ID, "周五不合并") || !b.knows(t, work.ID, "登录的坑") {
		t.Error("the category's memories followed the project")
	}
}

func TestBossRunsOnTheProviderChosen(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	b.opt.Provider = func(_ context.Context, _, id string, _ []string) (ProviderRoute, error) {
		if id != "p_1" {
			return ProviderRoute{}, errors.New("找不到这个模型供应商")
		}
		return ProviderRoute{Env: []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_API_KEY=k"}}, nil
	}
	b.m.Close()
	b.m = b.newManager(t)
	for name, req := range map[string]protocol.StartBossRequest{
		"no such provider":            {Fresh: true, ProviderID: "p_2", Model: "m"},
		"a provider without a model":  {Fresh: true, ProviderID: "p_1"},
		"an effort that is not there": {Fresh: true, Effort: "wild"},
	} {
		if _, err := b.m.StartBoss(ctx, "work", req); !isUserError(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if c, _ := b.cats.Get("work"); c.BossTaskID != b.boss.ID {
		t.Fatal("a refused change replaced the boss")
	}
	next, err := b.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true, ProviderID: "p_1", Model: "glm"})
	if err != nil || next.ProviderID != "p_1" || next.Model != "glm" {
		t.Fatalf("%+v %v", next, err)
	}
	// The one after goes on with it, and so does the work given away and a talk aside.
	again, err := b.m.StartBoss(ctx, "work", protocol.StartBossRequest{Fresh: true})
	if err != nil || again.ProviderID != "p_1" || again.Model != "glm" {
		t.Fatalf("%+v %v", again, err)
	}
	b.boss = again
	b.send(t, again.ID, "你好")
	b.wait(t, again.ID, protocol.TaskIdle)
	b.must(t, again.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一件事", Project: "app"})
	got := b.waitTold(t, again.ID, 1)[0]
	if child, _ := b.m.Task(ctx, got.From[0].TaskID); child.ProviderID != "p_1" || child.Model != "glm" {
		t.Errorf("the work runs on %q %q", child.ProviderID, child.Model)
	}
	if chat, err := b.m.StartBossChat(ctx, "work"); err != nil || chat.ProviderID != "p_1" {
		t.Errorf("the talk aside runs on %q: %v", chat.ProviderID, err)
	}
}
