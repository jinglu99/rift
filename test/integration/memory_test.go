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
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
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
	m := newMemoryRun(a.t, r)
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://example.com/acme/app.git"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = m.proj
		if out, err := cmd.CombinedOutput(); err != nil {
			a.t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return m
}

const appScope = "repo:example.com/acme/app#"

func (a *envAccount) remembers(r *riftd) string {
	a.t.Helper()
	var ms []protocol.Memory
	if code := r.do("GET", "/v1/memories?scope="+url.QueryEscape(appScope), nil, &ms); code != 200 {
		a.t.Fatalf("list memories = %d", code)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Title)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (a *envAccount) shareMemory(on *riftd, merge bool, devices ...*riftd) protocol.SetMemoryDevicesResponse {
	a.t.Helper()
	req := protocol.SetMemoryDevicesRequest{Scope: appScope, Merge: merge}
	for _, d := range devices {
		req.DeviceIDs = append(req.DeviceIDs, a.id[d])
	}
	var resp protocol.SetMemoryDevicesResponse
	if code, body := on.doRaw("PUT", "/v1/memory-scopes", req, &resp); code != 200 {
		a.t.Fatalf("share memories = %d %s", code, body)
	}
	return resp
}

// TestMemoriesFollowTheirDevices: agents on the devices the user picked know the same things, the others nothing, and
// neither rift-server's files nor a log ever hold any of it.
func TestMemoriesFollowTheirDevices(t *testing.T) {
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
	time.Sleep(time.Second)
	if got := a.remembers(a.box); got != "" {
		t.Fatalf("box knows %q before it was picked", got)
	}
	a.shareMemory(a.desk, false, a.desk, a.box)
	eventually(t, "box knows what desk does", func() bool { return a.remembers(a.box) == "fact-one" })
	if said, _ := box.call("read_memory", `{"id":"`+first+`"}`); !strings.Contains(said, "body-of-fact-one") {
		t.Errorf("an agent on box reads %s", said)
	}
	save(box, "fact-two")
	eventually(t, "desk knows what box learned", func() bool { return a.remembers(a.desk) == "fact-one fact-two" })
	var scopes []protocol.MemoryScopeView
	eventually(t, "desk shows box as up to date", func() bool {
		a.desk.do("GET", "/v1/memory-scopes", nil, &scopes)
		i := slices.IndexFunc(scopes, func(v protocol.MemoryScopeView) bool { return v.Scope == appScope })
		return i >= 0 && scopes[i].Name == "proj" && scopes[i].Count == 2 && len(scopes[i].Devices) == 2 && scopes[i].Devices[1].State == protocol.MemoryDeviceSynced
	})

	// desk is off while box forgets one, and rack, which has no such project, carries it on.
	a.shareMemory(a.desk, false, a.desk, a.box, a.rack)
	eventually(t, "rack keeps them too", func() bool { return a.remembers(a.rack) == "fact-one fact-two" })
	a.desk.kill()
	if said, _ := box.call("delete_memory", `{"id":"`+first+`"}`); !strings.Contains(said, "已删除") {
		t.Fatalf("deleting: %s", said)
	}
	eventually(t, "rack forgot it", func() bool { return a.remembers(a.rack) == "fact-two" })
	a.box.kill()
	a.desk.start()
	a.sees(a.desk, a.rack)
	eventually(t, "desk forgot it", func() bool { return a.remembers(a.desk) == "fact-two" })

	// box learned something nobody else knows; taken off, it hands that over and keeps nothing.
	a.box.start()
	for _, o := range []*riftd{a.desk, a.rack} {
		o.kill()
	}
	save(box, "fact-three")
	a.desk.start()
	a.shareMemory(a.desk, false, a.desk)
	eventually(t, "desk has what only box knew", func() bool { return a.remembers(a.desk) == "fact-three fact-two" })
	eventually(t, "box dropped them", func() bool { return a.remembers(a.box) == "" })

	// Logging out stops the sharing and keeps what is here.
	if code := a.desk.do("POST", "/v1/logout", nil, nil); code/100 != 2 {
		t.Fatalf("logout = %d", code)
	}
	if got := a.remembers(a.desk); got != "fact-three fact-two" {
		t.Errorf("after logging out desk knows %q", got)
	}
	if where := holdsAny(a.serverData, "body-of-", "fact-"); where != "" {
		t.Errorf("rift-server's files hold a memory: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if s := l.String(); strings.Contains(s, "body-of-") || strings.Contains(s, "fact-") {
			t.Errorf("a log holds a memory:\n%s", s)
		}
	}
}
