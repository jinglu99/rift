package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	if out, err = l.boss("desk", ask); err != nil || !strings.Contains(out, "归你管，在「box」上") {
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

func TestAProjectOnlyElsewhereIsFoundByItsName(t *testing.T) {
	l := one(t, "desk", "box", "rack")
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
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("换个首页"), Project: ptr("junction")}})
	refused(t, "a thing for the board", err, "归你管，在「box」上")
	for name, want := range map[string]string{"loose": "在「box」上", "junction": "归你管，在「box」上"} {
		d.lockBoss(t, func(x *task) { d.m.approveHub(x, "mcp__rift__change_my_ways", map[string]any{"add_project": name}) })
		_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &protocol.WaysChange{AddProject: name}})
		refused(t, "taking on "+name, err, want)
	}
}
