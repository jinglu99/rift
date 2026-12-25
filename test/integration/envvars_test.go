package integration

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"rift/internal/protocol"
)

// envHeldBy is the value r's riftd keeps for the variable called name, read from its file; "" when it keeps none.
func envHeldBy(r *riftd, name string) string {
	b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "env-vars.json"))
	if err != nil {
		return ""
	}
	var f struct {
		Vars map[string]struct{ Name, Value string } `json:"vars"`
	}
	if json.Unmarshal(b, &f) != nil {
		return ""
	}
	for _, v := range f.Vars {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}

// envAccount is three computers of one account that see each other, and what their server keeps and logs.
type envAccount struct {
	t          *testing.T
	desk       *riftd
	box        *riftd
	rack       *riftd
	id         map[*riftd]string
	base       string
	serverData string
	serverLog  *lockedBuffer
	logs       []*lockedBuffer
}

func newEnvAccount(t *testing.T) *envAccount {
	b := buildRiftd(t, "rifttest")
	base, data, log := startRelayOnlyServerDir(t)
	a := &envAccount{t: t, id: map[*riftd]string{}, base: base, serverData: data, serverLog: log}
	start := func(name string) *riftd {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		buf := &lockedBuffer{}
		a.logs = append(a.logs, buf)
		r.stderr = buf
		r.start()
		login(t, r, base)
		var info protocol.Info
		r.do("GET", "/v1/info", nil, &info)
		a.id[r] = info.DeviceID
		return r
	}
	a.desk, a.box, a.rack = start("desk"), start("box"), start("rack")
	for _, r := range []*riftd{a.desk, a.box, a.rack} {
		for _, o := range []*riftd{a.desk, a.box, a.rack} {
			if r != o {
				a.sees(r, o)
			}
		}
	}
	return a
}

func (a *envAccount) sees(r, o *riftd) {
	a.t.Helper()
	eventually(a.t, "a device sees another", func() bool {
		var list []protocol.Device
		r.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, a.id[o])
		return ok && d.Online
	})
}

func (a *envAccount) list(r *riftd) []protocol.EnvVarView {
	a.t.Helper()
	var l protocol.EnvVarsView
	if code := r.do("GET", "/v1/env-vars", nil, &l); code != 200 {
		a.t.Fatalf("list = %d", code)
	}
	return l.Vars
}

func (a *envAccount) pick(on *riftd, devices ...*riftd) {
	a.t.Helper()
	v := a.list(on)[0].Var
	req := protocol.SaveEnvVarRequest{Name: v.Name, Note: v.Note, Revision: v.Revision}
	for _, d := range devices {
		req.DeviceIDs = append(req.DeviceIDs, a.id[d])
	}
	if code, body := on.doRaw("PUT", "/v1/env-vars/"+v.ID, req, nil); code != 200 {
		a.t.Fatalf("pick devices = %d %s", code, body)
	}
}

// TestEnvVarsFollowTheirDevices: a value is on the devices the user picked and on no others, whatever order they come and
// go in, and never in rift-server's files or anyone's log (decision 0180).
func TestEnvVarsFollowTheirDevices(t *testing.T) {
	a := newEnvAccount(t)
	const first, second = "acme-first-value", "acme-second-value"
	var made protocol.EnvVarView
	if code, body := a.desk.doRaw("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "ACME_APP_KEY", Note: "查数用", Value: first}, &made); code != 200 || strings.Contains(body, first) {
		t.Fatalf("create = %d %s", code, body)
	}
	if !slices.Equal(made.Var.DeviceIDs, []string{a.id[a.desk]}) {
		t.Fatalf("a new variable starts on %v", made.Var.DeviceIDs)
	}
	time.Sleep(time.Second)
	if envHeldBy(a.box, "ACME_APP_KEY") != "" || envHeldBy(a.rack, "ACME_APP_KEY") != "" {
		t.Fatal("the value left the only device picked")
	}
	if vs := a.list(a.box); len(vs) != 1 || vs[0].HasValue {
		t.Fatalf("box sees %+v", vs)
	}

	a.pick(a.desk, a.desk, a.box)
	eventually(t, "box holds the value", func() bool { return envHeldBy(a.box, "ACME_APP_KEY") == first })
	eventually(t, "desk shows box as ready", func() bool {
		ds := a.list(a.desk)[0].Devices
		return len(ds) == 2 && ds[0].State == protocol.EnvVarReady && ds[1].State == protocol.EnvVarReady
	})

	// rack is picked and dropped again while it is off: it never gets the value.
	a.rack.kill()
	a.pick(a.desk, a.desk, a.box, a.rack)
	a.pick(a.desk, a.desk, a.box)
	a.rack.start()
	a.sees(a.desk, a.rack)
	time.Sleep(time.Second)
	if envHeldBy(a.rack, "ACME_APP_KEY") != "" {
		t.Fatal("rack received a value it is no longer picked for")
	}

	// box types a new value; desk receives it, then takes itself off once box has everything.
	v := a.list(a.box)[0].Var
	if code, body := a.box.doRaw("PUT", "/v1/env-vars/"+v.ID, protocol.SaveEnvVarRequest{Name: v.Name, Note: v.Note, Value: second, DeviceIDs: v.DeviceIDs, Revision: v.Revision}, nil); code != 200 {
		t.Fatalf("box edits = %d %s", code, body)
	}
	eventually(t, "desk holds the new value", func() bool { return envHeldBy(a.desk, "ACME_APP_KEY") == second })
	a.pick(a.desk, a.box)
	eventually(t, "desk dropped it", func() bool { return envHeldBy(a.desk, "ACME_APP_KEY") == "" })
	if envHeldBy(a.box, "ACME_APP_KEY") != second {
		t.Fatal("box lost the last copy")
	}

	// Logging out drops it.
	if code := a.box.do("POST", "/v1/logout", nil, nil); code/100 != 2 {
		t.Fatalf("logout = %d", code)
	}
	eventually(t, "box dropped it on logout", func() bool { return envHeldBy(a.box, "ACME_APP_KEY") == "" })

	if where := holdsAny(a.serverData, first, second); where != "" {
		t.Errorf("rift-server's files hold a value: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if s := l.String(); strings.Contains(s, first) || strings.Contains(s, second) {
			t.Errorf("a log holds a value:\n%s", s)
		}
	}
}

// TestServerCannotSendAValueElsewhere: a server that adds a device to a variable's list gets nothing sent there.
func TestServerCannotSendAValueElsewhere(t *testing.T) {
	a := newEnvAccount(t)
	if code := a.desk.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "TOKEN", Value: "stay-on-desk"}, nil); code != 200 {
		t.Fatalf("create = %d", code)
	}
	files, _ := filepath.Glob(filepath.Join(a.serverData, "*.db"))
	if len(files) != 1 {
		t.Fatalf("server databases = %v", files)
	}
	db, err := sql.Open("sqlite", "file:"+files[0]+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ids, _ := json.Marshal([]string{a.id[a.desk], a.id[a.rack]})
	for _, bump := range []int{0, 1} {
		res, err := db.Exec(`UPDATE account_env_vars SET device_ids_json = ?, revision = revision + ?`, string(ids), bump)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("changed %d rows", n)
		}
		time.Sleep(1500 * time.Millisecond)
		if got := envHeldBy(a.rack, "TOKEN"); got != "" {
			t.Fatalf("rack holds %q on the server's word (revision +%d)", got, bump)
		}
		// Rack turning the value down is no comfort: a machine the server made up would not. Every try that does not end in
		// rack's file ends in desk's log.
		if l := a.logs[0].String(); strings.Contains(l, "did not reach "+a.id[a.rack]) {
			t.Fatalf("desk sent rack the value on the server's word (revision +%d):\n%s", bump, l)
		}
	}
	if envHeldBy(a.desk, "TOKEN") != "stay-on-desk" {
		t.Error("desk lost its value")
	}
}

// TestRiftEnvEndToEnd: an approved command gets the value and nothing the task leaves behind has it, nor the task's token.
func TestRiftEnvEndToEnd(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base, _, _ := startRelayOnlyServerDir(t)
	r := prepareRiftd(t, b, []string{"--name", "desk"})
	log := &lockedBuffer{}
	r.stderr = log
	r.start()
	login(t, r, base)
	const value = "acme-end-to-end-value"
	if code := r.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "ACME_APP_KEY", Note: "查数用", Value: value}, nil); code != 200 {
		t.Fatalf("create = %d", code)
	}
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir = %d", code)
	}
	var task protocol.Task
	n := 0
	run := func(cmd string) {
		t.Helper()
		n++
		text, id := "[[run "+cmd+"]]", "env"+string(rune('a'+n))
		if task.ID == "" {
			if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: text, ClientMsgID: id}, &task); code/100 != 2 {
				t.Fatalf("create task = %d", code)
			}
			return
		}
		if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: id}, nil); code/100 != 2 {
			t.Fatalf("send = %d", code)
		}
	}
	last := func(typ protocol.EventType) protocol.Event {
		t.Helper()
		evs := r.events(task.ID)
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Type == typ {
				return evs[i]
			}
		}
		t.Fatalf("no %s", typ)
		return protocol.Event{}
	}
	allow := func() string {
		t.Helper()
		r.wait(task.ID, protocol.TaskWaiting)
		req := last(protocol.EventPermissionRequest)
		if code := r.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
			t.Fatalf("allow = %d", code)
		}
		r.wait(task.ID, protocol.TaskIdle)
		return last(protocol.EventToolResult).Text
	}

	// From inside a script nobody was asked about the variable, so there is no value.
	if err := os.WriteFile(filepath.Join(proj, "sly.sh"), []byte("rift-env ACME_APP_KEY -- sh -c 'echo got $ACME_APP_KEY'"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("sh sly.sh")
	if out := allow(); strings.Contains(out, "got") || !strings.Contains(out, "还没有批准") {
		t.Fatalf("a script nobody approved a variable for printed %q", out)
	}

	run(`rift-env ACME_APP_KEY -- sh -c 'echo got $ACME_APP_KEY; test "$ACME_APP_KEY" = ` + "acme-end-to-end" + `-"value" && echo right'`)
	r.wait(task.ID, protocol.TaskWaiting)
	if req := last(protocol.EventPermissionRequest); len(req.EnvVars) != 1 || req.EnvVars[0].Name != "ACME_APP_KEY" || req.EnvVars[0].Note != "查数用" {
		t.Fatalf("the request shows %+v", req.EnvVars)
	}
	if out := allow(); out != "got [ACME_APP_KEY]\nright\n" {
		t.Fatalf("the command printed %q", out)
	}
	// The agent moves a credential already on this machine into Rift without printing it.
	const found = "found-on-this-machine"
	if err := os.WriteFile(filepath.Join(proj, "old.conf"), []byte(found+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("cat old.conf | rift-env --set MOVED --note moved")
	r.wait(task.ID, protocol.TaskWaiting)
	if req := last(protocol.EventPermissionRequest); len(req.EnvSaves) != 1 || req.EnvSaves[0].Name != "MOVED" {
		t.Fatalf("the request shows %+v", req)
	}
	if out := allow(); !strings.Contains(out, "已保存 MOVED") || strings.Contains(out, found) || envHeldBy(r, "MOVED") != found {
		t.Fatalf("moving it printed %q, held %q", out, envHeldBy(r, "MOVED"))
	}
	run("env; rift-env --list")
	out := allow()
	if !strings.Contains(out, "RIFT_TASK_FILE=") || strings.Contains(out, value) || !strings.Contains(out, "ACME_APP_KEY\t可以使用") {
		t.Errorf("the agent's environment = %q", out)
	}
	conf, err := os.ReadFile(filepath.Join(r.home(), ".rift", "agent-tools", task.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(string(conf), `"RIFT_AGENT_TOKEN":"`)
	token, _, _ = strings.Cut(token, `"`)
	if len(token) < 32 || strings.Contains(out, token) {
		t.Errorf("the task's token is in the agent's environment")
	}
	r.kill()
	for _, f := range []string{"riftd.db", "riftd.db-wal"} {
		if b, _ := os.ReadFile(filepath.Join(r.home(), ".rift", f)); strings.Contains(string(b), value) || strings.Contains(string(b), token) || strings.Contains(string(b), found) {
			t.Errorf("%s holds the value or the token", f)
		}
	}
	if s := log.String(); strings.Contains(s, value) || strings.Contains(s, token) {
		t.Errorf("riftd's log holds the value or the token:\n%s", s)
	}
}

// TestVariableAddedMidTask: a running task can use a variable added after it began, and a resumed one asks anew.
func TestVariableAddedMidTask(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base, _, _ := startRelayOnlyServerDir(t)
	r := prepareRiftd(t, b, []string{"--name", "desk"})
	r.start()
	login(t, r, base)
	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil)
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "mid1"}, &task); code/100 != 2 {
		t.Fatalf("create task = %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if code := r.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "LATE", Value: "added-later"}, nil); code != 200 {
		t.Fatalf("create = %d", code)
	}
	use := func(id string) {
		t.Helper()
		if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: `[[run rift-env LATE -- sh -c 'test -n "$LATE" && echo has it']]`, ClientMsgID: id}, nil); code/100 != 2 {
			t.Fatalf("send = %d", code)
		}
		r.wait(task.ID, protocol.TaskWaiting)
		evs := r.events(task.ID)
		req := evs[slices.IndexFunc(evs, func(e protocol.Event) bool { return e.Type == protocol.EventPermissionRequest })]
		for _, e := range evs {
			if e.Type == protocol.EventPermissionRequest {
				req = e
			}
		}
		if len(req.EnvVars) != 1 || !req.EnvVars[0].HasValue {
			t.Fatalf("the request shows %+v", req.EnvVars)
		}
		r.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil)
		r.wait(task.ID, protocol.TaskIdle)
		for _, e := range r.events(task.ID) {
			if e.Type == protocol.EventToolResult {
				evs = append(evs, e)
			}
		}
		if out := evs[len(evs)-1].Text; out != "has it\n" {
			t.Fatalf("the command printed %q", out)
		}
	}
	use("mid2")
	r.kill()
	r.start()
	eventually(t, "logged in again", func() bool {
		var l protocol.EnvVarsView
		return r.do("GET", "/v1/env-vars", nil, &l) == 200 && len(l.Vars) == 1
	})
	use("mid3")
}

// TestValueComesBackAfterLoggingInAgain: logging out drops the values here; the same account on the same device is the same
// device (decision 0159), still picked, so another device sends them again.
func TestValueComesBackAfterLoggingInAgain(t *testing.T) {
	a := newEnvAccount(t)
	const value = "comes-back-value"
	if code := a.desk.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "TOKEN", Value: value}, nil); code != 200 {
		t.Fatalf("create = %d", code)
	}
	a.pick(a.desk, a.desk, a.box)
	eventually(t, "box holds the value", func() bool { return envHeldBy(a.box, "TOKEN") == value })
	if code := a.box.do("POST", "/v1/logout", nil, nil); code/100 != 2 {
		t.Fatalf("logout = %d", code)
	}
	eventually(t, "box dropped it", func() bool { return envHeldBy(a.box, "TOKEN") == "" })
	login(t, a.box, a.base)
	var info protocol.Info
	a.box.do("GET", "/v1/info", nil, &info)
	if info.DeviceID != a.id[a.box] {
		t.Fatalf("box came back as %s, was %s", info.DeviceID, a.id[a.box])
	}
	eventually(t, "box holds the value again", func() bool { return envHeldBy(a.box, "TOKEN") == value })
}

// TestCodesMatchOnBothDevices: the code desk shows for box is the one box tells of itself, also without a riftd running.
func TestCodesMatchOnBothDevices(t *testing.T) {
	a := newEnvAccount(t)
	var l protocol.EnvVarsView
	if code := a.desk.do("GET", "/v1/env-vars", nil, &l); code != 200 {
		t.Fatalf("list = %d", code)
	}
	cmd := exec.Command(a.box.bin, "code")
	cmd.Env = a.box.env
	out, err := cmd.Output()
	if got := strings.TrimSpace(string(out)); err != nil || got == "" || got != l.Codes[a.id[a.box]] {
		t.Errorf("box says %q (%v), desk shows %q", got, err, l.Codes[a.id[a.box]])
	}
	if l.Codes[a.id[a.desk]] == "" || l.Codes[a.id[a.desk]] == l.Codes[a.id[a.box]] {
		t.Errorf("codes = %v", l.Codes)
	}
}

// TestPlainVariables: a plain variable reaches every computer without being picked, agents start with it, and the server
// keeps nothing of its value.
func TestPlainVariables(t *testing.T) {
	a := newEnvAccount(t)
	const first, second = "db-one.test.example.com", "db-two.test.example.com"
	a.rack.kill()
	var made protocol.EnvVarView
	if code, body := a.desk.doRaw("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "DB_HOST", Note: "测试库", Kind: protocol.EnvVarPlain, Value: first}, &made); code != 200 || made.Value != first {
		t.Fatalf("create = %d %s", code, body)
	}
	eventually(t, "box holds it", func() bool { return envHeldBy(a.box, "DB_HOST") == first })
	a.rack.start()
	eventually(t, "rack holds it once it is back", func() bool { return envHeldBy(a.rack, "DB_HOST") == first })

	v := a.list(a.box)[0]
	if v.Value != first || v.Var.Kind != protocol.EnvVarPlain || len(v.Var.DeviceIDs) != 0 {
		t.Fatalf("box shows %+v", v)
	}
	if code, body := a.box.doRaw("PUT", "/v1/env-vars/"+v.Var.ID, protocol.SaveEnvVarRequest{Name: "DB_HOST", Kind: protocol.EnvVarPlain, Value: second, Revision: v.Var.Revision}, nil); code != 200 {
		t.Fatalf("box edits = %d %s", code, body)
	}
	eventually(t, "both others hold the new value", func() bool { return envHeldBy(a.desk, "DB_HOST") == second && envHeldBy(a.rack, "DB_HOST") == second })

	proj := filepath.Join(a.rack.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	a.rack.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil)
	var task protocol.Task
	if code := a.rack.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "[[env:DB_HOST]]", ClientMsgID: "plain1"}, &task); code/100 != 2 {
		t.Fatalf("create task = %d", code)
	}
	a.rack.wait(task.ID, protocol.TaskIdle)
	if !slices.ContainsFunc(a.rack.events(task.ID), func(e protocol.Event) bool { return strings.Contains(e.Text, "DB_HOST="+second) }) {
		t.Errorf("the agent on rack does not see it: %+v", a.rack.events(task.ID))
	}

	v = a.list(a.desk)[0]
	if code := a.desk.do("DELETE", fmt.Sprintf("/v1/env-vars/%s?revision=%d", v.Var.ID, v.Var.Revision), nil, nil); code/100 != 2 {
		t.Fatalf("delete = %d", code)
	}
	eventually(t, "gone everywhere", func() bool {
		return envHeldBy(a.desk, "DB_HOST") == "" && envHeldBy(a.box, "DB_HOST") == "" && envHeldBy(a.rack, "DB_HOST") == ""
	})
	if where := holdsAny(a.serverData, first, second); where != "" {
		t.Errorf("rift-server's files hold a value: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if s := l.String(); strings.Contains(s, first) || strings.Contains(s, second) {
			t.Errorf("a log holds a value:\n%s", s)
		}
	}
}

// TestSecretCannotBeReadByMakingItPlain: agents reach the local socket too, and it must not turn a secret into something
// they can read.
func TestSecretCannotBeReadByMakingItPlain(t *testing.T) {
	a := newEnvAccount(t)
	const secret = "stays-a-secret-1"
	var made protocol.EnvVarView
	if code := a.desk.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "TOKEN", Value: secret}, &made); code != 200 {
		t.Fatalf("create = %d", code)
	}
	req := protocol.SaveEnvVarRequest{Name: "TOKEN", Kind: protocol.EnvVarPlain, Revision: made.Var.Revision, DeviceIDs: made.Var.DeviceIDs, PlainOK: true}
	for _, c := range [][2]string{{"PUT", ""}, {"POST", "/replace"}} {
		if code, body := a.desk.doRaw(c[0], "/v1/env-vars/"+made.Var.ID+c[1], req, nil); code != 400 || strings.Contains(body, secret) {
			t.Errorf("%s%s = %d %s", c[0], c[1], code, body)
		}
	}
	if _, body := a.desk.doRaw("GET", "/v1/env-vars", nil, nil); strings.Contains(body, secret) || !strings.Contains(body, "TOKEN") {
		t.Errorf("the list = %s", body)
	}
	if envHeldBy(a.desk, "TOKEN") != secret || envHeldBy(a.box, "TOKEN") != "" {
		t.Error("the secret moved")
	}
	// Its value under another name is asked about, and nothing is kept of it.
	var refused protocol.ErrorResponse
	if code := a.desk.do("POST", "/v1/env-vars", protocol.SaveEnvVarRequest{Name: "COPY", Kind: protocol.EnvVarPlain, Value: secret}, &refused); code != 409 || refused.Code != protocol.ErrorLooksSecret {
		t.Errorf("a copy = %d %+v", code, refused)
	}
	if len(a.list(a.desk)) != 1 {
		t.Error("the copy was kept")
	}
}
