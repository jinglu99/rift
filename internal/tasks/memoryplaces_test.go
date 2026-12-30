package tasks

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/memory"
	"rift/internal/protocol"
)

// mayHave is whether a device may have the memories of a scope, by what this one knows.
func mayHave(m *Manager, scope, device string) bool {
	st := m.MemoryStand(scope)
	return st.Sure && (!st.Limit.Limited || slices.Contains(st.Limit.Devices, device))
}

const junctionScope = "repo:code.example.com/team/junction#"

func TestABossNotHeardOf(t *testing.T) {
	l := newLan(t, "desk", "box")
	at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
	l.follow()
	c, err := l.devs["desk"].m.MakeCategory(protocol.CategoryChange{Ways: &protocol.WaysChange{Name: ptr("小西")}, Projects: &[]string{at["desk"]}})
	if err != nil {
		t.Fatal(err)
	}
	l.put("desk", c.ID, func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk"} })
	// box hears whose the project is before it hears of the boss.
	(marksWire{l, "desk"}).syncer().Sync(context.Background())
	box := l.devs["box"].m
	box.FollowProjects()
	for _, scope := range []string{junctionScope, memory.CategoryScope(c.ID)} {
		if mayHave(box, scope, "d_rack") || mayHave(box, scope, "d_desk") {
			t.Errorf("%s may be anywhere before box knows the boss", scope)
		}
	}
	l.follow()
	for _, scope := range []string{junctionScope, memory.CategoryScope(c.ID)} {
		if mayHave(box, scope, "d_rack") || !mayHave(box, scope, "d_desk") {
			t.Errorf("%s does not go by the boss", scope)
		}
	}
}

func TestSeveralBossesInOneRepository(t *testing.T) {
	const mono = "https://code.example.com/team/mono.git"
	l := newLan(t, "desk", "box")
	dirs := map[string]string{}
	for _, name := range []string{"app", "zoo"} {
		dirs[name] = l.project("desk", "mono-"+name, mono, "")
	}
	l.put("desk", "work", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk", "d_box"} })
	l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk", "d_rack"} })
	scope := memory.RepoScope("code.example.com/team/mono", "")
	// Whichever of the two is first in the list, only what both allow is allowed.
	for _, first := range []string{"app", "zoo"} {
		for _, x := range [][2]string{{"work", "personal"}, {"personal", "work"}} {
			for _, b := range []string{"work", "personal"} {
				l.put("desk", b, func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Projects = &[]string{} })
			}
			second := "app"
			if first == "app" {
				second = "zoo"
			}
			cats := l.devs["desk"].cats
			if err := cats.Place(dirs[first], x[0], nil); err != nil {
				t.Fatal(err)
			}
			if err := cats.Place(dirs[second], x[1], nil); err != nil {
				t.Fatal(err)
			}
			for d, want := range map[string]bool{"d_desk": true, "d_box": false, "d_rack": false} {
				if got := mayHave(l.devs["desk"].m, scope, d); got != want {
					t.Errorf("%s with %s, %s with %s: %s %v", first, x[0], second, x[1], d, got)
				}
			}
		}
	}
}

func TestHavingAProject(t *testing.T) {
	l := newLan(t, "desk", "box")
	path := l.project("desk", "my-copy", junctionRepo, "")
	plain := l.project("desk", "plain", "", "")
	desk := l.devs["desk"].m
	if !desk.MemoryStand(junctionScope).Has || l.devs["box"].m.MemoryStand(junctionScope).Has || desk.MemoryStand(junctionScope+"sub").Has {
		t.Error("whether a device has a project does not go by its repository and folder")
	}
	if here := desk.MemoriesHere(); !slices.Contains(here, junctionScope) || slices.ContainsFunc(here, func(s string) bool { return strings.Contains(s, filepath.Base(plain)) }) {
		t.Errorf("here are %v", here)
	}
	if _, err := desk.RemoveProject(path); err != nil {
		t.Fatal(err)
	}
	if desk.MemoryStand(junctionScope).Has {
		t.Error("still here once taken off the list")
	}
}

// lookRig is a boss on desk whose project junction is on box only, with something remembered there and something of
// another boss.
func lookRig(t *testing.T) (*lan, func(action protocol.MemoryAction, arg string) (string, error)) {
	t.Helper()
	l := one(t, "desk", "box", "rack")
	for n, b := range l.devs {
		st, err := memory.Open(context.Background(), filepath.Join(t.TempDir(), "memory.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		b.opt.Memory = &memory.Service{Store: st, Home: b.opt.DataDir, Self: func() string { return "d_" + n }, Known: func() (map[string]string, error) { return nil, nil }}
		b.opt.Memory.(*memory.Service).Begin(context.Background())
		l.restart(n)
	}
	l.project("box", "junction", junctionRepo, "work")
	l.project("box", "secret", "https://code.example.com/team/secret.git", "personal")
	note := func(scope, title string) {
		if _, err := l.devs["box"].opt.Memory.(*memory.Service).Save(context.Background(), protocol.SaveMemoryRequest{Scope: scope, Title: title, Summary: "一句话", Body: "正文-" + title}); err != nil {
			t.Fatal(err)
		}
	}
	note(junctionScope, "发布前先看日志")
	note("repo:code.example.com/team/secret#", "别的总管的事")
	note(memory.UserScope, "用户的偏好")
	d := l.devs["desk"]
	d.m.surveyProjects()
	return l, func(action protocol.MemoryAction, arg string) (string, error) {
		req := protocol.AgentMemoryRequest{Action: action}
		if action == protocol.MemoryRead {
			req.ID = arg
		} else {
			req.Query = arg
		}
		return d.mem(d.boss.ID, req)
	}
}

func idIn(t *testing.T, text, title string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, title) {
			return line[strings.Index(line, "[")+1 : strings.Index(line, "]")]
		}
	}
	t.Fatalf("no %s in %s", title, text)
	return ""
}

func TestABossLooksIntoProjectsElsewhere(t *testing.T) {
	l, look := lookRig(t)
	text, err := look(protocol.MemorySearch, "")
	if err != nil || !strings.Contains(text, "发布前先看日志") || !strings.Contains(text, "junction") {
		t.Fatalf("%v: %s", err, text)
	}
	for _, not := range []string{"secret", "别的总管的事", "用户的偏好", "正文-"} {
		if strings.Contains(text, not) {
			t.Errorf("it hears of %s: %s", not, text)
		}
	}
	id := idIn(t, text, "发布前先看日志")
	if text, err = look(protocol.MemoryRead, id); err != nil || !strings.Contains(text, "正文-发布前先看日志") {
		t.Errorf("%v: %s", err, text)
	}
	// Nothing of it stays.
	desk := l.devs["desk"].opt.Memory.(*memory.Service)
	if v, _ := desk.Scope(context.Background(), junctionScope); v.Count != 0 {
		t.Errorf("%d of them are here now", v.Count)
	}
	// What the boss notes itself is found with the rest, once.
	d := l.devs["desk"]
	if _, err := d.mem(d.boss.ID, protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: protocol.MemoryScopeProject, Project: "junction", Title: "日志在哪看", Summary: "x", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if text, _ = look(protocol.MemorySearch, "日志"); strings.Count(text, "日志在哪看") != 1 || !strings.Contains(text, "发布前先看日志") {
		t.Errorf("%s", text)
	}
	// Those of another boss cannot be told from those that do not exist.
	theirs, _ := l.devs["box"].opt.Memory.(*memory.Service).List(context.Background(), "repo:code.example.com/team/secret#", false)
	_, err1 := look(protocol.MemoryRead, theirs[0].ID)
	_, err2 := look(protocol.MemoryRead, "m_000000000000000000")
	if err1 == nil || err2 == nil || err1.Error() != err2.Error() {
		t.Errorf("%v and %v", err1, err2)
	}
}

func TestWhatABossCannotLookIntoIsSaid(t *testing.T) {
	for name, x := range map[string]struct {
		change func(*lan)
		says   string
	}{
		"off":        {func(l *lan) { l.set(l.off, "box", true) }, "离线"},
		"old":        {func(l *lan) { l.keeps = map[string]bool{"box": true} }, "旧版"},
		"no answer":  {func(l *lan) { l.set(l.mute, "box", true) }, "没有回应"},
		"turned off": {func(l *lan) { l.devs["box"].opt.MemoryOn = func() bool { return false }; l.restart("box") }, "关掉了记忆"},
	} {
		l, look := lookRig(t)
		x.change(l)
		for _, a := range []protocol.MemoryAction{protocol.MemorySearch, protocol.MemoryRead} {
			text, err := look(a, "m_000000000000000000")
			if err != nil {
				text = err.Error()
			}
			if !strings.Contains(text, "「box」") || !strings.Contains(text, x.says) || strings.Contains(text, "发布前") {
				t.Errorf("%s, %s: %s", name, a, text)
			}
		}
	}
}

// The device that is asked judges by itself, whatever the other says.
func TestLookingIsForTheBossOnly(t *testing.T) {
	l, _ := lookRig(t)
	box, boss := l.devs["box"].m, l.devs["desk"].boss
	ask := func(device string, change func(*protocol.HubCall)) (protocol.HubAnswer, error) {
		c := protocol.HubCall{Caller: protocol.HubCaller{TaskID: boss.ID, Role: protocol.RoleBoss, CategoryID: "work", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAsk},
			Places:  []protocol.HubPlace{{Repo: "code.example.com/team/junction"}, {Repo: "code.example.com/team/secret"}},
			Request: protocol.AgentHubRequest{Action: protocol.HubMemory, Memory: &protocol.AgentMemoryRequest{Action: protocol.MemorySearch}}}
		if change != nil {
			change(&c)
		}
		return box.HubCall(context.Background(), device, c)
	}
	if ans, err := ask("d_desk", nil); err != nil || len(ans.Memories) != 1 || ans.Memories[0].Title != "发布前先看日志" || ans.Memories[0].Body != "" || ans.Memories[0].TaskTitle != "" {
		t.Errorf("%+v %v", ans, err)
	}
	for name, x := range map[string]struct {
		device string
		change func(*protocol.HubCall)
	}{
		"a device it does not live on": {"d_rack", nil},
		"a task of it":                 {"d_desk", func(c *protocol.HubCall) { c.Caller.Role = "" }},
		"another boss's name":          {"d_desk", func(c *protocol.HubCall) { c.Caller.CategoryID = "personal" }},
		"another conversation":         {"d_desk", func(c *protocol.HubCall) { c.Caller.TaskID = "t_other" }},
		"to change something":          {"d_desk", func(c *protocol.HubCall) { c.Request.Memory.Action = protocol.MemoryDelete }},
		"only what is not its own":     {"d_desk", func(c *protocol.HubCall) { c.Places = c.Places[1:] }},
	} {
		if ans, err := ask(x.device, x.change); err == nil || len(ans.Memories) != 0 || strings.Contains(fmt.Sprint(err), "secret") {
			t.Errorf("%s: %+v %v", name, ans, err)
		}
	}
	// Another project in the same repository belongs to a boss that may not use that device.
	var dir string
	for _, p := range l.devs["box"].wd.Projects() {
		if p.Name == "junction" {
			dir = filepath.Join(p.Path, "web")
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := l.devs["box"].wd.Add(dir); err != nil {
		t.Fatal(err)
	}
	l.give("box", "personal", dir)
	if ans, err := ask("d_desk", nil); err != nil || len(ans.Memories) != 1 {
		t.Fatalf("before the limit: %+v %v", ans, err)
	}
	l.put("box", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_box"} })
	if ans, err := ask("d_desk", nil); err == nil || len(ans.Memories) != 0 {
		t.Errorf("from a device the project must not get to: %+v %v", ans, err)
	}
}

func TestNoLookingBeforeTheUserSaysSo(t *testing.T) {
	l, look := lookRig(t)
	desk, box := l.devs["desk"].opt.Memory.(*memory.Service), l.devs["box"].opt.Memory.(*memory.Service)
	box.Kept = nil
	if text, err := look(protocol.MemorySearch, ""); err != nil || strings.Contains(text, "发布前") || !strings.Contains(text, "还没开始共用") {
		t.Errorf("box did not hold back: %s %v", text, err)
	}
	box.Begin(context.Background())
	desk.Kept = nil
	if text, err := look(protocol.MemorySearch, ""); err != nil || strings.Contains(text, "发布前") || !strings.Contains(text, "还没开始共用") {
		t.Errorf("desk did not: %s %v", text, err)
	}
}

func TestAFolderThatGotARepository(t *testing.T) {
	l := newLan(t, "desk")
	d := l.devs["desk"]
	st, err := memory.Open(context.Background(), filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := &memory.Service{Store: st, Home: d.opt.DataDir, Self: func() string { return "d_desk" }, Dial: func() http.RoundTripper { return nil }, Known: func() (map[string]string, error) { return nil, nil }}
	d.opt.Memory = svc
	l.restart("desk")
	dir := l.project("desk", "notes", "", "")
	ctx := context.Background()
	if _, err := svc.Save(ctx, protocol.SaveMemoryRequest{Scope: memory.FolderScope(dir), Title: "只在这台"}); err != nil {
		t.Fatal(err)
	}
	repoWith(t, dir, "https://code.example.com/me/notes.git")
	scope, err := d.m.memoryScope(ctx, dir)
	if err != nil || scope != "repo:code.example.com/me/notes#" {
		t.Fatalf("%s %v", scope, err)
	}
	if v, _ := svc.Scope(ctx, scope); v.Count != 0 {
		t.Error("it went to the repository, and so to other devices, without a word")
	}
	r, _, err := d.m.memoryReach(&task{kin: kin{owner: true, place: dir}, t: protocol.Task{Workdir: dir}})(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if text, _, err := svc.Agent(ctx, r, protocol.AgentMemoryRequest{Action: protocol.MemorySearch}, memory.Writer{}); err != nil || !strings.Contains(text, "只在这台") {
		t.Errorf("agents here cannot see it meanwhile: %s %v", text, err)
	}
}
