package integration

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// memoryRun starts tasks whose agent calls one of riftd's tools, and tells what the agent got back.
type memoryRun struct {
	t    *testing.T
	r    *riftd
	proj string
	n    *int
}

func (m memoryRun) call(tool, input string) (answer string, evs []protocol.Event) {
	m.t.Helper()
	*m.n++
	var task protocol.Task
	if code := m.r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: m.proj, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[rift " + tool + " " + input + "]]", ClientMsgID: "mem" + string(rune('a'+*m.n))}, &task); code/100 != 2 {
		m.t.Fatalf("create task = %d", code)
	}
	m.r.wait(task.ID, protocol.TaskIdle)
	evs = m.r.events(task.ID)
	for _, ev := range evs {
		if ev.Type == protocol.EventAssistantText {
			answer = ev.Text
		}
	}
	return answer, evs
}

func newMemoryRun(t *testing.T, r *riftd) memoryRun {
	t.Helper()
	return memoryRunOf(t, r, "")
}

// memoryRunOf has the project be in the repository at remote before riftd hears of it: one it read without an address may
// go without for half a minute.
func memoryRunOf(t *testing.T, r *riftd, remote string) memoryRun {
	t.Helper()
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if remote != "" {
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", remote}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = proj
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir = %d", code)
	}
	return memoryRun{t, r, proj, new(int)}
}

var memoryID = regexp.MustCompile(`m_[0-9a-f]{18}`)

func TestMemoryAcrossTasks(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base, serverData, _ := startRelayOnlyServerDir(t)
	r := prepareRiftd(t, b, []string{"--name", "desk"})
	log := &lockedBuffer{}
	r.stderr = log
	r.start()
	login(t, r, base)
	m := newMemoryRun(t, r)

	const body = "body-only-in-memory-db"
	said, evs := m.call("save_memory", `{"scope":"project","title":"发布流程","summary":"先跑 CI","body":"`+body+`"}`)
	id := memoryID.FindString(said)
	if id == "" {
		t.Fatalf("saving: %s", said)
	}
	noted := false
	for _, ev := range evs {
		noted = noted || ev.Type == protocol.EventMemory && ev.Memory != nil && ev.Memory.ID == id && ev.Memory.Title == "发布流程"
		if ev.Type == protocol.EventToolCall && ev.Input["body"] != nil {
			t.Errorf("the call is kept with its text: %+v", ev.Input)
		}
	}
	if !noted {
		t.Error("the conversation does not show what was remembered")
	}
	if said, _ := m.call("search_memory", `{"query":"发布"}`); !strings.Contains(said, id) || strings.Contains(said, body) {
		t.Errorf("a new task searching: %s", said)
	}

	r.kill()
	r.start()
	said, evs = m.call("read_memory", `{"id":"`+id+`"}`)
	if !strings.Contains(said, body) {
		t.Errorf("after a restart: %s", said)
	}
	for _, ev := range evs {
		if ev.Type == protocol.EventToolResult && strings.Contains(ev.Text, body) {
			t.Error("the answer is kept with the memory's text")
		}
	}

	const value = "acme-value-kept-by-rift"
	if code := r.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "ACME_APP_KEY", Value: value}, nil); code != 200 {
		t.Fatalf("add a variable = %d", code)
	}
	if said, _ := m.call("save_memory", `{"scope":"user","title":"凭证","summary":"","body":"用 `+value+`"}`); !strings.Contains(said, "ACME_APP_KEY") || !strings.Contains(said, "没有保存") || strings.Contains(said, value) {
		t.Errorf("remembering a variable's value: %s", said)
	}
	for _, text := range []string{body, value, "发布流程"} {
		if strings.Contains(log.String(), text) {
			t.Errorf("riftd's log holds %q", text)
		}
		if holdsAny(serverData, text) != "" {
			t.Errorf("the server holds %q", text)
		}
	}
}

// TestAnotherAccountFindsNoMemories: what one account's agents remember is theirs; the next one on the device is told
// that it goes, and then it is gone from the disk too.
func TestAnotherAccountFindsNoMemories(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base, _, _ := startRelayOnlyServerDir(t)
	r := prepareRiftd(t, b, []string{"--name", "desk"})
	r.start()
	login(t, r, base)
	const body = "body-of-the-first-account"
	if code := r.do("POST", "/v1/memories", protocol.SaveMemoryRequest{Scope: "user", Title: "偏好", Body: body}, nil); code != 200 {
		t.Fatalf("save = %d", code)
	}
	var inv protocol.InviteResponse
	if code := r.do("POST", "/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Amy"}, &inv); code != 200 {
		t.Fatalf("invite = %d", code)
	}
	if code := r.do("POST", "/v1/logout", nil, nil); code/100 != 2 {
		t.Fatalf("logout = %d", code)
	}
	left := func() int {
		var ms []protocol.Memory
		r.do("GET", "/v1/memories?scope=user", nil, &ms)
		return len(ms)
	}
	amy := protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "correct-horse-battery"}
	if code, said := r.doRaw("POST", "/v1/login", amy, nil); code != 409 || !strings.Contains(said, "记忆") || left() != 1 {
		t.Fatalf("without agreeing = %d %s, %d left", code, said, left())
	}
	amy.ConfirmSwitch = true
	if code, said := r.doRaw("POST", "/v1/login", amy, nil); code != 200 {
		t.Fatalf("login = %d %s", code, said)
	}
	if n := left(); n != 0 {
		t.Errorf("%d memories are left", n)
	}
	r.kill()
	if where := holdsAny(filepath.Join(r.home(), ".rift"), body); where != "" {
		t.Errorf("still on the disk: %s", where)
	}
}

// project is one repository checked out on r.
func (a *envAccount) project(r *riftd) memoryRun {
	a.t.Helper()
	return memoryRunOf(a.t, r, "https://example.com/acme/app.git")
}

const appScope = "repo:example.com/acme/app#"

func (a *envAccount) remembers(r *riftd) string { return a.knows(r, appScope) }

// knows are the titles a device has in a scope.
func (a *envAccount) knows(r *riftd, scope string) string {
	a.t.Helper()
	var ms []protocol.Memory
	if code := r.do("GET", "/v1/memories?scope="+url.QueryEscape(scope), nil, &ms); code != 200 {
		a.t.Fatalf("list memories = %d", code)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Title)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (a *envAccount) shareMemory(on *riftd, devices ...*riftd) protocol.SetMemoryDevicesResponse {
	a.t.Helper()
	return a.shareScope(on, appScope, devices...)
}

func (a *envAccount) shareScope(on *riftd, scope string, devices ...*riftd) protocol.SetMemoryDevicesResponse {
	a.t.Helper()
	req := protocol.SetMemoryDevicesRequest{Scope: scope}
	for _, d := range devices {
		req.DeviceIDs = append(req.DeviceIDs, a.id[d])
	}
	for _, id := range a.id {
		if !slices.Contains(req.DeviceIDs, id) {
			req.TakeOff = append(req.TakeOff, id)
		}
	}
	var resp protocol.SetMemoryDevicesResponse
	if code, body := on.doRaw("PUT", "/v1/memory-scopes", req, &resp); code != 200 {
		a.t.Fatalf("share memories = %d %s", code, body)
	}
	return resp
}

// why is what the settings on a device say of another for a scope; its state where nothing keeps it from the memories.
func (a *envAccount) why(on, of *riftd, scope string) string {
	var scopes []protocol.MemoryScopeView
	on.do("GET", "/v1/memory-scopes", nil, &scopes)
	for _, v := range scopes {
		if v.Scope != scope {
			continue
		}
		for _, d := range append(slices.Clone(v.Devices), v.Elsewhere...) {
			if d.DeviceID == a.id[of] && d.Why != "" {
				return string(d.Why)
			} else if d.DeviceID == a.id[of] {
				return string(d.State)
			}
		}
	}
	return ""
}

// begin has the user let the memories of projects be shared.
func (a *envAccount) begin(r *riftd) {
	a.t.Helper()
	if code := r.do("POST", "/v1/memory-plan", struct{}{}, nil); code != 200 {
		a.t.Fatalf("begin = %d", code)
	}
}

func (r *riftd) note(scope, title string) {
	r.t.Helper()
	if code, body := r.doRaw("POST", "/v1/memories", protocol.SaveMemoryRequest{Scope: scope, Title: title, Body: "body-of-" + title}, nil); code != 200 {
		r.t.Fatalf("save %s = %d %s", title, code, body)
	}
}

// TestMemoriesFollowTheirProjects: agents on the devices that have a project know the same things without anyone picking
// a device, the others nothing, and neither rift-server's files nor a log ever hold any of it.
func TestMemoriesFollowTheirProjects(t *testing.T) {
	a := newEnvAccount(t)
	defer func() {
		if t.Failed() {
			for i, l := range a.logs {
				t.Logf("device %d:\n%s", i, l.String())
			}
		}
	}()
	desk, box := a.project(a.desk), a.project(a.box)
	save := func(m memoryRun, title string) string {
		t.Helper()
		said, _ := m.call("save_memory", `{"scope":"project","title":"`+title+`","summary":"","body":"body-of-`+title+`"}`)
		id := memoryID.FindString(said)
		if id == "" {
			t.Fatalf("saving: %s", said)
		}
		return id
	}
	first := save(desk, "fact-one")
	// Nothing goes anywhere before the user has seen where to, and said so on one of the devices.
	var plan protocol.MemoryPlan
	eventually(t, "desk tells where it would go", func() bool {
		plan = protocol.MemoryPlan{}
		a.desk.do("GET", "/v1/memory-plan", nil, &plan)
		return !plan.Begun && len(plan.Projects) == 1 && plan.Projects[0].Name == "proj" && slices.ContainsFunc(plan.Projects[0].Devices, func(d protocol.MemoryPlanDevice) bool { return d.DeviceID == a.id[a.box] && d.Why == "" }) &&
			slices.ContainsFunc(plan.Projects[0].Devices, func(d protocol.MemoryPlanDevice) bool {
				return d.DeviceID == a.id[a.rack] && d.Why == protocol.MemoryNoProject
			})
	})
	// Nor by starting again, by a device that gets the project, or by the project going to a boss and back.
	a.desk.kill()
	a.desk.start()
	late := a.project(a.rack)
	var ps []protocol.Project
	a.desk.do("GET", "/v1/projects", nil, &ps)
	for _, list := range [][]string{{ps[0].Path}, {}} {
		if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &list}, nil); code != 200 {
			t.Fatalf("give the project = %d", code)
		}
		time.Sleep(700 * time.Millisecond)
	}
	a.box.kill()
	a.box.start()
	a.sees(a.desk, a.box)
	a.sees(a.box, a.desk)
	a.sees(a.desk, a.rack)
	time.Sleep(time.Second)
	if got := a.remembers(a.box) + a.remembers(a.rack); got != "" {
		t.Fatalf("box or rack knows %q before the user said so", got)
	}
	if code := a.rack.do("DELETE", "/v1/workdirs", protocol.WorkdirRequest{Path: late.proj}, nil); code != 200 {
		t.Fatalf("take the project off rack = %d", code)
	}
	if code := a.box.do("POST", "/v1/devices/"+a.id[a.desk]+"/v1/memory-plan", struct{}{}, nil); code/100 == 2 {
		t.Error("it can be begun from afar")
	}
	if code := a.box.do("POST", "/v1/memory-plan", struct{}{}, &plan); code != 200 || !plan.Begun {
		t.Fatalf("begin = %d %+v", code, plan)
	}
	eventually(t, "box knows what desk does", func() bool { return a.remembers(a.box) == "fact-one" })
	if said, _ := box.call("read_memory", `{"id":"`+first+`"}`); !strings.Contains(said, "body-of-fact-one") {
		t.Errorf("an agent on box reads %s", said)
	}
	save(box, "fact-two")
	eventually(t, "desk knows what box learned", func() bool { return a.remembers(a.desk) == "fact-one fact-two" })
	eventually(t, "desk shows box as up to date and why rack has none", func() bool {
		return a.why(a.desk, a.box, appScope) == "synced" && a.why(a.desk, a.rack, appScope) == "no_project"
	})
	if got := a.remembers(a.rack); got != "" {
		t.Errorf("rack has no such project and knows %q", got)
	}
	// What the devices tell each other is not for anyone on this one's socket.
	if code := a.desk.do("POST", "/v1/memory-places", protocol.MemoryPlaces{}, nil); code != 404 && code != 405 {
		t.Errorf("the local socket serves it: %d", code)
	}

	// desk is off while box forgets one, and rack, which has the project by now, carries it on.
	if code := a.rack.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: late.proj}, nil); code != 200 {
		t.Fatalf("put the project on rack = %d", code)
	}
	eventually(t, "rack gets them with the project", func() bool { return a.remembers(a.rack) == "fact-one fact-two" })
	a.desk.kill()
	if said, _ := box.call("delete_memory", `{"id":"`+first+`"}`); !strings.Contains(said, "已删除") {
		t.Fatalf("deleting: %s", said)
	}
	eventually(t, "rack forgot it", func() bool { return a.remembers(a.rack) == "fact-two" })
	a.box.kill()
	a.desk.start()
	a.sees(a.desk, a.rack)
	eventually(t, "desk forgot it", func() bool { return a.remembers(a.desk) == "fact-two" })

	// box learned something nobody else knows; taken off, it hands that over, keeps nothing, and is not put back.
	a.box.start()
	for _, o := range []*riftd{a.desk, a.rack} {
		o.kill()
	}
	save(box, "fact-three")
	a.desk.start()
	a.rack.start()
	a.sees(a.desk, a.rack)
	a.shareMemory(a.desk, a.desk, a.rack)
	eventually(t, "desk has what only box knew", func() bool { return a.remembers(a.desk) == "fact-three fact-two" })
	eventually(t, "box dropped them", func() bool { return a.remembers(a.box) == "" })
	a.box.kill()
	a.box.start()
	a.sees(a.box, a.desk)
	a.desk.note(appScope, "fact-four")
	eventually(t, "rack has the next one", func() bool { return a.remembers(a.rack) == "fact-four fact-three fact-two" })
	if got := a.remembers(a.box); got != "" || a.why(a.desk, a.box, appScope) != "off" {
		t.Errorf("box was put back: %q, %s", got, a.why(a.desk, a.box, appScope))
	}

	// The project goes to a boss that may only use desk, and then to nobody.
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Devices: &[]string{a.id[a.desk]}}, nil); code != 200 {
		t.Fatalf("limit the boss = %d", code)
	}
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{ps[0].Path}}, nil); code != 200 {
		t.Fatalf("give the project = %d", code)
	}
	eventually(t, "rack is out", func() bool { return a.why(a.desk, a.rack, appScope) == "not_allowed" })
	a.desk.note(appScope, "kept-to-desk")
	time.Sleep(time.Second)
	if got := a.remembers(a.rack); got != "fact-four fact-three fact-two" {
		t.Errorf("rack knows %q", got)
	}
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{}}, nil); code != 200 {
		t.Fatalf("take the project back = %d", code)
	}
	time.Sleep(2 * time.Second)
	if got := a.remembers(a.rack); got != "fact-four fact-three fact-two" {
		t.Errorf("rack was not made to wait: %q", got)
	}
	a.shareMemory(a.desk, a.desk, a.rack)
	eventually(t, "rack has it once the user said so", func() bool { return a.remembers(a.rack) == "fact-four fact-three fact-two kept-to-desk" })

	// Logging out stops the sharing and keeps what is here.
	if code := a.desk.do("POST", "/v1/logout", nil, nil); code/100 != 2 {
		t.Fatalf("logout = %d", code)
	}
	if got := a.remembers(a.desk); got != "fact-four fact-three fact-two kept-to-desk" {
		t.Errorf("after logging out desk knows %q", got)
	}
	if where := holdsAny(a.serverData, "body-of-", "fact-", "acme/app"); where != "" {
		t.Errorf("rift-server's files hold a memory: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if s := l.String(); strings.Contains(s, "body-of-") || strings.Contains(s, "fact-") || strings.Contains(s, "acme/app") {
			t.Errorf("a log holds a memory:\n%s", s)
		}
	}
}

// TestABossLooksWhereTheProjectIs: the boss on desk finds and reads what box remembers of a project that only box has,
// and none of it stays on desk but in the conversation of its agent.
func TestABossLooksWhereTheProjectIs(t *testing.T) {
	a := newEnvAccount(t)
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	a.box.kept("webshop", "https://code.example.com/acme/webshop.git", true)
	const scope = "repo:code.example.com/acme/webshop#"
	a.box.note(scope, "look-at-the-logs")
	a.begin(a.desk)
	turns := 0
	ask := func(tool, input string) string {
		a.desk.say(boss.ID, "[[rift "+tool+" "+input+"]]")
		turns++
		return lastOf(a.desk.answered(boss.ID, turns), protocol.EventAssistantText).Text
	}
	said := ""
	eventually(t, "it finds it", func() bool {
		said = ask("search_memory", `{"query":"logs"}`)
		return strings.Contains(said, "look-at-the-logs")
	})
	id := memoryID.FindString(said)
	if said = ask("read_memory", `{"id":"`+id+`"}`); !strings.Contains(said, "body-of-look-at-the-logs") || !strings.Contains(said, "webshop") {
		t.Errorf("it reads %s", said)
	}
	if got := a.knows(a.desk, scope); got != "" {
		t.Errorf("desk has %q now", got)
	}
	for _, ev := range a.desk.events(boss.ID) {
		if ev.Type == protocol.EventToolResult && strings.Contains(ev.Text, "body-of-") {
			t.Errorf("the record of the conversation holds it: %+v", ev)
		}
	}
	// What it notes itself gets to where the project is.
	if said = ask("save_memory", `{"scope":"project","project":"webshop","title":"from-the-boss","summary":"","body":"x"}`); !strings.Contains(said, "已记住") {
		t.Fatalf("saving: %s", said)
	}
	eventually(t, "box has it", func() bool { return a.knows(a.box, scope) == "from-the-boss look-at-the-logs" })
	a.box.kill()
	eventually(t, "it says that box is off", func() bool {
		said = ask("search_memory", `{"query":"logs"}`)
		return strings.Contains(said, "「box」离线") && !strings.Contains(said, "look-at-the-logs")
	})
}
