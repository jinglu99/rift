package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/boss"
	"rift/internal/extensions"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

type fakeExt struct {
	err     error
	calls   int
	enabled *[]protocol.AgentKind
}

func (f *fakeExt) List(context.Context) ([]protocol.Extension, error) {
	f.calls++
	return []protocol.Extension{{ID: "x_1", Kind: protocol.ExtensionMCP, Name: "context7",
		MCP: &protocol.MCPSummary{Type: "stdio", Command: "npx", EnvKeys: []string{"API_KEY"}}}}, f.err
}
func (f *fakeExt) Scan(context.Context) ([]protocol.FoundExtension, error) {
	f.calls++
	return []protocol.FoundExtension{{ID: "claude:skill:/s"}}, f.err
}
func (f *fakeExt) Import(context.Context, []string) ([]protocol.Extension, error) {
	f.calls++
	return []protocol.Extension{}, f.err
}
func (f *fakeExt) ImportFromDevice(context.Context, string, []string) ([]protocol.Extension, error) {
	f.calls++
	return []protocol.Extension{}, f.err
}
func (f *fakeExt) SetEnabled(_ context.Context, _ string, agents []protocol.AgentKind) (protocol.Extension, error) {
	f.calls++
	f.enabled = &agents
	return protocol.Extension{}, f.err
}
func (f *fakeExt) Remove(context.Context, string) error { f.calls++; return f.err }
func (f *fakeExt) Export(context.Context, string) (protocol.ExtensionExport, error) {
	f.calls++
	return protocol.ExtensionExport{Kind: protocol.ExtensionMCP, Name: "context7", MCPConfig: []byte(`{"env":{"API_KEY":"secret"}}`)}, f.err
}

var extRoutes = []struct{ method, path, body string }{
	{"GET", "/v1/extensions", ""},
	{"GET", "/v1/extensions/scan", ""},
	{"POST", "/v1/extensions/import", `{"ids":["claude:skill:/s"]}`},
	{"POST", "/v1/extensions/import-from-device", `{"device_id":"d_2","ids":["x_1"]}`},
	{"PATCH", "/v1/extensions/x_1", `{"enabled":false}`},
	{"DELETE", "/v1/extensions/x_1", ""},
}

func noInfo(*http.Request) protocol.Info { return protocol.Info{} }

func as(r *http.Request, p auth.Principal) *http.Request {
	return r.WithContext(auth.WithPrincipal(r.Context(), p))
}

func TestExtensionsOwnerEverywhere(t *testing.T) {
	for _, remote := range []bool{false, true} {
		f := &fakeExt{}
		var h http.Handler = Handler(noInfo, Services{Remote: remote, Extensions: f})
		if !remote {
			h = auth.Local(h)
		}
		for _, c := range extRoutes {
			r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			if remote {
				r = asOwner(r)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != http.StatusOK {
				t.Fatalf("remote=%v %s %s = %d %s", remote, c.method, c.path, rec.Code, rec.Body)
			}
		}
		if f.calls != len(extRoutes) || f.enabled == nil || len(*f.enabled) != 0 {
			t.Fatalf("remote=%v calls=%d enabled=%v", remote, f.calls, f.enabled)
		}
	}
}

func TestExtensionsRefuseOthers(t *testing.T) {
	f := &fakeExt{}
	h := Handler(noInfo, Services{Remote: true, Extensions: f})
	for _, p := range []auth.Principal{
		{UserID: "u_amy", Device: "nAmy", Workdirs: []string{"/tmp"}},
		{UserID: "u_me", Owner: true, Device: "nB", Delegated: true},
	} {
		for _, c := range append(extRoutes, struct{ method, path, body string }{"GET", "/v1/extensions/x_1/export", ""}) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, as(httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)), p))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%+v %s %s = %d", p, c.method, c.path, rec.Code)
			}
		}
	}
	if f.calls != 0 {
		t.Fatalf("calls %d", f.calls)
	}
}

func TestExportOnlyToOwnDevices(t *testing.T) {
	f := &fakeExt{}
	remote := Handler(noInfo, Services{Remote: true, Extensions: f})
	rec := httptest.NewRecorder()
	remote.ServeHTTP(rec, asOwner(httptest.NewRequest("GET", "/v1/extensions/x_1/export", nil)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mcp_config"`) {
		t.Fatalf("own device export = %d %s", rec.Code, rec.Body)
	}
	// The web gateway acts for a browser, not a device of the account: the secrets in a copy are not for it.
	rec = httptest.NewRecorder()
	remote.ServeHTTP(rec, as(httptest.NewRequest("GET", "/v1/extensions/x_1/export", nil),
		auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("web gateway export = %d", rec.Code)
	}
	local := auth.Local(Handler(noInfo, Services{Extensions: f}))
	rec = httptest.NewRecorder()
	local.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/extensions/x_1/export", nil))
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("local export = %d", rec.Code)
	}
	if f.calls != 1 {
		t.Fatalf("calls %d", f.calls)
	}
}

func TestExtensionsErrorsAndNoSecrets(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
	}{
		{extensions.ErrUnknownFound, 400},
		{extensions.ErrNotFound, 404},
		{extensions.ErrNoDevice, 404},
		{&extensions.NameTakenError{Kind: protocol.ExtensionSkill, Name: "feishu"}, 409},
		{extensions.ErrTooLarge, 413},
		{extensions.ErrUnreachable, 502},
	} {
		h := auth.Local(Handler(noInfo, Services{Extensions: &fakeExt{err: c.err}}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/extensions/import-from-device", strings.NewReader(`{"device_id":"d","ids":["x"]}`)))
		if rec.Code != c.status {
			t.Errorf("%v → %d %s", c.err, rec.Code, rec.Body)
		}
	}
	h := auth.Local(Handler(noInfo, Services{Extensions: &fakeExt{}}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("PATCH", "/v1/extensions/x_1", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("patch without enabled = %d", rec.Code)
	}
	// enabled_agents picks the agents; an older client's enabled:true means every agent.
	for body, want := range map[string]string{
		`{"enabled_agents":["agy"]}`:                "[agy]",
		`{"enabled_agents":[]}`:                     "[]",
		`{"enabled":true}`:                          "[claude-code agy]",
		`{"enabled":true,"enabled_agents":["agy"]}`: "[agy]",
	} {
		f := &fakeExt{}
		rec := httptest.NewRecorder()
		auth.Local(Handler(noInfo, Services{Extensions: f})).ServeHTTP(rec, httptest.NewRequest("PATCH", "/v1/extensions/x_1", strings.NewReader(body)))
		if rec.Code != http.StatusOK || f.enabled == nil || fmt.Sprint(*f.enabled) != want {
			t.Errorf("%s → %d %v, want %s", body, rec.Code, f.enabled, want)
		}
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/extensions", nil))
	if !strings.Contains(rec.Body.String(), "API_KEY") || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("list %s", rec.Body)
	}
}

func TestExportKeepsToItsCategory(t *testing.T) {
	dir := t.TempDir()
	cats, err := boss.Open(filepath.Join(dir, "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cats.Update("work", protocol.CategoryChange{Devices: &[]string{"nWork"}, Extensions: &[]string{"mcp:context7"}}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(dir, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, DataDir: dir, Bosses: cats})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	h := Handler(noInfo, Services{Remote: true, Extensions: &fakeExt{}, Tasks: m})
	for device, want := range map[string]int{"nWork": http.StatusOK, "nHome": http.StatusForbidden} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, as(httptest.NewRequest("GET", "/v1/extensions/x_1/export", nil), auth.Principal{UserID: "u_me", Owner: true, Device: device}))
		if rec.Code != want || want != http.StatusOK && strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s = %d %s", device, rec.Code, rec.Body)
		}
	}
}
