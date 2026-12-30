package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"rift/internal/memory"
	"rift/internal/policy"
	"rift/internal/projectmarks"
	"rift/internal/protocol"
)

// marksWire carries what devices tell each other of projects, as riftd's API does.
type marksWire struct {
	l  *lan
	me string
}

func (w marksWire) syncer() *projectmarks.Syncer {
	b := w.l.devs[w.me]
	return &projectmarks.Syncer{Store: b.opt.Marks, Self: b.opt.SelfDeviceID, Devices: peerOf{w.l, w.me}.List, Dial: func() http.RoundTripper { return w },
		Asks: func(d string) []string { return b.m.PutWith(d) }, Answer: func(p []string) map[string]string { return b.m.MarkKeysAt(p) }}
}

func (w marksWire) RoundTrip(r *http.Request) (*http.Response, error) {
	n := strings.TrimPrefix(r.URL.Hostname(), "d_")
	w.l.mu.Lock()
	off, old := w.l.off[n] || w.l.off[w.me], w.l.old[n]
	w.l.mu.Unlock()
	if off {
		return nil, errors.New("offline")
	}
	var req, ans protocol.ProjectSync
	code := http.StatusNotFound
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, err
	}
	if !old {
		var err error
		if ans, err = (marksWire{w.l, n}).syncer().Receive(req, false); err != nil {
			return nil, err
		}
		code = http.StatusOK
	}
	b, _ := json.Marshal(ans)
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
}

// follow has those that are there tell each other of everything until nobody has news, as riftd does each time it saw
// the others.
func (l *lan) follow() {
	l.t.Helper()
	var there []string
	for _, n := range []string{"desk", "box", "rack"} {
		if l.devs[n] != nil && !l.off[n] && !l.old[n] {
			there = append(there, n)
		}
	}
	for _, a := range there {
		for _, b := range there {
			if a < b {
				l.agree(a, b)
			}
		}
	}
	for range 3 {
		for _, n := range there {
			l.devs[n].m.FollowProjects()
			(marksWire{l, n}).syncer().Sync(context.Background())
		}
	}
	for _, n := range there {
		l.devs[n].m.FollowProjects()
	}
}

// updated is as if all were updated only now: what they have is from before devices told each other.
func (l *lan) updated() {
	l.t.Helper()
	for _, b := range l.devs {
		if err := b.opt.Marks.Forget(); err != nil {
			l.t.Fatal(err)
		}
	}
}

func (l *lan) put(n, category string, change func(*protocol.CategoryChange, protocol.Category)) {
	l.t.Helper()
	b := l.devs[n]
	c, ok := b.cats.Get(category)
	if !ok {
		l.t.Fatalf("%s knows no %s", n, category)
	}
	ch := protocol.CategoryChange{}
	change(&ch, c)
	if _, err := b.m.UpdateCategory(context.Background(), category, ch); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lan) give(n, category, path string) {
	l.t.Helper()
	l.put(n, category, func(ch *protocol.CategoryChange, c protocol.Category) {
		ch.Projects = ptr(append(slices.Clone(c.Projects), path))
	})
}

func (l *lan) take(n, category, path string) {
	l.t.Helper()
	l.put(n, category, func(ch *protocol.CategoryChange, c protocol.Category) {
		ch.Projects = ptr(slices.DeleteFunc(slices.Clone(c.Projects), func(p string) bool { return p == path }))
	})
}

func (l *lan) name(n, path string) string {
	l.t.Helper()
	p, ok := l.devs[n].m.projectAt(path)
	if !ok {
		l.t.Fatalf("%s has no %s", n, path)
	}
	return p.Name
}

func (l *lan) rename(n, path, name string) {
	l.t.Helper()
	if _, err := l.devs[n].m.UpdateProject(context.Background(), protocol.UpdateProjectRequest{Path: path, Name: name}); err != nil {
		l.t.Fatal(err)
	}
}

// belongs checks whose a project is on each device, by its paths there.
func (l *lan) belongs(when, category string, at map[string]string) {
	l.t.Helper()
	for n, path := range at {
		if got := l.devs[n].m.categoryOfProject(path); got != category {
			l.t.Errorf("%s: on %s it belongs to %q, want %q", when, n, got, category)
		}
	}
}

func TestAProjectIsGivenToABossOnce(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction-copy", junctionRepo, "")}
	other := l.project("box", "junction", "https://code.example.com/team/another.git", "")
	l.follow()
	l.set(l.off, "box", true)
	l.give("desk", "work", at["desk"])
	l.follow()
	l.belongs("while box is off", "", map[string]string{"box": at["box"]})
	l.set(l.off, "box", false)
	l.follow()
	l.belongs("given on desk", "work", at)
	l.belongs("another of that name", "", map[string]string{"box": other})
	// A device that gets it later has it so from the start.
	at["rack"] = l.project("rack", "j", junctionRepo, "")
	l.devs["rack"].m.FollowProjects()
	l.belongs("new on rack", "work", at)

	l.put("rack", "personal", func(ch *protocol.CategoryChange, c protocol.Category) { ch.Also = &[]string{at["rack"]} })
	l.follow()
	for n, path := range at {
		if !l.devs[n].m.looksAfter("personal", path) {
			t.Errorf("on %s the other boss does not look after it as well", n)
		}
	}
	// Taken out, it goes to the one that looks after it as well, everywhere; and then to nobody.
	l.take("box", "work", at["box"])
	l.follow()
	l.belongs("taken from the first", "personal", at)
	for n, path := range at {
		if l.devs[n].m.looksAfter("work", path) {
			t.Errorf("on %s the boss it was taken from still sees it", n)
		}
	}
	l.take("desk", "personal", at["desk"])
	l.follow()
	l.belongs("taken from both", "", at)
}

func TestFollowingIsNotUndoneWithSomethingElse(t *testing.T) {
	l := newLan(t, "desk", "box")
	at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
	l.follow()
	l.put("box", "work", func(ch *protocol.CategoryChange, _ protocol.Category) {
		ch.Ways = &protocol.WaysChange{Talk: ptr("短一点")}
	})
	stale, _ := l.devs["box"].cats.Get("work")
	l.give("desk", "work", at["desk"])
	l.follow()
	if _, err := l.devs["box"].m.UndoCategory(context.Background(), "work"); err != nil {
		t.Fatal(err)
	}
	l.follow()
	l.belongs("after an undo of how it talks", "work", at)
	// A page that was open before knows nothing of it yet.
	more := l.project("box", "more", "", "")
	l.put("box", "work", func(ch *protocol.CategoryChange, _ protocol.Category) {
		ch.ProjectsWere, ch.Projects = &stale.Projects, ptr(append(slices.Clone(stale.Projects), more))
	})
	l.follow()
	l.belongs("after a change from an old page", "work", at)
	l.belongs("what that page changed", "work", map[string]string{"box": more})
}

func TestApartTheStricterCounts(t *testing.T) {
	for _, first := range []string{"desk", "box"} {
		l := newLan(t, "desk", "box")
		at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
		l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk", "d_box"} })
		l.follow()
		l.set(l.off, "box", true)
		then := map[string]string{"desk": "personal", "box": "work"}
		if first == "box" {
			then = map[string]string{"desk": "work", "box": "personal"}
		}
		for n, c := range then {
			l.give(n, c, at[n])
		}
		l.set(l.off, "box", false)
		l.follow()
		l.belongs("given to both apart", "personal", at)
		// It does not change hands again once the limits are others.
		l.put("desk", "work", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk", "d_box"} })
		l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{} })
		l.follow()
		l.belongs("after other limits", "personal", at)
		// The user has the last word.
		l.give("box", "work", at["box"])
		l.follow()
		l.belongs("given again", "work", at)
	}
}

func TestWhatEachDeviceHadBefore(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	const limited, open, mine = "https://code.example.com/a.git", "https://code.example.com/b.git", "https://code.example.com/c.git"
	l.put("desk", "work", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk", "d_box"} })
	l.follow()
	strict := map[string]string{"desk": l.project("desk", "a", limited, "work"), "box": l.project("box", "a", limited, "personal")}
	alone := map[string]string{"desk": l.project("desk", "b", open, "personal"), "box": l.project("box", "b", open, "")}
	l.updated()
	l.follow()
	l.belongs("one of them is stricter", "work", strict)
	l.belongs("only one had said", "personal", alone)
	// Neither is stricter: both stay as they are, until the user says something.
	l.put("desk", "work", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{} })
	l.follow()
	same := map[string]string{"desk": l.project("desk", "c", mine, "work"), "box": l.project("box", "c", mine, "personal")}
	l.updated()
	l.follow()
	l.belongs("on desk", "work", map[string]string{"desk": same["desk"]})
	l.belongs("on box", "personal", map[string]string{"box": same["box"]})
	l.take("desk", "work", same["desk"])
	l.give("desk", "work", same["desk"])
	l.follow()
	l.belongs("the user said so", "work", same)
}

func TestFollowingLetsNothingOutAtFirst(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk := l.project("desk", "junction", junctionRepo, "personal")
	box := l.project("box", "junction", junctionRepo, "")
	// By its address it is kept to box; on desk the user had said otherwise before devices told each other.
	l.put("box", "work", func(ch *protocol.CategoryChange, _ protocol.Category) {
		ch.Repos, ch.Devices = &[]string{"code.example.com/team/junction"}, &[]string{"d_box"}
	})
	l.updated()
	l.follow()
	l.belongs("on box", "work", map[string]string{"box": box})
	l.belongs("on desk", "personal", map[string]string{"desk": desk})
	// Said by the user since, it goes for both.
	l.take("desk", "personal", desk)
	l.give("desk", "personal", desk)
	l.follow()
	l.belongs("said again", "personal", map[string]string{"desk": desk, "box": box})
}

func TestAnotherAddressLetsNothingOut(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.project("desk", "open", "https://github.com/me/open.git", "personal")
	l.follow()
	desk := l.devs["desk"]
	open := desk.wd.Projects()[slices.IndexFunc(desk.wd.Projects(), func(p protocol.Project) bool { return p.Name == "open" })].Path
	l.take("desk", "personal", open)
	l.give("desk", "personal", open)
	secret := l.project("box", "secret", junctionRepo, "work")
	l.put("desk", "work", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk", "d_box"} })
	l.follow()
	// An agent can change this without the user.
	if out, err := exec.Command("git", "-C", secret, "remote", "set-url", "origin", "https://github.com/me/open.git").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	l.devs["box"].m.forgetRepo(secret)
	l.devs["box"].m.addRepos([]protocol.Project{{Path: secret}})
	l.follow()
	l.belongs("under the address of another", "work", map[string]string{"box": secret})
}

func TestAnAddressGivesNoProjectAway(t *testing.T) {
	l := newLan(t, "desk", "box")
	mine, theirs := l.project("desk", "mine", "", "personal"), l.project("box", "junction", junctionRepo, "")
	l.put("desk", "work", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Also = &[]string{mine} })
	l.follow()
	repoWith(t, mine, junctionRepo)
	l.devs["desk"].m.forgetRepo(mine)
	l.devs["desk"].m.addRepos([]protocol.Project{{Path: mine}})
	l.follow()
	l.belongs("one whose address an agent took", "", map[string]string{"box": theirs})
	l.belongs("the folder that got it", "personal", map[string]string{"desk": mine})
	if l.devs["box"].m.looksAfter("work", theirs) {
		t.Error("a boss got to it for an address")
	}
	// The user still can.
	l.take("desk", "personal", mine)
	l.follow()
	l.belongs("said by the user", "work", map[string]string{"desk": mine, "box": theirs})
}

func TestWorkOnAProjectThatFollowedKeepsToItsDevices(t *testing.T) {
	l := newLan(t, "desk", "box")
	at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
	l.put("desk", "personal", func(ch *protocol.CategoryChange, _ protocol.Category) { ch.Devices = &[]string{"d_desk"} })
	l.follow()
	box := l.devs["box"]
	begin := func() error {
		_, err := box.m.Create(context.Background(), protocol.CreateTaskRequest{Agent: protocol.AgentClaudeCode, Workdir: at["box"], Prompt: "看看", PermissionMode: protocol.PermissionAuto, ClientMsgID: randHex(4)})
		return err
	}
	if err := begin(); err != nil {
		t.Fatal(err)
	}
	l.give("desk", "personal", at["desk"])
	l.follow()
	refused(t, "work on box", begin(), "只能在 desk 上做")
	// Its memories go by the same, also on a device without the project.
	scope := memory.RepoScope("code.example.com/team/junction", "")
	if err := os.RemoveAll(at["box"]); err != nil {
		t.Fatal(err)
	}
	if _, err := box.m.RemoveProject(at["box"]); err != nil {
		t.Fatal(err)
	}
	l.follow()
	if box.m.MayRemember(scope, "d_rack") || !box.m.MayRemember(scope, "d_desk") {
		t.Error("the memories of the project go to other devices than its work")
	}
}

func TestAProjectOfABossJustMade(t *testing.T) {
	l := newLan(t, "desk", "box")
	at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
	l.follow()
	c, err := l.devs["desk"].m.MakeCategory(protocol.CategoryChange{Ways: &protocol.WaysChange{Name: ptr("小西")}, Projects: &[]string{at["desk"]}})
	if err != nil {
		t.Fatal(err)
	}
	// What it is given reaches box before box has heard of it.
	(marksWire{l, "desk"}).syncer().Sync(context.Background())
	l.devs["box"].m.FollowProjects()
	l.belongs("not known yet", "", map[string]string{"box": at["box"]})
	l.follow()
	l.belongs("known by now", c.ID, at)
}

func TestNamesFollow(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	desk, box := l.project("desk", "junction", junctionRepo, ""), l.project("box", "junction-copy", junctionRepo, "")
	loose := map[string]string{"desk": l.project("desk", "notes", "", ""), "box": l.project("box", "notes", "", "")}
	l.follow()
	l.rename("desk", desk, "路口")
	l.rename("desk", loose["desk"], "笔记")
	l.follow()
	if got := l.name("box", box); got != "路口" {
		t.Errorf("on box it is called %q", got)
	}
	if got := l.name("box", loose["box"]); got != "notes" {
		t.Errorf("a folder of the same name in no repository is taken for the same: %q", got)
	}
	// A page that was open since before saves something else.
	if _, err := l.devs["box"].m.UpdateProject(context.Background(), protocol.UpdateProjectRequest{Path: box, NameWas: ptr(""), InitScript: "true"}); err != nil {
		t.Fatal(err)
	}
	l.follow()
	if a, b := l.name("desk", desk), l.name("box", box); a != "路口" || b != "路口" {
		t.Errorf("an old page took the name back: %q, %q", a, b)
	}
	// The name of the folder again: each its own.
	l.rename("box", box, "")
	l.follow()
	if a, b := l.name("desk", desk), l.name("box", box); a != "junction" || b != "junction-copy" {
		t.Errorf("without a name: %q, %q", a, b)
	}
	// One the user put apart is left alone; one put with it follows, though in no repository.
	l.rename("desk", desk, "")
	group := func(n, path string, g protocol.ProjectGroup) {
		t.Helper()
		if _, err := l.devs[n].m.UpdateProject(context.Background(), protocol.UpdateProjectRequest{Path: path, Group: &g}); err != nil {
			t.Fatal(err)
		}
	}
	apart := l.project("rack", "apart", junctionRepo, "")
	group("rack", apart, protocol.ProjectGroup{Mode: protocol.GroupAlone})
	group("box", loose["box"], protocol.ProjectGroup{Mode: protocol.GroupWith, DeviceID: "d_desk", Path: desk})
	l.follow()
	l.rename("desk", desk, "新路口")
	l.follow()
	if got := l.name("rack", apart); got != "apart" {
		t.Errorf("put apart it is called %q", got)
	}
	if got := l.name("box", loose["box"]); got != "junction-copy" && got != "notes" {
		// Two on box are the same now, and keep names of their own.
		t.Errorf("one of two copies is called %q", got)
	}
	if _, err := l.devs["box"].m.RemoveProject(box); err != nil {
		t.Fatal(err)
	}
	l.rename("desk", desk, "大路口")
	l.follow()
	if got := l.name("box", loose["box"]); got != "大路口" {
		t.Errorf("put with it by the user it is called %q", got)
	}
}

func TestNamesEachDeviceHadStay(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	at := map[string]string{}
	for n, name := range map[string]string{"desk": "前端", "box": "网页", "rack": ""} {
		at[n] = l.project(n, "junction", junctionRepo, "")
		if name != "" {
			l.rename(n, at[n], name)
		}
	}
	l.updated()
	l.follow()
	if a, b, c := l.name("desk", at["desk"]), l.name("box", at["box"]), l.name("rack", at["rack"]); a != "前端" || b != "网页" || c != "junction" {
		t.Errorf("after the update: %q %q %q", a, b, c)
	}
	l.rename("rack", at["rack"], "官网")
	l.follow()
	for n := range at {
		if got := l.name(n, at[n]); got != "官网" {
			t.Errorf("named by the user, on %s it is %q", n, got)
		}
	}
}

func TestADeviceFromBeforeGoesOnAsItWas(t *testing.T) {
	l := newLan(t, "desk", "box")
	at := map[string]string{"desk": l.project("desk", "junction", junctionRepo, ""), "box": l.project("box", "junction", junctionRepo, "")}
	l.set(l.old, "box", true)
	l.give("desk", "work", at["desk"])
	l.rename("desk", at["desk"], "路口")
	l.follow()
	l.belongs("an older one", "", map[string]string{"box": at["box"]})
	// What the user changes there in the meantime is not lost with its update.
	l.set(l.old, "box", false)
	l.set(l.off, "desk", true)
	l.rename("box", at["box"], "旧名字")
	l.set(l.off, "desk", false)
	l.follow()
	l.belongs("updated", "work", at)
}

func TestTheBossTakesAProjectOnlyAnotherDeviceHas(t *testing.T) {
	l := one(t, "desk", "box")
	path := l.project("box", "junction", junctionRepo, "")
	l.devs["box"].opt.Marks.Nudge = nil
	desk := l.devs["desk"]
	desk.opt.Marks.Nudge = l.follow
	req := protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &protocol.WaysChange{AddProject: "junction"}}
	outcome := func() (o policy.Outcome) {
		desk.lockBoss(t, func(x *task) { o = desk.m.decideHub(x, req) })
		return o
	}
	yes := func() {
		desk.lockBoss(t, func(x *task) { x.hubOK = map[string]bool{hubKey(req): true} })
	}
	l.follow()
	// Found only while it is asked for: the user has not been asked yet.
	_, err := l.boss("desk", req)
	refused(t, "before the user was asked", err, "再调用一次")
	if got := outcome(); got != policy.Ask {
		t.Fatalf("the user is not asked: %v", got)
	}
	_, err = l.boss("desk", req)
	refused(t, "without a yes", err, "用户批准")
	l.belongs("without a yes", "", map[string]string{"box": path})
	yes()
	out, err := l.boss("desk", req)
	if err != nil || !strings.Contains(out, "归你管了") || strings.Contains(out, "离线") {
		t.Fatalf("%q %v", out, err)
	}
	l.belongs("with a yes", "work", map[string]string{"box": path})
	if line, n := lineOf(l.guide("desk", desk.boss.ID), "- junction"); n != 1 || !strings.Contains(line, "「box」") {
		t.Errorf("its boss is told %q", line)
	}

	// What cannot be done is said at once, and not after the user agreed.
	l.project("box", "old", "https://code.example.com/old.git", "")
	desk.m.askProjects(context.Background(), "work", 0)
	req.Ways = &protocol.WaysChange{AddProject: "old"}
	if outcome() != policy.Ask {
		t.Fatal("the user is not asked of the second")
	}
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	l.set(l.off, "box", true)
	if got := outcome(); got != policy.Allow {
		t.Errorf("the user is asked for what cannot be done: %v", got)
	}
	_, err = l.boss("desk", req)
	refused(t, "an older one", err, "旧版")
	req.Ways = &protocol.WaysChange{AddProject: "nowhere"}
	if got := outcome(); got != policy.Allow {
		t.Errorf("the user is asked of a project there is not: %v", got)
	}
}

func TestADeviceThatIsOffFollowsLater(t *testing.T) {
	l := one(t, "desk", "box")
	path := l.project("box", "junction", junctionRepo, "")
	desk := l.devs["desk"]
	l.follow()
	desk.m.askProjects(context.Background(), "work", 0)
	l.set(l.off, "box", true)
	req := protocol.AgentHubRequest{Action: protocol.HubWays, Ways: &protocol.WaysChange{AddProject: "junction"}}
	desk.lockBoss(t, func(x *task) { x.hubOK = map[string]bool{hubKey(req): true} })
	out, err := l.boss("desk", req)
	if err != nil || !strings.Contains(out, "「box」现在离线") {
		t.Fatalf("%q %v", out, err)
	}
	// Given to another meanwhile, this one hears no more of it.
	if line, _ := lineOf(l.guide("desk", desk.boss.ID), "- junction"); !strings.Contains(line, "「box」") {
		t.Errorf("not among its projects: %q", line)
	}
	if err := desk.opt.Marks.Say(projectmarks.RepoKey("code.example.com/team/junction", ""), protocol.MarkBoss, "personal"); err != nil {
		t.Fatal(err)
	}
	if _, n := lineOf(l.guide("desk", desk.boss.ID), "- junction"); n != 0 {
		t.Error("it still sees what is another's by now")
	}
	l.set(l.off, "box", false)
	l.follow()
	l.belongs("back again", "personal", map[string]string{"box": path})
}

func TestClientsHearOfIt(t *testing.T) {
	l := newLan(t, "desk")
	m := l.devs["desk"].m
	heard, stop := m.Subscribe(100)
	defer stop()
	path := l.project("desk", "junction", junctionRepo, "")
	list, err := m.MuteProjects(protocol.MuteProjectsRequest{Projects: []string{"repo:code.example.com/team/junction#"}, Muted: true})
	if err != nil || len(list) != 1 || list[0].Muted == nil || !*list[0].Muted || list[0].Name != nil {
		t.Fatalf("%+v %v", list, err)
	}
	l.rename("desk", path, "路口")
	n := 0
	for len(heard) > 0 {
		if x := <-heard; x.Projects {
			n++
		}
	}
	if n < 2 {
		t.Errorf("told %d times", n)
	}
	if list = m.ProjectMarks(); len(list) != 1 || list[0].Name == nil || *list[0].Name != "路口" {
		t.Errorf("%+v", list)
	}
	if _, err := m.MuteProjects(protocol.MuteProjectsRequest{Projects: []string{"nonsense"}}); err == nil {
		t.Error("took nonsense")
	}
}
