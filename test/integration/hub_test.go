package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestWorkGoesToAnotherDevice: a boss on one device has work done on the one that has what it needs, hears of the
// result there, also when it was off meanwhile, and nothing of it is kept on rift-server.
func TestWorkGoesToAnotherDevice(t *testing.T) {
	a := newEnvAccount(t)
	a.project(a.desk)
	a.project(a.box)
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	eventually(t, "box knows whose project it is", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.ID == "work" && len(c.Matched) == 1 })
	})
	if code := a.box.do("PUT", "/v1/device-settings", protocol.DeviceSettings{Tools: &[]protocol.OwnTool{{Name: "真机", Note: "安卓手机"}}}, nil); code != 200 {
		t.Fatalf("say what box has = %d", code)
	}
	all := protocol.PermissionAll
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
		t.Fatalf("let its tasks do everything = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	a.desk.say(boss.ID, `[[rift list_devices {"query":"真机"}]]`)
	if evs := a.desk.answered(boss.ID, 1); !slices.ContainsFunc(evs, func(e protocol.Event) bool {
		return e.Type == protocol.EventAssistantText && strings.Contains(e.Text, "「box」") && strings.Contains(e.Text, "other:真机：安卓手机")
	}) {
		t.Error("the boss does not find what box has")
	}
	eventually(t, "box knows the boss and what its tasks may do", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.BossTaskID == boss.ID && c.Ways.WorkerMode == all })
	})
	const words = "check-it-on-the-real-phone"
	a.desk.say(boss.ID, `[[rift start_task {"text":"`+words+`","project":"proj","needs":["other:真机"],"title":"在真机上看一遍"}]]`)
	var child protocol.Task
	eventually(t, "box does the work", func() bool {
		var all []protocol.Task
		a.box.do("GET", "/v1/tasks", nil, &all)
		i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
		if i >= 0 {
			child = all[i]
		}
		return i >= 0
	})
	if child.ParentDeviceID != a.id[a.desk] || child.ParentRole != protocol.RoleBoss {
		t.Errorf("it does not say from where it is: %+v", child)
	}
	if child.PermissionMode != all {
		t.Errorf("the user let it do everything; it may do %s", child.PermissionMode)
	}
	heard := func(n int) bool {
		got := 0
		for _, ev := range a.desk.events(boss.ID) {
			if ev.Type == protocol.EventUserMessage && len(ev.From) > 0 && ev.From[0].Kind == protocol.MessageDone && ev.From[0].DeviceID == a.id[a.box] {
				got++
			}
		}
		return got == n
	}
	eventually(t, "the boss hears of it", func() bool { return heard(1) })

	// While the user has it do something there, the boss asks for more, and goes off before that is done.
	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.box.wait(child.ID, protocol.TaskIdle)
	a.box.say(child.ID, "[[slow 3000]]")
	a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+child.ID+`","text":"one more thing"}]]`)
	eventually(t, "it waits its turn on box", func() bool {
		return slices.ContainsFunc(a.box.events(child.ID), func(e protocol.Event) bool { return e.Type == protocol.EventQueue && len(e.Queue) == 1 })
	})
	a.desk.kill()
	eventually(t, "box is done with both", func() bool {
		done := 0
		for _, ev := range a.box.events(child.ID) {
			if ev.Type == protocol.EventTurnDone {
				done++
			}
		}
		return done == 3
	})
	a.desk.start()
	eventually(t, "the boss hears of it once it is back", func() bool { return heard(2) })

	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.box.wait(child.ID, protocol.TaskIdle)
	a.box.say(child.ID, "[[slow 8000]]")
	a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+child.ID+`","text":"not that way","steer":true}]]`)
	eventually(t, "it is said into the turn on box", func() bool {
		return slices.ContainsFunc(a.box.events(child.ID), func(e protocol.Event) bool {
			return e.Type == protocol.EventUserMessage && len(e.From) == 1 && e.From[0].Steered && strings.Contains(e.Text, "not that way")
		})
	})
	eventually(t, "the boss is told so", func() bool {
		return slices.ContainsFunc(a.desk.events(boss.ID), func(e protocol.Event) bool {
			return e.Type == protocol.EventAssistantText && strings.Contains(e.Text, "已经插话") && !strings.Contains(e.Text, "旧版")
		})
	})

	if where := holdsAny(a.serverData, words, "真机"); where != "" {
		t.Errorf("rift-server's files hold some of it: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if strings.Contains(l.String(), words) {
			t.Error("a log holds what was to be done")
		}
	}
}

// brief is what the agent of a task that is there was told at its start.
func (r *riftd) brief(id string) string {
	r.t.Helper()
	found, _ := filepath.Glob(filepath.Join(r.home(), ".rift", "agent-tools", id+".memory-*.md"))
	var at time.Time
	text := ""
	for _, p := range found {
		// That of the one before may not be gone yet.
		if st, err := os.Stat(p); err == nil && st.ModTime().After(at) {
			b, _ := os.ReadFile(p)
			at, text = st.ModTime(), string(b)
		}
	}
	return text
}

// kept makes a project of that name in the repository at remote and has the boss of work look after it, or nobody.
func (r *riftd) kept(name, remote string, boss bool) string {
	r.t.Helper()
	dir := filepath.Join(r.home(), name)
	for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "remote", "add", "origin", remote}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			r.t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		r.t.Fatalf("add %s = %d", name, code)
	}
	var ps []protocol.Project
	r.do("GET", "/v1/projects", nil, &ps)
	dir = ps[slices.IndexFunc(ps, func(p protocol.Project) bool { return filepath.Base(p.Path) == name })].Path
	if boss {
		var cs []protocol.Category
		r.do("GET", "/v1/categories", nil, &cs)
		c := cs[slices.IndexFunc(cs, func(c protocol.Category) bool { return c.ID == "work" })]
		all := append(c.Projects, dir)
		if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &all}, nil); code != 200 {
			r.t.Fatalf("give %s to the boss = %d", name, code)
		}
	}
	return dir
}

// TestABossKnowsTheProjectsOfOtherDevices: what a boss is told of its projects covers all of the user's devices, keeps up
// with them, and says what cannot be seen; neither rift-server nor a log hears of it.
func TestABossKnowsTheProjectsOfOtherDevices(t *testing.T) {
	a := newEnvAccount(t)
	a.desk.kept("webshop", "https://code.example.com/acme/webshop.git", true)
	a.box.kept("webshop-clone", "git@code.example.com:acme/webshop.git", true)
	manual := a.box.kept("manual", "https://code.example.com/acme/manual.git", true)
	a.box.kept("sandbox", "https://code.example.com/acme/sandbox.git", false)
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	a.desk.say(boss.ID, "[[rift change_my_ways {}]]")
	if evs := a.desk.answered(boss.ID, 1); !slices.ContainsFunc(evs, func(e protocol.Event) bool {
		return e.Type == protocol.EventAssistantText && strings.Contains(e.Text, "- manual：「box」（"+manual)
	}) {
		t.Error("its tools do not tell it of the project on box")
	}
	a.desk.say(boss.ID, "hi")
	a.desk.answered(boss.ID, 2)
	text := a.desk.brief(boss.ID)
	_, shown, _ := strings.Cut(text, "- 管的项目")
	t.Logf("what the boss is told:\n- 管的项目%s", shown)
	for _, want := range []string{"- webshop：这台设备（", "、「box」（", "- manual：「box」（" + manual, "\n- sandbox：「box」（"} {
		if !strings.Contains(text, want) {
			t.Errorf("it is not told %q", want)
		}
	}
	if strings.Count(text, "webshop：") != 1 || strings.Contains(text, "- webshop-clone") {
		t.Error("one project on two devices is told of twice")
	}

	// Added in the middle of the conversation.
	a.rack.kept("late", "https://code.example.com/acme/late.git", true)
	a.desk.say(boss.ID, "[[rift list_devices {}]]")
	a.desk.answered(boss.ID, 3)
	a.desk.say(boss.ID, "hi again")
	a.desk.answered(boss.ID, 4)
	if !strings.Contains(a.desk.brief(boss.ID), "- late：「rack」（") {
		t.Error("it is not told of what was added")
	}

	a.box.kill()
	eventually(t, "desk sees that box is off", func() bool {
		var list []protocol.Device
		a.desk.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, a.id[a.box])
		return ok && !d.Online
	})
	a.desk.kill()
	a.desk.start()
	a.sees(a.desk, a.rack)
	began := time.Now()
	a.desk.say(boss.ID, `[[rift list_tasks {"project":"manual"}]]`)
	evs := a.desk.answered(boss.ID, 5)
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("a device that is off held it up for %v", took)
	}
	if !slices.ContainsFunc(evs, func(e protocol.Event) bool {
		return e.Type == protocol.EventAssistantText && strings.Contains(e.Text, "它归你管，在「box」（离线")
	}) {
		t.Error("it is not told where a project of a device that is off is")
	}
	_, shown, _ = strings.Cut(a.desk.brief(boss.ID), "- 管的项目")
	t.Logf("with box off:\n- 管的项目%s", shown)
	if !strings.Contains(shown, "离线，可能不是最新") {
		t.Error("what was known last is not said to be that")
	}
	if where := holdsAny(a.serverData, "acme/manual"); where != "" {
		t.Errorf("rift-server's files hold it: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if strings.Contains(l.String(), "acme/manual") {
			t.Errorf("a log holds it:\n%s", l.String())
		}
	}
}

// TestABossIsToldWhatItCannotSee: something on the board goes to the device a boss names, what waits there for the user is
// not begun without its number, and before rift-server was reached the other devices are not said to have nothing.
func TestABossIsToldWhatItCannotSee(t *testing.T) {
	a := newEnvAccount(t)
	proj := a.project(a.desk).proj
	boxProj := a.project(a.box).proj
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	eventually(t, "box knows the boss and its project", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.BossTaskID == boss.ID && len(c.Matched) == 1 })
	})
	add := func(r *riftd, title, project, major string) (x protocol.Todo) {
		t.Helper()
		if code := r.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Project: &project, Major: &major}, &x); code/100 != 2 {
			t.Fatalf("add %s = %d", title, code)
		}
		return x
	}
	mine := add(a.desk, "整理说明", proj, "")
	waits := add(a.box, "换一家短信服务", boxProj, "要花钱")
	a.desk.say(boss.ID, `[[rift start_task {"text":"整理一遍","todo_id":"`+mine.ID+`","device":"box"}]]`)
	a.desk.says(boss.ID, "it went to box", "已派出", "在「box」上")
	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.desk.say(boss.ID, `[[rift start_task {"text":"照用户说的做","title":"换一家短信服务","project":"proj"}]]`)
	a.desk.says(boss.ID, "what waits on box is not begun here", "「box」", waits.ID, "等用户批准")
	a.desk.wait(boss.ID, protocol.TaskIdle)

	a.desk.kill()
	a.desk.unserved(a.base)
	a.desk.start()
	a.desk.say(boss.ID, `[[rift list_tasks {}]]`)
	a.desk.says(boss.ID, "it does not take this device for the only one", "还没连上服务端")
}

// unserved has the device look for its rift-server where there is none.
func (r *riftd) unserved(base string) {
	r.t.Helper()
	found := false
	err := filepath.WalkDir(r.home(), func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || filepath.Ext(p) != ".json" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), base) {
			return err
		}
		found = true
		return os.WriteFile(p, []byte(strings.ReplaceAll(string(b), base, "http://127.0.0.1:1")), 0o600)
	})
	if err != nil || !found {
		r.t.Fatalf("no address of rift-server to change: %v", err)
	}
}

// Something the user added and agreed to goes to another device as it is (decision 0278), and stays in one place when that
// device stops answering on the way.
func TestAThingGoesToAnotherDeviceWhole(t *testing.T) {
	a := newEnvAccount(t)
	proj := a.project(a.desk).proj
	a.project(a.box)
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	eventually(t, "box knows the boss and its project", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.BossTaskID == boss.ID && len(c.Matched) == 1 })
	})
	on := func(r *riftd, id string) (x protocol.Todo, ok bool) {
		var list protocol.TodoList
		r.do("GET", "/v1/todos", nil, &list)
		i := slices.IndexFunc(list.Todos, func(x protocol.Todo) bool { return x.ID == id })
		if i < 0 {
			return x, false
		}
		return list.Todos[i], true
	}
	for _, stops := range []bool{false, true} {
		title, text, major, yes := fmt.Sprintf("换掉旧的短信服务，停下 %v", stops), "验证码改用新的发", "要花钱", true
		var x protocol.Todo
		if code := a.desk.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Text: &text, Project: &proj, Major: &major}, &x); code/100 != 2 {
			t.Fatalf("add = %d", code)
		}
		if code := a.desk.do("PATCH", "/v1/todos/"+x.ID, protocol.TodoChange{Version: x.Version, Approved: &yes}, nil); code != 200 {
			t.Fatalf("agree = %d", code)
		}
		a.desk.say(boss.ID, `[[rift start_task {"text":"照着做","todo_id":"`+x.ID+`","device":"box"}]]`)
		if stops {
			// Wherever that finds it: before it was fetched, or after.
			eventually(t, "it leaves", func() bool { here, ok := on(a.desk, x.ID); return !ok || here.Moving != nil })
			a.box.kill()
			a.box.start()
		} else {
			eventually(t, "it arrives", func() bool { _, ok := on(a.box, x.ID); return ok })
		}
		one := func() bool {
			here, h := on(a.desk, x.ID)
			_, b := on(a.box, x.ID)
			return h != b && here.Moving == nil
		}
		// desk looks every 20 seconds, and once box is back.
		for deadline := time.Now().Add(time.Minute); !one(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("stopped %v: it is not in one place", stops)
			}
		}
		got, there := on(a.box, x.ID)
		if !there {
			if !stops {
				t.Fatal("it did not go")
			}
			got, _ = on(a.desk, x.ID)
		}
		if got.Title != title || got.Text != text || got.Major != major || !got.Approved || got.AddedBy != nil {
			t.Errorf("stopped %v: it became %+v", stops, got)
		}
		a.desk.wait(boss.ID, protocol.TaskIdle)
	}
}

// The user picks another device to begin something: what the clients ask for, one after the other.
func TestTheUserBeginsAThingOnAnotherDevice(t *testing.T) {
	a := newEnvAccount(t)
	proj, there := a.project(a.desk).proj, a.project(a.box).proj
	title, text, major := "换掉旧的短信服务", "验证码改用新的发", "要花钱"
	var x, held protocol.Todo
	if code := a.desk.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Text: &text, Project: &proj, Major: &major}, &x); code/100 != 2 {
		t.Fatalf("add = %d", code)
	}
	hand := func(req protocol.TodoHand) int {
		held = protocol.Todo{}
		// From the other device, as a page or a phone asks for it.
		return a.box.do("POST", "/v1/devices/"+a.id[a.desk]+"/v1/todos/"+x.ID+"/hand", req, &held)
	}
	to := protocol.TodoHand{Version: x.Version, DeviceID: a.id[a.box]}
	if code := hand(to); code != 200 || held.Moving == nil {
		t.Fatalf("hand over = %d %+v", code, held)
	}
	req := protocol.CreateTaskRequest{Workdir: there, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: "照着做", ClientMsgID: "u1", TodoID: x.ID, TodoDeviceID: a.id[a.desk], TodoTaskID: held.Moving.TaskID}
	bad := req
	bad.Agent = "nobody"
	if code := a.box.do("POST", "/v1/tasks", bad, nil); code != 400 {
		t.Errorf("an agent that is not there = %d", code)
	}
	if code := hand(protocol.TodoHand{}); code != 200 || held.Moving != nil || held.Approved || held.State != protocol.TodoNext {
		t.Fatalf("it is not free again: %d %+v", code, held)
	}
	to.Version = held.Version
	if code := hand(to); code != 200 {
		t.Fatalf("hand over once more = %d", code)
	}
	req.TodoTaskID = held.Moving.TaskID
	var task struct{ ID, Error string }
	if code := a.box.do("POST", "/v1/tasks", req, &task); code/100 != 2 || task.ID != req.TodoTaskID {
		t.Fatalf("begin = %d %+v", code, task)
	}
	list := func(r *riftd) (out []protocol.Todo) {
		var l protocol.TodoList
		r.do("GET", "/v1/todos", nil, &l)
		return l.Todos
	}
	eventually(t, "desk lets go of it", func() bool { return len(list(a.desk)) == 0 })
	got := list(a.box)
	if len(got) != 1 || got[0].ID != x.ID || got[0].TaskID != task.ID || got[0].Text != text || got[0].Major != major || !got[0].Approved || got[0].AddedBy != nil {
		t.Errorf("box has %+v", got)
	}
}
