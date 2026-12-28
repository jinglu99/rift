package tasks

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// shared is a bossed whose project app, work's, the boss of personal looks after as well.
func shared(t *testing.T) (b *bossed, other protocol.Task) {
	t.Helper()
	b = newBossed(t)
	b.workdir = b.app
	ctx := context.Background()
	other, err := b.m.StartBoss(ctx, "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.m.UpdateCategory(ctx, "personal", protocol.CategoryChange{Also: &[]string{b.app}}); err != nil {
		t.Fatal(err)
	}
	// Its agent has to be there to ask for anything.
	b.send(t, other.ID, "你好")
	b.wait(t, other.ID, protocol.TaskIdle)
	return b, other
}

func TestTwoBossesLookAfterOneProject(t *testing.T) {
	b, other := shared(t)
	ctx := context.Background()
	theirs := b.begin(t, protocol.PermissionAuto, "修登录", lineage{parent: b.boss.ID, giver: protocol.RoleBoss, category: "work"})
	b.wait(t, theirs.ID, protocol.TaskIdle)

	// It sees what goes on there without having been told, and where it is said to be.
	if list := b.must(t, other.ID, protocol.AgentHubRequest{Action: protocol.HubList}); !strings.Contains(list, theirs.ID) {
		t.Errorf("it does not see the other's work:\n%s", list)
	}
	b.must(t, other.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: theirs.ID})
	b.must(t, other.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查一下登录怎么做的", Project: "app"})
	all, err := b.m.Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == other.ID })
	if i < 0 {
		t.Fatal("nothing was given away")
	}
	mine := all[i]
	if mine.CategoryID != "personal" || theirs.CategoryID != "" {
		t.Errorf("they work for %q and %q", mine.CategoryID, theirs.CategoryID)
	}
	// What came of it goes to the one that gave it, and to nobody else.
	if got := b.waitTold(t, other.ID, 1)[0]; got.From[0].TaskID != mine.ID {
		t.Errorf("told %+v", got.From)
	}
	for _, m := range b.told(t, b.boss.ID) {
		if m.From[0].TaskID == mine.ID {
			t.Error("the other boss heard of it")
		}
	}
	list, err := b.m.Todos(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if j := slices.IndexFunc(list.Todos, func(x protocol.Todo) bool { return x.TaskID == mine.ID }); j < 0 || list.Todos[j].CategoryID != "personal" {
		t.Errorf("on the board: %+v", list.Todos)
	}
	// The one the project belongs to sees that too; what else the other looks after stays its own.
	if list := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList}); !strings.Contains(list, mine.ID) {
		t.Errorf("the first does not see the other's work:\n%s", list)
	}
	refusedFor := func(who, project string) {
		t.Helper()
		if _, err := b.call(who, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: project}); err == nil {
			t.Errorf("%s got into %s", who, project)
		}
	}
	refusedFor(b.boss.ID, "blog")
	b.lockTask(t, other.ID, func(x *task) {
		for p, want := range map[string]bool{b.app: true, b.blog: true, "/etc": false} {
			if got, _ := b.m.decide(x, "Read", map[string]any{"file_path": filepath.Join(p, "a")}); (got == policy.Allow) != want {
				t.Errorf("reading %s: %s", p, got)
			}
		}
	})
	// To have another's work stop is for the user to say.
	b.lockTask(t, other.ID, func(x *task) {
		if got := b.m.decideHub(x, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: theirs.ID}); got != policy.Ask {
			t.Errorf("it stops the other's work: %s", got)
		}
		if got := b.m.decideHub(x, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: mine.ID}); got != policy.Allow {
			t.Errorf("its own: %s", got)
		}
	})

	if _, err := b.m.UpdateCategory(ctx, "personal", protocol.CategoryChange{Also: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	refusedFor(other.ID, "app")
}

func TestOnlyABossOfFewerDevicesLooksAfterAProjectAsWell(t *testing.T) {
	b, other := shared(t)
	ctx := context.Background()
	b.m.opt.SelfDeviceID = func() string { return "d_here" }
	b.m.opt.DeviceName = func(id string) string { return strings.TrimPrefix(id, "d_") }
	set := func(id string, ch protocol.CategoryChange) error {
		_, err := b.m.UpdateCategory(ctx, id, ch)
		return err
	}
	devices := func(ids ...string) *[]string { return &ids }
	in := func() bool { return b.m.looksAfter("personal", b.app) }
	if !in() {
		t.Fatal("it does not look after it")
	}
	// The project is kept to one device now, and the other boss is not.
	if err := set("work", protocol.CategoryChange{Devices: devices("d_here")}); err != nil {
		t.Fatal(err)
	}
	if in() {
		t.Error("one that may be on any device still gets at it")
	}
	if _, err := b.call(other.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: "app"}); err == nil {
		t.Error("it gives work away there")
	}
	if err := set("personal", protocol.CategoryChange{Devices: devices("d_here")}); err != nil || !in() {
		t.Errorf("kept to the same one: %v", err)
	}
	if err := set("personal", protocol.CategoryChange{Also: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	if err := set("personal", protocol.CategoryChange{Devices: devices("d_here", "d_home")}); err != nil {
		t.Fatal(err)
	}
	refused(t, "one with more devices", set("personal", protocol.CategoryChange{Also: &[]string{b.app}}), "还能用 home")
	if err := set("personal", protocol.CategoryChange{Devices: devices()}); err != nil {
		t.Fatal(err)
	}
	refused(t, "one without limits", set("personal", protocol.CategoryChange{Also: &[]string{b.app}}), "不限设备")
	refused(t, "no project", set("personal", protocol.CategoryChange{Also: &[]string{"/nowhere"}}), "没有这个项目")
}

func TestAProjectGoesToWhoLooksAfterItAsWell(t *testing.T) {
	b, _ := shared(t)
	ctx := context.Background()
	if _, err := b.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Projects: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	c, _ := b.cats.Get("personal")
	if !slices.Contains(c.Projects, b.app) || len(c.Also) != 0 {
		t.Errorf("%+v", c)
	}
	// Asked for by a boss, a project of another becomes one of both.
	if _, err := b.cats.Update("work", protocol.CategoryChange{Ways: &protocol.WaysChange{AddProject: b.app}}); err != nil {
		t.Fatal(err)
	}
	c, _ = b.cats.Get("work")
	if !slices.Contains(c.Also, b.app) || b.cats.Of(b.app) != "personal" {
		t.Errorf("%+v", c)
	}
}
