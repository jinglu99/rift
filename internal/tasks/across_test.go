package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/memory"
	"rift/internal/protocol"
)

// project makes one on a device, in the repository at remote if any, and gives it to the boss of category if any.
func (l *lan) project(n, name, remote, category string) string {
	l.t.Helper()
	b := l.devs[n]
	dir := filepath.Join(filepath.Dir(b.app), name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		l.t.Fatal(err)
	}
	if remote != "" {
		repoWith(l.t, dir, remote)
	}
	if _, err := b.wd.Add(dir); err != nil {
		l.t.Fatal(err)
	}
	p, _ := b.wd.ProjectFor(dir)
	if category != "" {
		c, _ := b.cats.Get(category)
		if _, err := b.m.UpdateCategory(context.Background(), category, protocol.CategoryChange{Projects: ptr(append(slices.Clone(c.Projects), p.Path))}); err != nil {
			l.t.Fatal(err)
		}
	}
	return p.Path
}

// guide is what the agent of a conversation with a boss would be told if it began now.
func (l *lan) guide(n, id string) string {
	l.t.Helper()
	m := l.devs[n].m
	x, err := m.lock(id)
	if err != nil {
		l.t.Fatal(err)
	}
	defer x.mu.Unlock()
	return m.guide(x)
}

// lineOf is the line of text that begins with what, and how many do.
func lineOf(text, what string) (line string, n int) {
	for l := range strings.Lines(text) {
		if strings.HasPrefix(strings.TrimSpace(l), what) {
			line, n = strings.TrimSpace(l), n+1
		}
	}
	return line, n
}

const junctionRepo = "https://code.example.com/team/junction.git"

func TestABossKnowsTheProjectsOfAllDevices(t *testing.T) {
	l := one(t, "desk", "box", "rack")
	junction := l.project("box", "junction", junctionRepo, "work")
	loose := l.project("box", "loose", "", "")
	l.project("box", "diary", "", "personal")
	boss := l.devs["desk"].boss.ID
	chat, err := l.devs["desk"].m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	l.devs["desk"].m.Seen(context.Background())
	for _, id := range []string{boss, chat.ID} {
		eventuallyTrue(t, "it knows of junction on box", func() bool {
			line, n := lineOf(l.guide("desk", id), "- junction")
			return n == 1 && strings.Contains(line, "「box」") && strings.Contains(line, junction)
		})
		eventuallyTrue(t, "it knows that app is on all three", func() bool {
			line, n := lineOf(l.guide("desk", id), "- app")
			return n == 1 && strings.Contains(line, "这台设备") && strings.Contains(line, "「box」") && strings.Contains(line, "「rack」")
		})
		text := l.guide("desk", id)
		if _, free, ok := strings.Cut(text, "## 没有总管的项目"); !ok || !strings.Contains(free, "loose") || !strings.Contains(free, "「box」") || !strings.Contains(free, loose) {
			t.Errorf("a project of box without a boss is not among those: %q", free)
		}
		for _, no := range []string{"diary", "blog"} {
			if strings.Contains(text, no) {
				t.Errorf("it is told of %s, which is another boss's", no)
			}
		}
	}
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubWays})
	if line, n := lineOf(out, "- junction"); err != nil || n != 1 || !strings.Contains(line, "「box」") {
		t.Errorf("read from its ways: %q %v", out, err)
	}
}

// A device that is off is told of as it last was: its version, projects and tools, when that was heard, and nothing of what
// is another boss's. That holds after a restart as well.
func TestADeviceThatIsOffIsToldOfAsItWas(t *testing.T) {
	l := one(t, "desk", "box")
	ctx := context.Background()
	d := l.devs["desk"]
	l.has("box", docs, protocol.DeviceTool{Kind: protocol.ToolSkill, Name: "diary-docs", ID: "x_2"}, protocol.DeviceTool{Kind: protocol.ToolSystem, Name: "linux", Note: "amd64"})
	l.restart("desk")
	l.project("box", "junction", junctionRepo, "work")
	l.project("box", "loose", "", "")
	l.project("box", "diary", "", "personal")
	if _, err := d.m.UpdateCategory(ctx, "personal", protocol.CategoryChange{Extensions: &[]string{"skill:diary-docs"}}); err != nil {
		t.Fatal(err)
	}
	devices := func(query string) string {
		t.Helper()
		out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubDevices, Query: query})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const heading = "# 「box」上次的情况"
	d.m.surveyProjects()
	if out := devices(""); strings.Contains(out, heading) {
		t.Errorf("it is there to say so itself: %s", out)
	}
	at := time.Now().Format("2006-01-02")
	l.set(l.off, "box", true)
	for range 2 {
		_, was, ok := strings.Cut(devices(""), heading)
		if !ok {
			t.Fatal("nothing is said of box as it was")
		}
		mentions(t, was, at, "可能不是最新", "Rift 0.1.9", "linux/amd64", "junction", "没有总管的项目：loose", "system:linux", "MCP 1 个")
		if strings.Contains(was, "diary") {
			t.Errorf("what is another boss's is told: %s", was)
		}
		if _, found, _ := strings.Cut(devices("docs"), heading); !strings.Contains(found, "mcp:docs") || strings.Contains(found, "diary") {
			t.Errorf("looked for docs: %s", found)
		}
		l.restart("desk")
	}
	// It does not count as being able to do anything now.
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: needsDocs}); err == nil {
		t.Errorf("work went to it: %s", out)
	}
	// What the boss may no longer use is not told of either.
	l.limit("d_desk")
	if out := devices(""); strings.Contains(out, heading) || strings.Contains(out, "junction") {
		t.Errorf("a device it may not use: %s", out)
	}
}

func TestADeviceThatIsOffIsNotSaidToHaveNothing(t *testing.T) {
	l := one(t, "desk", "box")
	boss := l.devs["desk"].boss.ID
	l.project("box", "junction", junctionRepo, "work")
	l.set(l.off, "box", true)
	ask := protocol.AgentHubRequest{Action: protocol.HubList, Project: "junction"}
	if text := l.guide("desk", boss); !strings.Contains(text, "「box」离线") {
		t.Error("it is not told that box cannot be seen")
	}
	out, err := l.boss("desk", ask)
	if err != nil || !strings.Contains(out, "「box」离线") || strings.Contains(out, "请用户说明哪些项目归你管") {
		t.Errorf("asked for its tasks: %q %v", out, err)
	}

	l.set(l.off, "box", false)
	l.devs["desk"].m.Seen(context.Background())
	eventuallyTrue(t, "it knows of junction", func() bool { _, n := lineOf(l.guide("desk", boss), "- junction"); return n == 1 })
	l.set(l.off, "box", true)
	if line, _ := lineOf(l.guide("desk", boss), "- junction"); !strings.Contains(line, "离线") {
		t.Errorf("not said to be what was known last: %q", line)
	}
	if out, err = l.boss("desk", ask); err != nil || !strings.Contains(out, "归你管，在「box」（离线") {
		t.Errorf("asked for its tasks: %q %v", out, err)
	}
	if out, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubDevices}); err != nil || !strings.Contains(out, "junction") {
		t.Errorf("the devices: %q %v", out, err)
	}
	// It is still known after riftd was started anew.
	l.restart("desk")
	if line, _ := lineOf(l.guide("desk", boss), "- junction"); !strings.Contains(line, "离线") {
		t.Errorf("forgotten: %q", line)
	}
}

func TestAProjectAddedMeanwhileReachesTheBoss(t *testing.T) {
	l := one(t, "desk", "box")
	l.restart("desk")
	d := l.devs["desk"]
	say := func(text string) any {
		t.Helper()
		d.send(t, d.boss.ID, text)
		d.wait(t, d.boss.ID, protocol.TaskIdle)
		var sess any
		d.lockBoss(t, func(x *task) { sess = x.sess })
		return sess
	}
	d.m.Seen(context.Background())
	eventuallyTrue(t, "it knows of box", func() bool { return strings.Contains(l.guide("desk", d.boss.ID), "「box」（") })
	before := say("你好")
	l.set(l.off, "box", true)
	if say("还在吗") != before {
		t.Error("a device that went off had it start anew")
	}
	l.set(l.off, "box", false)

	l.project("box", "junction", junctionRepo, "work")
	// In the middle of a turn its tools tell it at once.
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubWays}); err != nil || !strings.Contains(out, "junction") {
		t.Errorf("its ways: %q %v", out, err)
	}
	after := say("[[recall]]")
	if after == before {
		t.Error("the agent goes on with the old list")
	}
	if last := lastAnswer(d.events(t, d.boss.ID)); !strings.Contains(last, "还在吗") {
		t.Errorf("it forgot the conversation: %q", last)
	}
	if say("接着说") != after {
		t.Error("it started anew for nothing")
	}
	// So does one here, and one that goes to another boss.
	l.project("desk", "notes", "", "work")
	if after = say("好"); !strings.Contains(l.guide("desk", d.boss.ID), "- notes") {
		t.Error("not told of notes")
	}
	if _, err := d.m.UpdateCategory(context.Background(), "personal", protocol.CategoryChange{Projects: &[]string{d.blog, d.app}}); err != nil {
		t.Fatal(err)
	}
	if say("好的") == after {
		t.Error("it still thinks that app is its own")
	}
}

// What changes while the boss is at something waits until it is done: nothing it says and nothing said to it is lost. A
// device that comes and goes changes nothing.
func TestNewsOfProjectsDoesNotDisturbTheBoss(t *testing.T) {
	l := one(t, "desk", "box")
	l.restart("desk")
	d := l.devs["desk"]
	ctx := context.Background()
	d.m.surveyProjects()
	sess := func() (s any) {
		t.Helper()
		d.lockBoss(t, func(x *task) { s = x.sess })
		return s
	}
	turns := func() int { return len(find(d.events(t, d.boss.ID), protocol.EventTurnDone)) }
	say := func(text string) {
		t.Helper()
		n := turns()
		d.send(t, d.boss.ID, text)
		eventuallyTrue(t, "it answers "+text, func() bool { return turns() == n+1 })
		d.wait(t, d.boss.ID, protocol.TaskIdle)
	}
	say("先认识一下")
	before := sess()
	for range 5 {
		l.set(l.off, "box", true)
		d.m.surveyProjects()
		say("在吗")
		l.set(l.off, "box", false)
		d.m.askProjects(ctx, "work", 0)
		say("好")
	}
	if sess() != before {
		t.Fatal("a device that comes and goes had it begin anew")
	}

	n := turns()
	d.send(t, d.boss.ID, "[[slow 1500]]")
	d.wait(t, d.boss.ID, protocol.TaskRunning)
	l.project("box", "junction", junctionRepo, "work")
	d.m.askProjects(ctx, "work", 0)
	if r, err := d.m.Send(ctx, d.boss.ID, protocol.SendMessageRequest{Text: "排着的这句", ClientMsgID: "queued", Mode: protocol.SendQueue}); err != nil || r.Queued == nil {
		t.Fatalf("it does not wait its turn: %+v %v", r, err)
	}
	if sess() != before || turns() != n {
		t.Error("it was disturbed in the middle of a turn")
	}
	eventuallyTrue(t, "it is done with both", func() bool { return turns() == n+2 })
	d.wait(t, d.boss.ID, protocol.TaskIdle)
	after := sess()
	if after == before || !strings.Contains(l.guide("desk", d.boss.ID), "- junction") {
		t.Error("what waited did not go to one that knows of junction")
	}
	for _, ev := range d.events(t, d.boss.ID) {
		if ev.Type == protocol.EventError || ev.Type == protocol.EventStatus && (ev.Status == protocol.TaskInterrupted || ev.Status == protocol.TaskError) {
			t.Errorf("it was cut off: %+v", ev)
		}
	}
	say("[[history]]")
	if last := lastAnswer(d.events(t, d.boss.ID)); !strings.Contains(last, "先认识一下") || !strings.Contains(last, "排着的这句") {
		t.Errorf("it forgot what was said: %q", last)
	}
	if sess() != after {
		t.Error("it began anew more than once")
	}
}

func TestAProjectOnlyElsewhereIsFoundByItsName(t *testing.T) {
	l := one(t, "desk", "box", "rack")
	l.restart("desk")
	dir := l.project("box", "junction", junctionRepo, "work")
	other := l.project("rack", "junction-two", junctionRepo, "work")
	l.devs["desk"].m.Seen(context.Background())
	eventuallyTrue(t, "both are one project", func() bool {
		line, n := lineOf(l.guide("desk", l.devs["desk"].boss.ID), "- junction")
		return n == 1 && strings.Contains(line, dir) && strings.Contains(line, other)
	})
	for on, dir := range map[string]string{"box": dir, "rack": other} {
		if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "看一遍 " + on, Title: "看一遍 " + on, Project: "junction", Device: on}); err != nil {
			t.Fatalf("on %s: %q %v", on, out, err)
		}
		if got := l.children(on, "desk"); len(got) != 1 || got[0].Workdir != dir {
			t.Errorf("on %s: %+v", on, got)
		}
	}
	for _, a := range []protocol.HubAction{protocol.HubList, protocol.HubTodos} {
		out, err := l.boss("desk", protocol.AgentHubRequest{Action: a, Project: "junction"})
		if err != nil || !strings.Contains(out, "看一遍 box") || !strings.Contains(out, "看一遍 rack") {
			t.Errorf("%s: %q %v", a, out, err)
		}
	}
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "看一遍", Project: "junction"}); err != nil {
		t.Errorf("without a device: %v", err)
	}
}

func TestWhatIsElsewhereIsSaidToBe(t *testing.T) {
	l := one(t, "desk", "box")
	dir := l.project("box", "junction", junctionRepo, "work")
	l.project("box", "loose", "", "")
	d := l.devs["desk"]
	d.m.Seen(context.Background())
	eventuallyTrue(t, "it knows of junction", func() bool { return strings.Contains(l.guide("desk", d.boss.ID), dir) })
	d.lockBoss(t, func(x *task) {
		if _, why := d.m.decideBoss(x, "Read", map[string]any{"file_path": filepath.Join(dir, "a.md")}); strings.Contains(why, "不归你管") || !strings.Contains(why, "「box」") {
			t.Errorf("a file on box: %q", why)
		}
	})
	// It can be put down here all the same (decision 0280), unless no boss looks after it.
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("换个首页"), Project: ptr("junction")}})
	if err != nil || !strings.Contains(out, "在「box」上") {
		t.Errorf("a thing for the board: %q %v", out, err)
	}
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("理一理"), Project: ptr("loose")}})
	refused(t, "one without a boss", err, "还没有总管")
	d.lockBoss(t, func(x *task) {
		d.m.approveHub(x, "mcp__rift__change_my_ways", map[string]any{"add_project": "junction"})
	})
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &protocol.WaysChange{AddProject: "junction"}})
	refused(t, "taking on what it has", err, "归你管，在「box」上")
}

// A device with an older Rift is not asked, and what it says of having no such project is not passed on as if it went
// for all of them.
func TestAnOlderDeviceIsSaidNotToBeSeen(t *testing.T) {
	l := one(t, "desk", "box")
	l.project("box", "junction", junctionRepo, "work")
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	d := l.devs["desk"]
	l.calls = nil
	d.m.surveyProjects()
	if len(l.calls) != 0 {
		t.Errorf("asked: %v", l.calls)
	}
	if text := l.guide("desk", d.boss.ID); !strings.Contains(text, "「box」上的 Rift 是旧版") || strings.Contains(text, "junction") {
		t.Error("it is not told that box cannot be seen")
	}
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubDevices}); err != nil || !strings.Contains(out, "junction") {
		t.Errorf("the devices: %q %v", out, err)
	}
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubList, Project: "nowhere"})
	if err != nil || strings.Contains(out, "请用户说明哪些项目归你管") || !strings.Contains(out, noProject) {
		t.Errorf("a project that is nowhere: %q %v", out, err)
	}
	// Work goes there by the name all the same.
	if out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "看一遍", Project: "junction"}); err != nil || !strings.Contains(out, "在「box」上") {
		t.Errorf("%q %v", out, err)
	}
	l.set(l.hub, "box", false)
	if text := l.guide("desk", d.boss.ID); !strings.Contains(text, "看不到那里的项目") {
		t.Error("one from before devices worked together")
	}
}

func TestOnlyWhatABossMayKnowIsTold(t *testing.T) {
	l := one(t, "desk", "box")
	ctx := context.Background()
	box, d := l.devs["box"], l.devs["desk"]
	l.project("box", "junction", junctionRepo, "work")
	l.project("box", "diary", "", "personal")
	joint := l.project("box", "joint", "", "personal")
	set := func(b *bossed, id string, ch protocol.CategoryChange) {
		t.Helper()
		if _, err := b.m.UpdateCategory(ctx, id, ch); err != nil {
			t.Fatal(err)
		}
	}
	set(box, "work", protocol.CategoryChange{Also: &[]string{joint}})
	ask := protocol.HubCall{Projects: true, Caller: protocol.HubCaller{TaskID: "t_1", Role: protocol.RoleBoss, CategoryID: "work", Mode: protocol.PermissionAsk}}
	names := func() (out []string) {
		t.Helper()
		ans, err := box.m.HubCall(ctx, "d_desk", ask)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ans.Projects {
			out = append(out, p.Name+" "+string(p.Hold))
		}
		slices.Sort(out)
		return slices.DeleteFunc(out, func(s string) bool { return strings.HasSuffix(s, " none") })
	}
	if got := names(); !slices.Equal(got, []string{"app main", "joint also", "junction main"}) {
		t.Errorf("told %v", got)
	}
	d.m.surveyProjects()
	if line, _ := lineOf(l.guide("desk", d.boss.ID), "- joint"); !strings.Contains(line, "主要归别的总管，你一起负责") {
		t.Errorf("not said to be another's as well: %q", line)
	}
	// Its first boss may now use fewer devices than this one.
	set(box, "personal", protocol.CategoryChange{Devices: &[]string{"d_box"}})
	if got := names(); !slices.Equal(got, []string{"app main", "junction main"}) {
		t.Errorf("told %v of what the boss may not get to", got)
	}
	plain := ask
	plain.Caller.Role = ""
	_, err := box.m.HubCall(ctx, "d_desk", plain)
	refused(t, "a task that is no boss", err, "只有总管")

	l.limit("d_desk", "d_box")
	_, err = box.m.HubCall(ctx, "d_rack", ask)
	refused(t, "a device that may not do its work", err, "不能接触")
	// The one its boss lives on cannot be taken out here, but box may hear of such a rule from another device.
	said := l.said("box")
	i := slices.IndexFunc(said.Rules, func(r protocol.CategoryRule) bool { return r.ID == "work" })
	said.Rules[i].N, said.Rules[i].Devices = said.Rules[i].N+1, []string{"d_box"}
	if _, err := box.cats.Merge(said); err != nil {
		t.Fatal(err)
	}
	_, err = box.m.HubCall(ctx, "d_desk", ask)
	refused(t, "the device the boss lives on once it may not", err, "不能接触")
	l.limit("d_desk")
	_, err = box.m.HubCall(ctx, "d_desk", ask)
	refused(t, "on a device that may not", err, "只能在")
	l.calls = nil
	d.m.surveyProjects()
	if text := l.guide("desk", d.boss.ID); len(l.calls) != 0 || strings.Contains(text, "junction") || !strings.Contains(text, "「box」不能做「小北」的事") {
		t.Errorf("what was known before the limit is still shown, or asked for: %v", l.calls)
	}
}

// Another device that has not heard yet whose repository it is does not decide that here.
func TestTheRulesHereHoldForWhatOthersSay(t *testing.T) {
	l := one(t, "desk", "box")
	ctx := context.Background()
	d := l.devs["desk"]
	l.project("box", "junction", junctionRepo, "")
	l.project("box", "secret", "https://code.example.com/team/secret.git", "")
	repos := func(n, id string, r ...string) {
		t.Helper()
		if _, err := l.devs[n].m.UpdateCategory(ctx, id, protocol.CategoryChange{Repos: &r}); err != nil {
			t.Fatal(err)
		}
	}
	repos("box", "work", "code.example.com/team/junction")
	d.m.askProjects(ctx, "work", 0)
	if text := l.guide("desk", d.boss.ID); strings.Contains(text, "junction") || !strings.Contains(text, "- secret") {
		t.Error("the address is nobody's here yet")
	}
	repos("desk", "work", "code.example.com/team/junction")
	repos("desk", "personal", "code.example.com/team/secret")
	if text := l.guide("desk", d.boss.ID); !strings.Contains(text, "- junction") || strings.Contains(text, "secret") {
		t.Error("the rules here do not hold")
	}
}

func TestABossRemembersForProjectsElsewhere(t *testing.T) {
	l := one(t, "desk", "box", "rack")
	d := l.devs["desk"]
	st, err := memory.Open(context.Background(), filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	d.opt.Memory = &memory.Service{Store: st, Home: d.opt.DataDir, Self: func() string { return "d_desk" }, Known: func() (map[string]string, error) { return nil, nil }}
	l.restart("desk")
	l.project("box", "junction", junctionRepo, "work")
	save := protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: protocol.MemoryScopeProject, Project: "junction", Title: "发布前先看日志", Summary: "发布前先看日志", Body: "用户要求发布前先看日志"}
	if _, err := d.mem(d.boss.ID, save); err == nil {
		t.Fatal("remembered for a project it knows nothing of")
	}
	d.m.surveyProjects()
	if _, err := d.mem(d.boss.ID, save); err != nil {
		t.Fatal(err)
	}
	scope := memory.RepoScope("code.example.com/team/junction", "")
	if v, err := d.opt.Memory.Scope(context.Background(), scope); err != nil || v.Count != 1 {
		t.Errorf("not in the scope box goes by: %+v %v", v, err)
	}
	// box gives the boss what is another's here: its memories are not for this one.
	l.project("desk", "secret", "https://code.example.com/team/secret.git", "personal")
	l.project("box", "secret", "https://code.example.com/team/secret.git", "work")
	d.m.askProjects(context.Background(), "work", 0)
	save.Project = "secret"
	if _, err := d.mem(d.boss.ID, save); err == nil {
		t.Error("it gets at the memories of another boss's project")
	}
	if !mayHave(d.m, scope, "d_rack") {
		t.Error("kept from a device that may have it")
	}
	l.limit("d_desk", "d_box")
	if mayHave(d.m, scope, "d_rack") || !mayHave(d.m, scope, "d_box") {
		t.Error("it does not keep to the devices of the boss")
	}
}

func TestSameProjects(t *testing.T) {
	at := func(device, name, repo string, g protocol.ProjectGroup) spot {
		return spot{device: device, BossProject: protocol.BossProject{Path: "/" + name, Name: name, Repo: repo, Group: g}}
	}
	with := func(device, name string) protocol.ProjectGroup {
		return protocol.ProjectGroup{Mode: protocol.GroupWith, DeviceID: device, Path: "/" + name}
	}
	auto, alone := protocol.ProjectGroup{Mode: protocol.GroupAuto}, protocol.ProjectGroup{Mode: protocol.GroupAlone}
	for name, x := range map[string]struct {
		list []spot
		// want has the same letter for what is the same project.
		want string
	}{
		"one repository":               {[]spot{at("a", "app", "h/app", auto), at("b", "clone", "h/app", auto)}, "aa"},
		"one name, two repositories":   {[]spot{at("a", "app", "h/app", auto), at("b", "app", "h/other", auto)}, "ab"},
		"a name without a repository":  {[]spot{at("a", "app", "h/app", auto), at("b", "App", "", auto)}, "aa"},
		"a name two repositories have": {[]spot{at("a", "app", "h/app", auto), at("b", "app", "h/other", auto), at("c", "app", "", auto)}, "abc"},
		"kept alone":                   {[]spot{at("a", "app", "h/app", auto), at("b", "app", "h/app", alone)}, "ab"},
		"put with another":             {[]spot{at("a", "app", "h/app", auto), at("b", "x", "h/x", with("a", "app")), at("c", "y", "", with("b", "x"))}, "aaa"},
		"put with one that is gone":    {[]spot{at("a", "app", "h/app", auto), at("b", "app", "h/app", with("z", "app"))}, "aa"},
		"in a circle":                  {[]spot{at("a", "x", "h/x", with("b", "y")), at("b", "y", "h/y", with("a", "x")), at("c", "z", "h/y", auto)}, "aab"},
	} {
		keys, got := sameProjects(x.list), ""
		for _, k := range keys {
			got += string(rune('a' + slices.Index(firsts(keys), k)))
		}
		if got != x.want {
			t.Errorf("%s: %s, want %s: %q", name, got, x.want, keys)
		}
	}
}

// firsts are the different ones of list, in their order.
func firsts(list []string) (out []string) {
	for _, s := range list {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
