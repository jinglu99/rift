package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/boss"
	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

// Only the account's own computers and servers tell each other of the categories: the addresses of a company's
// repositories are in there.
func TestCategorySyncOnlyForOwnComputers(t *testing.T) {
	store, err := boss.Open(filepath.Join(t.TempDir(), "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := devices.NewDirectory(nil)
	add := func(id, kind string, mine bool) {
		dir.Offline(protocol.Info{DeviceID: id, Name: id}, devices.Meta{Kind: kind, Mine: mine}, "")
	}
	add("nA", protocol.KindComputer, true)
	add("nPhone", protocol.KindPhone, true)
	add("nShared", protocol.KindServer, false)
	svc := Services{Categories: &boss.Syncer{Store: store}, Joined: fixed(Joined{Devices: dir})}
	local := Handler(noInfo, svc)
	svc.Remote = true
	remote := Handler(noInfo, svc)
	call := func(h http.Handler, p auth.Principal, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/category-sync", strings.NewReader(body)).WithContext(auth.WithPrincipal(context.Background(), p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	const rule = `{"rules":[{"id":"work","n":1,"name":"公司","repos":["code.example.com"],"devices":["nA"],"extensions":[],"later":1}]}`
	for name, p := range map[string]auth.Principal{
		"the web gateway":  {UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID},
		"a phone":          {UserID: "u_me", Owner: true, Device: "nPhone"},
		"someone's device": {UserID: "u_me", Owner: true, Device: "nShared"},
		"a delegated one":  {UserID: "u_me", Owner: true, Device: "nA", Delegated: true},
		"a shared user":    {UserID: "u_amy", Device: "nA"},
	} {
		if rec := call(remote, p, rule); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	own := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	if rec := call(local, own, rule); rec.Code != http.StatusNotFound {
		t.Errorf("by the local socket = %d", rec.Code)
	}
	if c, _ := store.Get("work"); c.Name != "工作" {
		t.Fatalf("a refused caller changed it: %+v", c)
	}
	if rec := call(remote, own, `{`); rec.Code != http.StatusBadRequest {
		t.Errorf("nonsense = %d", rec.Code)
	}
	if rec := call(remote, own, rule); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"rules":[],"bosses":[]}` {
		t.Errorf("own computer = %d %s", rec.Code, rec.Body)
	}
	if c, _ := store.Get("work"); c.Name != "公司" || len(c.Devices) != 1 {
		t.Errorf("it was not taken in: %+v", c)
	}
}

// Work and its results come from the account's own computers and servers only, never by the local socket.
func TestHubOnlyForOwnComputers(t *testing.T) {
	dir := devices.NewDirectory(nil)
	add := func(id, kind string, mine bool) {
		dir.Offline(protocol.Info{DeviceID: id, Name: id}, devices.Meta{Kind: kind, Mine: mine}, "")
	}
	add("nA", protocol.KindComputer, true)
	add("nPhone", protocol.KindPhone, true)
	add("nShared", protocol.KindServer, false)
	svc := Services{Tasks: taskManager(t), Joined: fixed(Joined{Devices: dir})}
	local := Handler(noInfo, svc)
	svc.Remote = true
	remote := Handler(noInfo, svc)
	call := func(h http.Handler, p auth.Principal, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(auth.WithPrincipal(context.Background(), p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	const ask = `{"id":"1","caller":{"task_id":"t_1","title":"x","agent":"claude-code","mode":"auto"},"request":{"action":"list"},"later":1}`
	for name, p := range map[string]auth.Principal{
		"the web gateway":  {UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID},
		"a phone":          {UserID: "u_me", Owner: true, Device: "nPhone"},
		"someone's device": {UserID: "u_me", Owner: true, Device: "nShared"},
		"a delegated one":  {UserID: "u_me", Owner: true, Device: "nA", Delegated: true},
		"a shared user":    {UserID: "u_amy", Device: "nA"},
	} {
		for _, path := range []string{"/v1/hub/calls", "/v1/hub/reports"} {
			if rec := call(remote, p, "POST", path, ask); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d %s", name, path, rec.Code, rec.Body)
			}
		}
	}
	own := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	if rec := call(local, own, "POST", "/v1/hub/calls", ask); rec.Code != http.StatusNotFound {
		t.Errorf("by the local socket = %d", rec.Code)
	}
	if rec := call(remote, own, "POST", "/v1/hub/calls", ask); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "没有符合的任务") {
		t.Errorf("own computer = %d %s", rec.Code, rec.Body)
	}
	if rec := call(remote, own, "POST", "/v1/hub/reports", `{"id":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("nonsense = %d %s", rec.Code, rec.Body)
	}
	if rec := call(remote, own, "GET", "/v1/capabilities", ""); rec.Code != http.StatusOK {
		t.Errorf("the owner = %d", rec.Code)
	}
	if rec := call(remote, auth.Principal{UserID: "u_amy", Device: "nAmy"}, "GET", "/v1/capabilities", ""); rec.Code != http.StatusForbidden {
		t.Errorf("a shared user sees what is there: %d", rec.Code)
	}
}

func taskManager(t *testing.T) *tasks.Manager {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	return m
}
