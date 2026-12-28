package tasks

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/boss"
	"rift/internal/memory"
	"rift/internal/protocol"
)

// withinRig is a providerRig on device dev_a with a category work that has its project.
func withinRig(t *testing.T) (*providerRig, *boss.Store, func(devices ...string)) {
	t.Helper()
	r := newProviderRig(t)
	cats, err := boss.Open(filepath.Join(filepath.Dir(r.workdir), "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.opt.Bosses = cats
	cats.Self = r.opt.SelfDeviceID
	r.opt.DeviceName = func(id string) string { return map[string]string{"dev_a": "这台", "dev_b": "那台"}[id] }
	r.m.Close()
	r.m = r.newManager(t)
	p, _ := r.wd.ProjectFor(r.workdir)
	if _, err := r.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Projects: &[]string{p.Path}}); err != nil {
		t.Fatal(err)
	}
	return r, cats, func(devices ...string) {
		t.Helper()
		if _, err := r.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Devices: &devices}); err != nil {
			t.Fatal(err)
		}
	}
}

func refused(t *testing.T, what string, err error, says string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), says) {
		t.Errorf("%s: %v, want it refused with %q", what, err, says)
	}
}

func TestWorkStaysOnItsDevices(t *testing.T) {
	r, _, only := withinRig(t)
	ctx := context.Background()
	task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{})
	if err != nil {
		t.Fatal(err)
	}

	only("dev_b")
	const why = "「小北」的事只能在 那台 上做"
	_, err = r.createAs(Creator{}, protocol.CreateTaskRequest{})
	refused(t, "create", err, why)
	_, err = r.createAs(Creator{UserID: "u_2", Name: "x"}, protocol.CreateTaskRequest{})
	if err == nil {
		t.Error("a shared user got around it")
	}
	_, err = r.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "接着做", ClientMsgID: "w1"})
	refused(t, "send", err, why)
	_, err = r.m.Fork(ctx, Creator{}, task.ID, protocol.ForkTaskRequest{ClientMsgID: "w2", AtSeq: 1})
	refused(t, "fork", err, why)
	_, err = r.m.StartBoss(ctx, "work", protocol.StartBossRequest{})
	refused(t, "boss", err, why)
	if got, _ := r.m.Task(ctx, task.ID); got.Status != task.Status {
		t.Errorf("the task that was is now %s", got.Status)
	}
	if ev, err := r.opt.Store.Events(ctx, task.ID, 0, 0); err != nil || len(ev) == 0 {
		t.Errorf("its record is gone: %v", err)
	}

	only("dev_a", "dev_b")
	if _, err = r.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "接着做", ClientMsgID: "w3"}); err != nil {
		t.Errorf("refused where it may be done: %v", err)
	}
	r.opt.SelfDeviceID = func() string { return "" }
	r.m.Close()
	r.m = r.newManager(t)
	_, err = r.createAs(Creator{}, protocol.CreateTaskRequest{})
	refused(t, "create without knowing which device this is", err, "还没有登录")
}

func TestWorkPassesNoOtherDevice(t *testing.T) {
	r, _, only := withinRig(t)
	ctx := context.Background()
	via, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	only("dev_a")
	_, err = r.createAs(Creator{}, protocol.CreateTaskRequest{AgentDeviceID: "dev_b"})
	refused(t, "an agent elsewhere", err, "不能用 那台 上的 Agent")
	_, err = r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via", Model: "m"})
	refused(t, "a provider by another device", err, "要经 那台 转发")
	refused(t, "a request of a running task", r.m.MayRelay(via.ID, "dev_b"), "要经 那台 转发")
	if len(r.agentDevices) != 0 {
		t.Errorf("reached %v", r.agentDevices)
	}
	direct, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_direct", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.m.SetProvider(ctx, direct.ID, "p_via", "m")
	refused(t, "switching to it", err, "要经 那台 转发")
	only("dev_a", "dev_b")
	if err := r.m.MayRelay(via.ID, "dev_b"); err != nil {
		t.Errorf("refused where it may go: %v", err)
	}
}

func repoWith(t *testing.T, dir, remote string) {
	t.Helper()
	for _, a := range [][]string{{"init", "-q", dir}, {"-C", dir, "remote", "add", "origin", remote}} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
}

func TestProjectsGoByTheirRepositories(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	base := filepath.Dir(b.workdir)
	add := func(name string) string {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := b.wd.Add(dir); err != nil {
			t.Fatal(err)
		}
		p, _ := b.wd.ProjectFor(dir)
		return p.Path
	}
	lib, group, plain := add("lib"), add("group"), add("plain")
	repoWith(t, lib, "git@code.example.com:team/lib.git")
	repoWith(t, filepath.Join(group, "a"), "https://github.com/me/a")
	repoWith(t, filepath.Join(group, "b"), "https://code.example.com/team/b.git")
	for id, ch := range map[string]protocol.CategoryChange{
		"work": {Repos: &[]string{"code.example.com/team"}, Devices: &[]string{"dev_x"}}, "personal": {Repos: &[]string{"github.com/me"}},
	} {
		if _, err := b.m.UpdateCategory(ctx, id, ch); err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]string{lib: "work", group: "work", plain: "", b.app: "work", b.blog: "personal"} {
		if got := b.m.categoryOfProject(p); got != want {
			t.Errorf("%s is %q, want %q", filepath.Base(p), got, want)
		}
	}
	c := b.m.Categories()[0]
	slices.Sort(c.Matched)
	if !slices.Equal(c.Projects, []string{b.app}) || !slices.Equal(c.Matched, []string{group, lib}) {
		t.Errorf("work has %v and %v", c.Projects, c.Matched)
	}
	// What the user said counts for more.
	if _, err := b.m.UpdateCategory(ctx, "personal", protocol.CategoryChange{Projects: &[]string{b.blog, lib}}); err != nil {
		t.Fatal(err)
	}
	if got := b.m.categoryOfProject(lib); got != "personal" {
		t.Errorf("lib is %q", got)
	}
}

func TestMemoriesStayWithTheirDevices(t *testing.T) {
	b := newBossed(t)
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Repos: &[]string{"code.example.com"}, Devices: &[]string{"dev_a"}}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		scope, device string
		want          bool
	}{
		{memory.RepoScope("code.example.com/team/lib", ""), "dev_b", false}, {memory.RepoScope("code.example.com/team/lib", "sub"), "dev_a", true},
		{memory.RepoScope("github.com/me/x", ""), "dev_b", true}, {memory.UserScope, "dev_b", true},
		{memory.CategoryScope("work"), "dev_b", false}, {memory.CategoryScope("work"), "dev_a", true}, {memory.CategoryScope("personal"), "dev_b", true},
	} {
		if got := b.m.MayRemember(x.scope, x.device); got != x.want {
			t.Errorf("%s on %s: %v", x.scope, x.device, got)
		}
	}
}

func TestExtensionsOfOneCategory(t *testing.T) {
	b := newBossed(t)
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Extensions: &[]string{"mcp:docs", "skill:release"}, Devices: &[]string{"dev_a"}}); err != nil {
		t.Fatal(err)
	}
	loads := func(place string) string {
		x := &agent.Extensions{Skills: []agent.SkillDir{{Name: "release"}, {Name: "docs"}}, MCP: map[string]json.RawMessage{"docs": nil, "maps": nil}}
		b.m.only(&task{kin: kin{owner: true, place: place}}, x)
		var out []string
		for _, s := range x.Skills {
			out = append(out, "skill:"+s.Name)
		}
		for n := range x.MCP {
			out = append(out, "mcp:"+n)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	if got := loads(b.app); got != "mcp:docs mcp:maps skill:docs skill:release" {
		t.Errorf("work loads %s", got)
	}
	if got := loads(b.blog); got != "mcp:maps skill:docs" {
		t.Errorf("personal loads %s", got)
	}
	refused(t, "copying", b.m.MayCopy(protocol.ExtensionMCP, "docs", "dev_b"), "只给「小北」用")
	if err := b.m.MayCopy(protocol.ExtensionMCP, "docs", "dev_a"); err != nil {
		t.Error(err)
	}
	if err := b.m.MayCopy(protocol.ExtensionSkill, "docs", "dev_b"); err != nil {
		t.Error(err)
	}
}

func TestTasksLoadNothingOfOtherCategories(t *testing.T) {
	r, cats, _ := withinRig(t)
	r.opt.Extensions = &fakeExtensions{skill: skillDir(t)}
	r.m.Close()
	r.m = r.newManager(t)
	loaded := func(owner string) int {
		t.Helper()
		if _, err := cats.Update("work", protocol.CategoryChange{Extensions: &[]string{}}); err != nil {
			t.Fatal(err)
		}
		if _, err := cats.Update("personal", protocol.CategoryChange{Extensions: &[]string{}}); err != nil {
			t.Fatal(err)
		}
		if _, err := cats.Update(owner, protocol.CategoryChange{Extensions: &[]string{"skill:feishu"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.createAs(Creator{}, protocol.CreateTaskRequest{}); err != nil {
			t.Fatal(err)
		}
		specs := r.local.specs()
		return len(specs[len(specs)-1].Extensions.Skills)
	}
	if n := loaded("work"); n != 1 {
		t.Errorf("a task of work got %d of its skills", n)
	}
	if n := loaded("personal"); n != 0 {
		t.Errorf("a task of work got %d of personal's", n)
	}
}
