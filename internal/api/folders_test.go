package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestAddProjectFromAnotherDevice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	proj := filepath.Join(home, "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(proj)
	wd, err := workdirs.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	do := func(h http.Handler, method, path, body string, who *auth.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if who != nil {
			req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	owner := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	amy := &auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{home}}
	remote := Handler(info, Services{Remote: true, Workdirs: wd, Tasks: &tasks.Manager{}})
	add := `{"path":"` + proj + `"}`

	// Another device of the account browses from the home folder and adds a project there.
	rec := do(remote, "GET", "/v1/folders", "", owner)
	var list protocol.FolderList
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Dirs) != 1 || list.Dirs[0].Path != real {
		t.Fatalf("owner lists home = %d %s", rec.Code, rec.Body)
	}
	if rec := do(remote, "GET", "/v1/folders?path="+url.QueryEscape("relative"), "", owner); rec.Code != http.StatusBadRequest {
		t.Fatalf("relative path = %d %s", rec.Code, rec.Body)
	}
	if rec := do(remote, "POST", "/v1/workdirs", add, owner); rec.Code != http.StatusOK || !slices.Contains(wd.All(), real) {
		t.Fatalf("owner adds a project = %d %s", rec.Code, rec.Body)
	}
	if rec := do(remote, "POST", "/v1/workdirs", `{"path":"`+filepath.Join(home, "missing")+`"}`, owner); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing folder = %d %s", rec.Code, rec.Body)
	}

	// A shared user may neither look around the device nor widen what is allowed on it; removing stays on the device.
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/v1/folders", ""},
		{"POST", "/v1/workdirs", add},
	} {
		if rec := do(remote, c.method, c.path, c.body, amy); rec.Code != http.StatusForbidden {
			t.Fatalf("shared user %s %s = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if rec := do(remote, "DELETE", "/v1/workdirs", add, owner); rec.Code == http.StatusOK || !slices.Contains(wd.All(), real) {
		t.Fatalf("remote remove = %d %s", rec.Code, rec.Body)
	}

	local := auth.Local(Handler(info, Services{Workdirs: wd, Tasks: &tasks.Manager{}}))
	if rec := do(local, "GET", "/v1/folders?path="+url.QueryEscape(proj), "", nil); rec.Code != http.StatusOK {
		t.Fatalf("local listing = %d %s", rec.Code, rec.Body)
	}
}
