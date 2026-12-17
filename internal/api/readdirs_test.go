package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

func readDirsEnv(t *testing.T) (*workdirs.List, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".hotspot_doc")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.AddReadDir(dir); err != nil {
		t.Fatal(err)
	}
	return wd, dir
}

// The owner lists and removes read-only folders on the device and from their other devices (decision 0115).
func TestReadDirsOwner(t *testing.T) {
	for _, remote := range []bool{false, true} {
		wd, dir := readDirsEnv(t)
		var h http.Handler = Handler(noInfo, Services{Remote: remote, Workdirs: wd})
		if !remote {
			h = auth.Local(h)
		}
		call := func(method, path string) protocol.ReadDirs {
			r := httptest.NewRequest(method, path, nil)
			if remote {
				r = asOwner(r)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			var got protocol.ReadDirs
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
				t.Fatalf("remote=%v %s %s = %d %s", remote, method, path, rec.Code, rec.Body)
			}
			return got
		}
		if got := call("GET", "/v1/read-dirs"); !slices.Equal(got.Dirs, []string{dir}) {
			t.Fatalf("remote=%v GET = %v", remote, got)
		}
		if got := call("DELETE", "/v1/read-dirs?path="+url.QueryEscape(dir)); got.Dirs == nil || len(got.Dirs) != 0 {
			t.Fatalf("remote=%v DELETE = %#v", remote, got)
		}
		if len(wd.ReadDirs()) != 0 {
			t.Fatalf("remote=%v still %v", remote, wd.ReadDirs())
		}
	}
}

func TestReadDirsRefuseOthers(t *testing.T) {
	wd, dir := readDirsEnv(t)
	h := Handler(noInfo, Services{Remote: true, Workdirs: wd})
	for _, p := range []auth.Principal{
		{UserID: "u_amy", Device: "nAmy", Workdirs: []string{"/tmp"}},
		{UserID: "u_me", Owner: true, Device: "nB", Delegated: true},
	} {
		for _, c := range []struct{ method, path string }{{"GET", "/v1/read-dirs"}, {"DELETE", "/v1/read-dirs?path=" + url.QueryEscape(dir)}} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, as(httptest.NewRequest(c.method, c.path, nil), p))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%+v %s %s = %d", p, c.method, c.path, rec.Code)
			}
		}
	}
	if !slices.Equal(wd.ReadDirs(), []string{dir}) {
		t.Fatalf("read dirs changed: %v", wd.ReadDirs())
	}
}
