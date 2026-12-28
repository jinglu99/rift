package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

func makeBoss(b protocol.NewBoss) protocol.AgentHubRequest {
	return protocol.AgentHubRequest{Action: protocol.HubMakeBoss, Boss: &b}
}

// agree has the user say yes to req, which has to be asked for whatever the task may do.
func (b *bossed) agree(t *testing.T, id string, n protocol.NewBoss) {
	t.Helper()
	b.lockTask(t, id, func(x *task) {
		if got := b.m.decideHub(x, makeBoss(n)); got != policy.Ask {
			t.Errorf("before a yes: %s", got)
		}
		input := map[string]any{"name": n.Name, "duty": n.Duty}
		if n.Projects != nil {
			input["projects"] = n.Projects
		}
		b.m.approveHub(x, "mcp__rift__create_boss", input)
	})
}

func (b *bossed) named(name string) protocol.Category {
	list := b.m.Categories()
	if i := slices.IndexFunc(list, func(c protocol.Category) bool { return c.Ways.Name == name }); i >= 0 {
		return list[i]
	}
	return protocol.Category{}
}

func TestMakesABossTheUserAskedFor(t *testing.T) {
	ctx := context.Background()
	b := newBossed(t)
	b.workdir = b.app
	talk := b.create(t, protocol.PermissionAll, "[[slow 3000]]")
	want := protocol.NewBoss{Name: "小南", Duty: "热点系列", Projects: []string{"app"}}
	if _, err := b.call(talk.ID, makeBoss(want)); !isUserError(err) || b.named("小南").ID != "" {
		t.Fatalf("made without a yes: %v", err)
	}
	b.agree(t, talk.ID, want)
	// A yes is for what was shown.
	if _, err := b.call(talk.ID, makeBoss(protocol.NewBoss{Name: "小西", Duty: "热点系列"})); !isUserError(err) {
		t.Errorf("another one was made: %v", err)
	}
	out, err := b.call(talk.ID, makeBoss(want))
	if err != nil {
		t.Fatal(err)
	}
	c := b.named("小南")
	if c.Name != "热点系列" || c.BossTaskID == "" || !slices.Equal(c.Also, []string{b.app}) || !strings.Contains(out, "和小北一起负责") {
		t.Fatalf("%+v %s", c, out)
	}
	if task, err := b.m.Task(ctx, c.BossTaskID); err != nil || task.Role != protocol.RoleBoss || task.Title != "小南" {
		t.Errorf("%+v %v", task, err)
	}
	b.lockTask(t, talk.ID, func(x *task) {
		if got := b.m.decideHub(x, makeBoss(want)); got != policy.Ask {
			t.Errorf("one yes makes two: %s", got)
		}
	})
	list, err := b.call(talk.ID, makeBoss(protocol.NewBoss{}))
	if err != nil || !strings.Contains(list, "小南：负责热点系列，在工作") || !strings.Contains(list, "阿满") {
		t.Errorf("%s %v", list, err)
	}
	for why, n := range map[string]protocol.NewBoss{
		"已经有叫":     {Name: "小北"},
		"没有「nope」": {Name: "小东", Projects: []string{"nope"}},
	} {
		b.agree(t, talk.ID, n)
		if _, err := b.call(talk.ID, makeBoss(n)); !isUserError(err) || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	if b.named("小东").ID != "" {
		t.Error("one was made all the same")
	}
}

func TestMakesNoBossOnAnothersWord(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	talk := b.create(t, protocol.PermissionAll, "[[slow 1500]]")
	n := protocol.NewBoss{Name: "小南"}
	b.lockTask(t, talk.ID, func(x *task) { x.byOthers = true })
	if _, err := b.call(talk.ID, makeBoss(n)); !isUserError(err) || !strings.Contains(err.Error(), "不是用户说的") {
		t.Errorf("%v", err)
	}
	if b.named("小南").ID != "" {
		t.Error("it was made")
	}
}
