package api

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
}

// fileProject fills the task's project with every kind of entry the file browser has to handle.
func fileProject(t *testing.T, e *env) string {
	t.Helper()
	w := e.workdir
	outside := filepath.Join(filepath.Dir(w), "secret")
	write(t, filepath.Join(outside, "token.txt"), []byte("s3cret"))
	write(t, filepath.Join(w, "main.go"), []byte("package main\n\nfunc main() {}\n"))
	write(t, filepath.Join(w, "README.md"), []byte("# 标题\n"))
	write(t, filepath.Join(w, "Logo.PNG"), png)
	write(t, filepath.Join(w, "blob.dat"), []byte("abc\x00def"))
	write(t, filepath.Join(w, "latin1.txt"), []byte("caf\xe9"))
	write(t, filepath.Join(w, "big.log"), []byte(strings.Repeat("x", 1<<20+1)))
	write(t, filepath.Join(w, "huge.png"), []byte(strings.Repeat("x", 5<<20+1)))
	write(t, filepath.Join(w, ".git", "config"), []byte("url = https://tok@example.com"))
	write(t, filepath.Join(w, "sub", "deep", "a.txt"), []byte("深处"))
	write(t, filepath.Join(w, ".env.example"), []byte("A=1"))
	for i := range 600 {
		write(t, filepath.Join(w, "node_modules", fmt.Sprintf("pkg%03d", i), "index.js"), []byte("x"))
	}
	link(t, "main.go", filepath.Join(w, "alias.go"))
	link(t, "sub", filepath.Join(w, "zlinkdir"))
	link(t, filepath.Join(outside, "token.txt"), filepath.Join(w, "out.txt"))
	link(t, outside, filepath.Join(w, "outdir"))
	link(t, "../../secret", filepath.Join(w, "sub", "up"))
	link(t, ".git", filepath.Join(w, "gitlink"))
	link(t, "missing", filepath.Join(w, "broken"))
	return outside
}

func filesPath(id, rel string) string {
	return "/v1/tasks/" + id + "/files?path=" + url.QueryEscape(rel)
}

func contentPath(id, rel string) string {
	return "/v1/tasks/" + id + "/files/content?path=" + url.QueryEscape(rel)
}

func TestListFiles(t *testing.T) {
	e := setup(t)
	fileProject(t, e)
	task := e.create(t, "你好", "f1")

	var root protocol.DirListing
	if code := e.do(t, "GET", filesPath(task.ID, ""), nil, &root); code != 200 {
		t.Fatalf("list root: %d", code)
	}
	var got []string
	for _, f := range root.Entries {
		got = append(got, f.Name+":"+string(f.Kind))
	}
	want := []string{"node_modules:dir", "sub:dir", "zlinkdir:dir", ".env.example:file", "alias.go:file", "big.log:file",
		"blob.dat:file", "broken:other", "gitlink:other", "huge.png:file", "latin1.txt:file", "Logo.PNG:file", "main.go:file",
		"out.txt:other", "outdir:other", "README.md:file"}
	if strings.Join(got, " ") != strings.Join(want, " ") || root.Truncated {
		t.Fatalf("root = %v (truncated %v)\nwant %v", got, root.Truncated, want)
	}
	if root.Entries[6].Name != "blob.dat" || root.Entries[6].Size != 7 {
		t.Fatalf("size: %+v", root.Entries[6])
	}

	var nm protocol.DirListing
	if code := e.do(t, "GET", filesPath(task.ID, "node_modules"), nil, &nm); code != 200 || len(nm.Entries) != 500 || !nm.Truncated ||
		nm.Entries[0].Name != "pkg000" || nm.Path != "node_modules" {
		t.Fatalf("node_modules: %d %d %v %+v", code, len(nm.Entries), nm.Truncated, nm.Entries[:1])
	}
	var deep protocol.DirListing
	if code := e.do(t, "GET", filesPath(task.ID, "zlinkdir/deep"), nil, &deep); code != 200 || len(deep.Entries) != 1 || deep.Entries[0].Name != "a.txt" {
		t.Fatalf("through an inside link: %d %+v", code, deep)
	}
}

func TestReadFile(t *testing.T) {
	e := setup(t)
	fileProject(t, e)
	task := e.create(t, "你好", "f2")
	for _, tc := range []struct {
		rel  string
		kind protocol.FileKind
		text string
		mime string
	}{
		{"main.go", protocol.FileText, "package main\n\nfunc main() {}\n", ""},
		{"README.md", protocol.FileText, "# 标题\n", ""},
		{"sub/deep/a.txt", protocol.FileText, "深处", ""},
		{"alias.go", protocol.FileText, "package main\n\nfunc main() {}\n", ""},
		{"Logo.PNG", protocol.FileImage, "", "image/png"},
		{"blob.dat", protocol.FileBinary, "", ""},
		{"latin1.txt", protocol.FileBinary, "", ""},
		{"big.log", protocol.FileTooLarge, "", ""},
		{"huge.png", protocol.FileTooLarge, "", ""},
	} {
		t.Run(tc.rel, func(t *testing.T) {
			var f protocol.FileContent
			if code := e.do(t, "GET", contentPath(task.ID, tc.rel), nil, &f); code != 200 {
				t.Fatalf("status %d", code)
			}
			if f.Kind != tc.kind || f.Text != tc.text || f.Mime != tc.mime || f.Path != tc.rel {
				t.Fatalf("got %+v", f)
			}
			if tc.kind == protocol.FileImage {
				if b, _ := base64.StdEncoding.DecodeString(f.Data); string(b) != string(png) {
					t.Fatalf("image data %q", f.Data)
				}
			} else if f.Data != "" {
				t.Fatalf("data for %s", tc.kind)
			}
			if tc.kind == protocol.FileTooLarge && f.Size <= 1<<20 {
				t.Fatalf("size %d", f.Size)
			}
		})
	}
}

// Every way out of the project is refused, and the errors never name absolute paths.
func TestFilesStayInsideTheProject(t *testing.T) {
	e := setup(t)
	outside := fileProject(t, e)
	task := e.create(t, "你好", "f3")
	other := t.TempDir()
	write(t, filepath.Join(other, "x.txt"), []byte("x"))
	for _, tc := range []struct {
		name, rel string
		want      int
	}{
		{"dot dot", "../secret/token.txt", 403},
		{"dot dot inside", "sub/../main.go", 403},
		{"dot", "./main.go", 403},
		{"empty segment", "sub//deep", 403},
		{"absolute", filepath.Join(outside, "token.txt"), 403},
		{"absolute into project", filepath.Join(e.workdir, "main.go"), 403},
		{"link to a file outside", "out.txt", 403},
		{"link to a dir outside", "outdir/token.txt", 403},
		{"relative link climbing out", "sub/up/token.txt", 403},
		{"git dir", ".git/config", 404},
		{"link into git", "gitlink/config", 404},
		{"missing", "nope.txt", 404},
		{"broken link", "broken", 404},
	} {
		for _, p := range []string{contentPath(task.ID, tc.rel), filesPath(task.ID, tc.rel)} {
			var got protocol.ErrorResponse
			if code := e.do(t, "GET", p, nil, &got); code != tc.want {
				t.Errorf("%s %s: %d, want %d (%s)", tc.name, p, code, tc.want, got.Error)
			}
			if strings.Contains(got.Error, e.workdir) || strings.Contains(got.Error, "/private/") || strings.Contains(got.Error, "s3cret") {
				t.Errorf("%s: error leaks %q", tc.name, got.Error)
			}
		}
	}
	for _, tc := range []struct {
		name, path string
		want       int
	}{
		{"someone else's task", filesPath("t_nope", ""), 404},
		{"someone else's task content", contentPath("t_nope", "main.go"), 404},
		{"read a folder", contentPath(task.ID, "sub"), 400},
		{"read nothing", contentPath(task.ID, ""), 400},
		{"list a file", filesPath(task.ID, "main.go"), 400},
	} {
		if code := e.do(t, "GET", tc.path, nil, nil); code != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, code, tc.want)
		}
	}

	// A task whose directory left the whitelist has nothing to browse. The project can only go once no task runs in it.
	e.wait(t, task.ID, protocol.TaskIdle)
	if code := e.do(t, "DELETE", "/v1/workdirs", protocol.WorkdirRequest{Path: e.workdir}, nil); code != 200 {
		t.Fatalf("remove workdir: %d", code)
	}
	if code := e.do(t, "GET", filesPath(task.ID, ""), nil, nil); code != 404 {
		t.Fatalf("after removal: %d, want 404", code)
	}
}

// Without the device owner as principal (a listener that skipped auth, or a shared user later) files stay closed.
func TestFilesNeedTheOwner(t *testing.T) {
	wd, err := workdirs.Open(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, remote := range []bool{false, true} {
		h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Remote: remote, Workdirs: wd, Tasks: &tasks.Manager{}})
		for _, p := range []string{filesPath("t_1", ""), contentPath("t_1", "main.go")} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
			// Remotely a request without an identity is refused before any route.
			if rec.Code != http.StatusForbidden || !remote && !strings.Contains(rec.Body.String(), "只有设备主人能浏览项目文件") {
				t.Fatalf("remote=%v %s = %d %s", remote, p, rec.Code, rec.Body)
			}
		}
	}
}
