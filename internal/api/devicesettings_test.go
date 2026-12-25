package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/devicesettings"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

type fakeSettings struct {
	cur  protocol.DeviceSettings
	sets int
}

func (f *fakeSettings) Get() protocol.DeviceSettings { return f.cur }

func (f *fakeSettings) Update(d protocol.DeviceSettings) (protocol.DeviceSettings, error) {
	f.sets++
	if _, ok := d.RelayProviders["p_bad"]; ok {
		return protocol.DeviceSettings{}, &devicesettings.ValidationError{Msg: "供应商 ID 太长"}
	}
	if d.RemoteTerminal != nil {
		f.cur.RemoteTerminal = d.RemoteTerminal
	}
	if d.RemotePorts != nil {
		f.cur.RemotePorts = d.RemotePorts
	}
	if d.HostExtensions != nil {
		f.cur.HostExtensions = d.HostExtensions
	}
	for id, on := range d.RelayProviders {
		if f.cur.RelayProviders == nil {
			f.cur.RelayProviders = map[string]bool{}
		}
		f.cur.RelayProviders[id] = on
	}
	return f.cur, nil
}

func (f *fakeSettings) DraftProxy(_ string, p protocol.ProxySetting) (protocol.ProxySetting, error) {
	if p.Mode == "bad" {
		return p, &devicesettings.ValidationError{Msg: "不认识的代理设置"}
	}
	return p, nil
}

func (f *fakeSettings) RemotePorts() bool {
	return f.cur.RemotePorts == nil || *f.cur.RemotePorts
}

func (f *fakeSettings) RemoteTerminal() bool {
	return f.cur.RemoteTerminal == nil || *f.cur.RemoteTerminal
}

var infoOnly = func(*http.Request) protocol.Info { return protocol.Info{} }

func quoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// into decodes a JSON reply into v.
func into(rec *httptest.ResponseRecorder, v any) int {
	if v != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			return -1
		}
	}
	return rec.Code
}

// The owner reads and flips this device's switches from the device itself, from another of their devices and from the
// web alike (decision 0111); a shared user never does.
func TestDeviceSettingsForTheOwnerEverywhere(t *testing.T) {
	f := &fakeSettings{}
	owner := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	web := &auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}
	amy := &auth.Principal{UserID: "u_amy", Device: "nAmy"}
	call := func(remote bool, who *auth.Principal, method, body string) *httptest.ResponseRecorder {
		h := Handler(infoOnly, Services{Remote: remote, DeviceSettings: f})
		req := httptest.NewRequest(method, "/v1/device-settings", strings.NewReader(body))
		if who != nil {
			req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
		} else {
			h = auth.Local(h)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	var got protocol.DeviceSettings
	if rec := call(false, nil, http.MethodGet, ""); into(rec, &got) != http.StatusOK || len(got.RelayProviders) != 0 || got.RemoteTerminal != nil {
		t.Fatalf("local read = %d %s", rec.Code, rec.Body)
	}
	if rec := call(false, nil, http.MethodPut, `{"relay_providers":{"p_1":false}}`); into(rec, &got) != http.StatusOK || f.sets != 1 || got.RelayProviders["p_1"] {
		t.Fatalf("local write = %d %s sets=%d", rec.Code, rec.Body, f.sets)
	}
	for name, who := range map[string]*auth.Principal{"another device": owner, "the web": web} {
		rec := call(true, who, http.MethodGet, "")
		// Decoded first: the check must read what this reply says, not what the last one did.
		if code := into(rec, &got); code != http.StatusOK || got.RelayProviders["p_1"] {
			t.Fatalf("%s reads = %d %s", name, code, rec.Body)
		}
		if rec := call(true, who, http.MethodPut, `{"relay_providers":{"p_1":false},"remote_terminal":false}`); rec.Code != http.StatusOK {
			t.Fatalf("%s writes = %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.sets != 3 || f.RemoteTerminal() {
		t.Fatalf("sets = %d, remote terminal still %v", f.sets, f.RemoteTerminal())
	}
	if rec := call(false, nil, http.MethodGet, ""); into(rec, &got) != http.StatusOK || got.RemoteTerminal == nil || *got.RemoteTerminal {
		t.Fatalf("local read after the changes = %d %s", rec.Code, rec.Body)
	}
	// A device acting for someone under a delegation is not the owner standing at a device (decision 0072).
	delegated := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA", Delegated: true}
	for _, c := range []struct{ method, body string }{{http.MethodGet, ""}, {http.MethodPut, `{"remote_terminal":true}`}} {
		for name, who := range map[string]*auth.Principal{"shared user": amy, "delegated device": delegated} {
			if rec := call(true, who, c.method, c.body); rec.Code != http.StatusForbidden || f.sets != 3 {
				t.Fatalf("%s %s = %d %s", name, c.method, rec.Code, rec.Body)
			}
		}
	}
	// The skills and MCP switch goes through the same route.
	if rec := call(true, owner, http.MethodPut, `{"host_extensions":true}`); into(rec, &got) != http.StatusOK || got.HostExtensions == nil || !*got.HostExtensions ||
		got.RemoteTerminal == nil || *got.RemoteTerminal || f.sets != 4 {
		t.Fatalf("host extensions write = %d %s", rec.Code, rec.Body)
	}
	// What the store refuses comes back in the store's own words, and a broken body changes nothing.
	if rec := call(false, nil, http.MethodPut, `{"relay_providers":{"p_bad":false}}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "供应商 ID 太长") {
		t.Fatalf("refused write = %d %s", rec.Code, rec.Body)
	}
	if rec := call(false, nil, http.MethodPut, `{"remote_terminal":`); rec.Code != http.StatusBadRequest || f.sets != 5 {
		t.Fatalf("broken body = %d %s", rec.Code, rec.Body)
	}
}

// A device without the switches has no such route.
func TestDeviceSettingsNeedAStore(t *testing.T) {
	for _, remote := range []bool{false, true} {
		h := Handler(infoOnly, Services{Remote: remote})
		if !remote {
			h = auth.Local(h)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest(http.MethodGet, "/v1/device-settings", nil)))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("remote=%v: %d %s", remote, rec.Code, rec.Body)
		}
	}
}

// ownDevice is a device with a task store and one project, to be looked after from the owner's other devices.
type ownDevice struct {
	home string
	proj string
	tm   *tasks.Manager
	wd   *workdirs.List
	svc  Services
}

func newOwnDevice(t *testing.T) *ownDevice {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	proj := filepath.Join(home, "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(proj); err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(t.Context(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	return &ownDevice{home: home, proj: proj, tm: m, wd: wd, svc: Services{Tasks: m, Workdirs: wd, Heartbeat: 50 * time.Millisecond}}
}

// call reaches the device over its own socket (who nil) or from elsewhere, as who.
func (d *ownDevice) call(who *auth.Principal, method, path, body string) *httptest.ResponseRecorder {
	svc := d.svc
	svc.Remote = who != nil
	h := Handler(infoOnly, svc)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if who != nil {
		req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
	} else {
		h = auth.Local(h)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var (
	ownerElsewhere = &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	ownerOnTheWeb  = &auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}
)

// waitingTask starts a task in the project that waits for the owner to answer a question.
func (d *ownDevice) waitingTask(t *testing.T) protocol.Task {
	t.Helper()
	var task protocol.Task
	rec := d.call(nil, http.MethodPost, "/v1/tasks", `{"workdir":`+quoted(d.proj)+`,"agent":"claude-code","permission_mode":"ask","prompt":"[[ask]]","client_msg_id":"w1"}`)
	if into(rec, &task) != http.StatusOK {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for task.Status != protocol.TaskWaiting {
		if time.Now().After(deadline) {
			t.Fatalf("status %s", task.Status)
		}
		time.Sleep(10 * time.Millisecond)
		into(d.call(nil, http.MethodGet, "/v1/tasks/"+task.ID, ""), &task)
	}
	return task
}

func (d *ownDevice) taskStatus(t *testing.T, id string) protocol.TaskStatus {
	t.Helper()
	var task protocol.Task
	if into(d.call(nil, http.MethodGet, "/v1/tasks/"+id, ""), &task) != http.StatusOK {
		t.Fatalf("read %s: %+v", id, task)
	}
	return task.Status
}

// Removing a project and moving the chat folder are no longer only for the device itself (decision 0111): the owner
// does both from another device and from the web, a shared user does neither, and a project with a task still running
// or waiting stays on the list wherever the request comes from.
func TestOwnerLooksAfterProjectsAndChatsFromAnywhere(t *testing.T) {
	d := newOwnDevice(t)
	amy := &auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{d.proj}}
	remove := `{"path":` + quoted(d.proj) + `}`
	for name, who := range map[string]*auth.Principal{"another device": ownerElsewhere, "the web": ownerOnTheWeb} {
		var left []string
		if into(d.call(who, http.MethodDelete, "/v1/workdirs", remove), &left) != http.StatusOK || len(left) != 0 {
			t.Fatalf("%s removes the project = %v", name, left)
		}
		if _, err := os.Stat(d.proj); err != nil {
			t.Fatalf("removing deleted the folder: %v", err)
		}
		if _, err := d.wd.Add(d.proj); err != nil {
			t.Fatal(err)
		}
	}

	chats := filepath.Join(d.home, "chats")
	if err := os.Mkdir(chats, 0o700); err != nil {
		t.Fatal(err)
	}
	var root protocol.ChatRoot
	if into(d.call(ownerElsewhere, http.MethodPut, "/v1/chat-root", `{"path":`+quoted(chats)+`}`), &root) != http.StatusOK || root.Path != chats || root.Default {
		t.Fatalf("move chats from another device = %+v", root)
	}
	if into(d.call(ownerOnTheWeb, http.MethodGet, "/v1/chat-root", ""), &root) != http.StatusOK || root.Path != chats {
		t.Fatalf("the web reads the chat folder = %+v", root)
	}
	if rec := d.call(ownerOnTheWeb, http.MethodPut, "/v1/chat-root", `{"path":`+quoted(filepath.Join(d.home, "missing"))+`}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "找不到这个文件夹") {
		t.Fatalf("a folder that is not there = %d %s", rec.Code, rec.Body)
	}
	if into(d.call(nil, http.MethodGet, "/v1/chat-root", ""), &root) != http.StatusOK || root.Path != chats {
		t.Fatalf("the device itself reads the chat folder = %+v", root)
	}

	for _, c := range []struct{ method, path, body string }{
		{http.MethodDelete, "/v1/workdirs", remove},
		{http.MethodGet, "/v1/chat-root", ""},
		{http.MethodPut, "/v1/chat-root", `{"path":"/tmp"}`},
		{http.MethodGet, "/v1/worktree-root", ""},
		{http.MethodGet, "/v1/worktree-options?workdir=" + url.QueryEscape(d.proj), ""},
		{http.MethodPut, "/v1/worktree-root", `{"path":"/tmp"}`},
	} {
		if rec := d.call(amy, c.method, c.path, c.body); rec.Code != http.StatusForbidden {
			t.Fatalf("shared user %s %s = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if dirs := d.wd.All(); len(dirs) != 1 {
		t.Fatalf("a shared user changed the projects: %v", dirs)
	}

	task := d.waitingTask(t)
	for name, who := range map[string]*auth.Principal{"the device itself": nil, "another device": ownerElsewhere, "the web": ownerOnTheWeb} {
		rec := d.call(who, http.MethodDelete, "/v1/workdirs", remove)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "这个项目里还有任务在运行") {
			t.Fatalf("%s removes a busy project = %d %s", name, rec.Code, rec.Body)
		}
	}
	if dirs := d.wd.All(); len(dirs) != 1 {
		t.Fatalf("a busy project was removed: %v", dirs)
	}
	if code := d.call(nil, http.MethodPost, "/v1/tasks/"+task.ID+"/interrupt", "").Code; code != http.StatusAccepted {
		t.Fatalf("interrupt = %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for st := d.taskStatus(t, task.ID); st == protocol.TaskRunning || st == protocol.TaskWaiting; st = d.taskStatus(t, task.ID) {
		if time.Now().After(deadline) {
			t.Fatalf("task still %s", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	var left []string
	if into(d.call(ownerElsewhere, http.MethodDelete, "/v1/workdirs", remove), &left) != http.StatusOK || len(left) != 0 {
		t.Fatalf("remove once the task stopped = %v", left)
	}
}

// Which devices new projects share their memories with decides where text goes, so only this device settles it.
func TestMemoryDevicesAreSetOnTheDeviceOnly(t *testing.T) {
	st, err := devicesettings.Open(filepath.Join(t.TempDir(), "device-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	owner := &auth.Principal{Owner: true, UserID: "u_me"}
	const body = `{"memory_devices":["d_2"]}`
	if rec := send(Handler(noInfo, Services{DeviceSettings: st, Remote: true}), owner, "PUT", "/v1/device-settings", body); rec.Code != http.StatusForbidden || len(st.MemoryDevices()) != 0 {
		t.Errorf("from another device = %d %s, now %v", rec.Code, rec.Body, st.MemoryDevices())
	}
	if rec := send(Handler(noInfo, Services{DeviceSettings: st}), owner, "PUT", "/v1/device-settings", body); rec.Code != 200 || len(st.MemoryDevices()) != 1 {
		t.Errorf("on the device = %d %s", rec.Code, rec.Body)
	}
}
