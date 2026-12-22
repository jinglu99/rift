package workdirs

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func setup(t *testing.T) (root string, l *List) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"proj/sub", "outside"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "outside", "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "proj", "escape")); err != nil {
		t.Fatal(err)
	}
	l, err = Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(filepath.Join(root, "proj")); err != nil {
		t.Fatal(err)
	}
	return root, l
}

func TestAllowed(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	for _, tc := range []struct {
		name string
		path string
		want bool
	}{
		{"the dir itself", proj, true},
		{"existing subdir", filepath.Join(proj, "sub"), true},
		{"new file inside", filepath.Join(proj, "sub", "new.go"), true},
		{"new nested dirs inside", filepath.Join(proj, "a", "b", "c.txt"), true},
		{"relative to base", "sub/x.go", true},
		{"outside", filepath.Join(root, "outside", "secret"), false},
		{"dotdot escape", filepath.Join(proj, "..", "outside", "secret"), false},
		{"relative dotdot escape", "../outside/secret", false},
		{"symlink escape", filepath.Join(proj, "escape", "secret"), false},
		{"symlink then dotdot", proj + "/escape/../outside/secret", false},
		{"symlink then dotdot back inside", proj + "/escape/../proj/sub", true},
		{"dotdot in missing part", filepath.Join(proj, "missing") + "/../../outside/x", false},
		{"sibling with same prefix", proj + "x/file", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := l.Allowed(tc.path, proj); got != tc.want {
				t.Fatalf("Allowed(%q) = %v, want %v", tc.path, got, tc.want)
			}
			if got := Within(tc.path, proj, []string{proj}); got != tc.want {
				t.Fatalf("Within(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestWithinRoots(t *testing.T) {
	root, _ := setup(t)
	proj := filepath.Join(root, "proj")
	// The share root goes through a symlink and is still matched against the resolved path.
	if err := os.Symlink(proj, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		roots []string
		want  bool
	}{
		{"symlinked root", []string{filepath.Join(root, "alias")}, true},
		{"second root", []string{filepath.Join(root, "outside"), proj}, true},
		{"relative root ignored", []string{"proj"}, false},
		{"no roots", nil, false},
		{"missing root", []string{filepath.Join(root, "gone")}, false},
	} {
		if got := Within(filepath.Join(proj, "sub"), "", tc.roots); got != tc.want {
			t.Errorf("%s: Within = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAddRemovePersist(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	for _, bad := range []string{"relative/dir", filepath.Join(root, "nope"), filepath.Join(root, "outside", "secret")} {
		if _, err := l.Add(bad); err == nil {
			t.Errorf("Add(%q) succeeded, want error", bad)
		}
	}
	if _, err := l.Add(proj); err != nil {
		t.Fatalf("re-adding is idempotent: %v", err)
	}
	l2, err := Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := l2.All(); !slices.Equal(got, []string{proj}) {
		t.Fatalf("persisted %v", got)
	}
	info, err := os.Stat(filepath.Join(root, "cfg", "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config perm %v %v", info.Mode(), err)
	}
	if got, err := l2.Remove(proj); err != nil || len(got) != 0 {
		t.Fatalf("Remove = %v %v", got, err)
	}
	if l2.Allowed(filepath.Join(proj, "sub"), proj) {
		t.Fatal("removed dir still allowed")
	}
}

func TestOpenCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(p); err == nil {
		t.Fatal("corrupt config accepted")
	}
}

// Clients index the list directly, so an empty allowlist must encode as [] rather than null.
func TestEmptyEncodesAsArray(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := Open(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string, got []string) {
		t.Helper()
		if b, _ := json.Marshal(got); string(b) != "[]" {
			t.Fatalf("%s encodes as %s, want []", what, b)
		}
	}
	check("fresh All", l.All())
	if _, err := l.Add(proj); err != nil {
		t.Fatal(err)
	}
	got, err := l.Remove(proj)
	if err != nil {
		t.Fatal(err)
	}
	check("Remove of last dir", got)
	check("All after removing last dir", l.All())
}

func TestProjectsReadOldConfig(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "rift")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"workdirs":["`+dir+`"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := l.Projects()
	if len(got) != 1 || got[0].Path != dir || got[0].Name != "rift" || !got[0].DefaultName || got[0].InitScript != "" {
		t.Fatalf("projects = %+v", got)
	}
}

func TestUpdateProject(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	cfg := filepath.Join(root, "cfg", "config.json")

	p, err := l.UpdateProject(proj, "  我的项目 ", "npm ci\necho ok")
	if err != nil || p.Name != "我的项目" || p.DefaultName || p.InitScript != "npm ci\necho ok" {
		t.Fatalf("update = %+v, %v", p, err)
	}
	reopened, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Projects(); len(got) != 1 || !reflect.DeepEqual(got[0], p) {
		t.Fatalf("after reopen %+v, want %+v", got, p)
	}
	var raw struct {
		Workdirs []string                  `json:"workdirs"`
		Projects map[string]map[string]any `json:"projects"`
	}
	b, _ := os.ReadFile(cfg)
	if err := json.Unmarshal(b, &raw); err != nil || !slices.Equal(raw.Workdirs, []string{proj}) || raw.Projects[proj]["name"] != "我的项目" {
		t.Fatalf("config file = %s (%v)", b, err)
	}

	p, err = l.UpdateProject(proj, "", "npm ci\necho ok")
	if err != nil || p.Name != "proj" || !p.DefaultName || p.InitScript == "" {
		t.Fatalf("restore default = %+v, %v", p, err)
	}
	p, err = l.UpdateProject(proj, "", "")
	if err != nil || p.InitScript != "" {
		t.Fatalf("clear = %+v, %v", p, err)
	}
	if b, _ := os.ReadFile(cfg); strings.Contains(string(b), proj+`":`) {
		t.Fatalf("empty settings still stored: %s", b)
	}
}

func TestUpdateProjectRejects(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	for _, tc := range []struct {
		name, path, title string
		notAllowed        bool
	}{
		{"blank name", proj, "   ", false},
		{"name too long", proj, strings.Repeat("项", MaxNameLen+1), false},
		{"not in the list", filepath.Join(root, "outside"), "x", true},
		{"subdir is not a project", filepath.Join(proj, "sub"), "x", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := l.UpdateProject(tc.path, tc.title, "")
			var ue *NameError
			switch {
			case err == nil:
				t.Fatal("accepted")
			case tc.notAllowed && !errors.Is(err, ErrNotProject):
				t.Fatalf("err = %v, want ErrNotProject", err)
			case !tc.notAllowed && !errors.As(err, &ue):
				t.Fatalf("err = %v, want NameError", err)
			}
		})
	}
	if p, err := l.UpdateProject(proj, strings.Repeat("项", MaxNameLen), ""); err != nil || p.DefaultName {
		t.Fatalf("40 chars = %+v %v", p, err)
	}
}

func TestProjectGroup(t *testing.T) {
	root, l := setup(t)
	proj, cfg := filepath.Join(root, "proj"), filepath.Join(root, "cfg", "config.json")
	stored := func() protocol.ProjectGroup {
		t.Helper()
		again, err := Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return again.Projects()[0].Group
	}
	auto := protocol.ProjectGroup{Mode: protocol.GroupAuto}
	if got := stored(); got != auto {
		t.Fatalf("a project nobody grouped: %+v", got)
	}
	with := protocol.ProjectGroup{Mode: protocol.GroupWith, DeviceID: "d_B", Path: "/srv/rift"}
	alone := protocol.ProjectGroup{Mode: protocol.GroupAlone}
	for _, c := range []struct {
		name string
		in   *protocol.ProjectGroup
		want protocol.ProjectGroup
	}{
		{"with another project", &with, with},
		{"a client that knows no groups", nil, with},
		{"a path written another way", &protocol.ProjectGroup{Mode: protocol.GroupWith, DeviceID: "d_B", Path: "/srv/x/../rift/"}, with},
		{"alone", &alone, alone},
		{"alone, with a leftover project", &protocol.ProjectGroup{Mode: protocol.GroupAlone, DeviceID: "d_B", Path: "/srv/rift"}, alone},
		{"auto again", &auto, auto},
	} {
		p, err := l.UpdateProjectSettings(protocol.UpdateProjectRequest{Path: proj, Group: c.in})
		if err != nil || p.Group != c.want {
			t.Fatalf("%s: %+v %v, want %+v", c.name, p.Group, err, c.want)
		}
		if got := stored(); got != c.want {
			t.Errorf("%s: stored %+v, want %+v", c.name, got, c.want)
		}
	}
	if b, _ := os.ReadFile(cfg); strings.Contains(string(b), proj+`":`) {
		t.Errorf("a project without settings is still stored: %s", b)
	}

	if _, err := l.UpdateProjectSettings(protocol.UpdateProjectRequest{Path: proj, Group: &with}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []protocol.ProjectGroup{{}, {Mode: "same", DeviceID: "d_B", Path: "/srv/rift"}, {Mode: protocol.GroupWith, Path: "/srv/rift"},
		{Mode: protocol.GroupWith, DeviceID: "d_B"}, {Mode: protocol.GroupWith, DeviceID: "d_B", Path: "rift"}} {
		var ge *GroupError
		if _, err := l.UpdateProjectSettings(protocol.UpdateProjectRequest{Path: proj, Group: &g}); !errors.As(err, &ge) {
			t.Errorf("%+v: %v, want it refused", g, err)
		}
	}
	if got := stored(); got != with {
		t.Errorf("after refused changes: %+v", got)
	}
	// Renaming the way older clients do keeps the group too.
	if p, err := l.UpdateProject(proj, "改名", ""); err != nil || p.Group != with {
		t.Errorf("after a rename: %+v %v", p, err)
	}
}

func TestRemoveDropsProjectSettings(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	if _, err := l.UpdateProjectSettings(protocol.UpdateProjectRequest{Path: proj, Name: "别名", InitScript: "make", Group: &protocol.ProjectGroup{Mode: protocol.GroupAlone}}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Remove(proj); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(proj); err != nil {
		t.Fatal(err)
	}
	if got := l.Projects(); got[0].Name != "proj" || got[0].InitScript != "" || got[0].Group.Mode != protocol.GroupAuto {
		t.Fatalf("re-added project kept settings: %+v", got)
	}
}

func TestProjectFor(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	inner := filepath.Join(proj, "sub")
	if _, err := l.Add(inner); err != nil {
		t.Fatal(err)
	}
	if _, err := l.UpdateProject(proj, "outer", "a"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ dir, want string }{
		{proj, proj},
		{filepath.Join(proj, "escape"), ""},
		{inner, inner},
		{filepath.Join(inner, "deeper"), inner},
		{filepath.Join(root, "outside"), ""},
	} {
		p, ok := l.ProjectFor(tc.dir)
		if ok != (tc.want != "") || p.Path != tc.want {
			t.Errorf("ProjectFor(%s) = %+v %v, want %q", tc.dir, p, ok, tc.want)
		}
	}
	if p, _ := l.ProjectFor(proj); p.InitScript != "a" || p.Name != "outer" {
		t.Fatalf("settings missing: %+v", p)
	}
}

// A folder may be gone from disk while it is still listed: it can still be renamed or taken off the list.
func TestProjectFolderThatIsGone(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	if err := os.RemoveAll(proj); err != nil {
		t.Fatal(err)
	}
	got, err := l.UpdateProject(proj, "别名", "echo hi")
	if err != nil || got.Name != "别名" || got.Path != proj {
		t.Fatalf("UpdateProject on a missing folder = %+v %v", got, err)
	}
	if list, err := l.Remove(proj); err != nil || len(list) != 0 {
		t.Fatalf("Remove on a missing folder = %v %v", list, err)
	}
	if len(l.All()) != 0 || len(l.Projects()) != 0 {
		t.Fatalf("missing folder still listed: %v %v", l.All(), l.Projects())
	}
}

// A folder that merely starts with an allowlisted folder's name is a different folder.
func TestFolderThatSharesANamePrefix(t *testing.T) {
	root, l := setup(t)
	lookalike := filepath.Join(root, "proj-lookalike")
	if err := os.Mkdir(lookalike, 0o755); err != nil {
		t.Fatal(err)
	}
	if l.Allowed(lookalike, "") || l.Allowed(filepath.Join(lookalike, "x.go"), "") {
		t.Fatalf("%q is allowed although only %q is", lookalike, filepath.Join(root, "proj"))
	}
	if _, ok := l.ProjectFor(lookalike); ok {
		t.Fatal("a lookalike folder is in a project")
	}
	if !l.Allowed(filepath.Join(root, "proj"), "") {
		t.Fatal("the allowlisted folder itself was refused")
	}
}

// Of two allowlisted folders, one inside the other, the inner one is the project, whatever order the file lists them in.
func TestInnermostProjectWinsWhateverTheFileSays(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "cfg.json")
	config, _ := json.Marshal(config{Workdirs: []string{inner, root}, Projects: map[string]settings{
		root:  {Name: "外层"},
		inner: {Name: "内层"},
	}})
	if err := os.WriteFile(cfg, append(config, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{inner, filepath.Join(inner, "new.go")} {
		if proj, ok := l.ProjectFor(p); !ok || proj.Path != inner || proj.Name != "内层" {
			t.Errorf("ProjectFor(%q) = %+v %v", p, proj, ok)
		}
	}
	if proj, ok := l.ProjectFor(filepath.Join(root, "a")); !ok || proj.Path != root || proj.Name != "外层" {
		t.Errorf("ProjectFor(a) = %+v %v", proj, ok)
	}
}

// Paths that cannot be resolved to a real folder are in no project, and so are allowed nowhere.
func TestPathsThatResolveToNothing(t *testing.T) {
	root, l := setup(t)
	// Climbing with ".." is only trusted where the system can resolve it, so a step through a folder that does
	// not exist is refused even where it would end up inside a project.
	for _, p := range []string{"", filepath.Join(root, "no-such-folder", "x"), filepath.Join(root, "proj", "sub", "..", "..", "outside"),
		root + "/proj/no-such-folder/../sub"} {
		if l.Allowed(p, "") {
			t.Errorf("%q allowed", p)
		}
		if _, ok := l.ProjectFor(p); ok {
			t.Errorf("%q is in a project", p)
		}
	}
	// Relative paths are taken from base, and without one there is nothing to resolve.
	if l.Allowed("sub", filepath.Join(root, "proj")) == false {
		t.Fatal("a real subfolder of a project was refused")
	}
	if l.Allowed("proj/sub", "") {
		t.Fatal("a relative path without a base folder was allowed")
	}
	if (&NameError{Msg: "名称不能为空"}).Error() != "名称不能为空" {
		t.Fatal("NameError does not show its message")
	}
}

// When the list cannot be saved, nothing changes in what riftd uses either: the file and the list stay the same.
func TestNothingChangesWhenTheListCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write into a read-only folder")
	}
	root, l := setup(t)
	a, b := filepath.Join(root, "proj"), filepath.Join(root, "outside")
	if _, err := l.UpdateProject(a, "甲", "echo hi"); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(root, "cfg")
	if err := os.Chmod(cfgDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cfgDir, 0o700) })

	if _, err := l.Add(b); err == nil || !strings.Contains(err.Error(), "write config") {
		t.Fatalf("add while the list cannot be saved = %v", err)
	}
	if slices.Contains(l.All(), b) || l.Allowed(filepath.Join(b, "secret"), "") {
		t.Fatalf("a folder whose list entry was not saved is in use: %v", l.All())
	}
	if _, err := l.Remove(a); err == nil || !strings.Contains(err.Error(), "write config") {
		t.Fatalf("remove while the list cannot be saved = %v", err)
	}
	if !slices.Contains(l.All(), a) || !l.Allowed(filepath.Join(a, "x.go"), "") {
		t.Fatalf("a folder whose removal was not saved is gone: %v", l.All())
	}
	if _, err := l.UpdateProject(a, "乙", ""); err == nil || !strings.Contains(err.Error(), "write config") {
		t.Fatalf("rename while the list cannot be saved = %v", err)
	}
	if p, ok := l.ProjectFor(a); !ok || p.Name != "甲" || p.InitScript != "echo hi" {
		t.Fatalf("a project whose new name was not saved shows it: %+v %v", p, ok)
	}

	// Once the folder can be written to again, changes go through.
	if err := os.Chmod(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(b); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(filepath.Join(cfgDir, "config.json")); err != nil || !slices.Contains(again.All(), b) {
		t.Fatalf("saved list = %v, %v", again.All(), err)
	}
}

func TestChatRoot(t *testing.T) {
	root, l := setup(t)
	if got := l.ChatRoot(); got != "" {
		t.Fatalf("unset chat root = %q", got)
	}
	want := filepath.Join(root, "outside")
	if err := l.SetChatRoot(want); err != nil {
		t.Fatal(err)
	}
	again, err := Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if again.ChatRoot() != want || !slices.Contains(again.All(), filepath.Join(root, "proj")) {
		t.Fatalf("reopened: chat root %q, workdirs %v", again.ChatRoot(), again.All())
	}
	if _, ok := again.ProjectFor(want); ok {
		t.Fatal("the chat root became a project")
	}
	if err := again.SetChatRoot(""); err != nil {
		t.Fatal(err)
	}
	if again.ChatRoot() != "" {
		t.Fatalf("reset chat root = %q", again.ChatRoot())
	}
	b, err := os.ReadFile(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "chat_root") {
		t.Fatalf("default chat root still written: %s", b)
	}
}

func TestSetChatRootRejects(t *testing.T) {
	root, l := setup(t)
	for _, dir := range []string{"rel/dir", filepath.Join(root, "missing"), filepath.Join(root, "outside", "secret")} {
		var ue *ChatRootError
		if err := l.SetChatRoot(dir); !errors.As(err, &ue) {
			t.Errorf("SetChatRoot(%q) = %v, want ChatRootError", dir, err)
		}
	}
	if l.ChatRoot() != "" {
		t.Fatalf("rejected chat root kept: %q", l.ChatRoot())
	}
}

func TestSetChatRootNotSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write into a read-only folder")
	}
	root, l := setup(t)
	cfgDir := filepath.Join(root, "cfg")
	if err := os.Chmod(cfgDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cfgDir, 0o700) })
	if err := l.SetChatRoot(filepath.Join(root, "outside")); err == nil || !strings.Contains(err.Error(), "write config") {
		t.Fatalf("set while the config cannot be saved = %v", err)
	}
	if l.ChatRoot() != "" {
		t.Fatalf("unsaved chat root in use: %q", l.ChatRoot())
	}
}

func TestFolders(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"b-proj", "a-proj", ".hidden", "a-proj/inner"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "a-proj"), filepath.Join(home, "link")); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(home)

	got, err := Folders("", home)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, d := range got.Dirs {
		names = append(names, d.Name)
		if d.Path != filepath.Join(real, d.Name) {
			t.Fatalf("%s path = %q", d.Name, d.Path)
		}
	}
	if got.Path != real || got.Parent != filepath.Dir(real) || strings.Join(names, ",") != "a-proj,b-proj,link" {
		t.Fatalf("home listing = %+v", got)
	}
	if inner, err := Folders(filepath.Join(home, "a-proj"), home); err != nil || len(inner.Dirs) != 1 || inner.Dirs[0].Name != "inner" {
		t.Fatalf("a-proj = %+v %v", inner, err)
	}
	if root, err := Folders("/", home); err != nil || root.Path != "/" || root.Parent != "" {
		t.Fatalf("root = %+v %v", root, err)
	}
	for _, bad := range []string{"relative", filepath.Join(home, "missing"), filepath.Join(home, "notes.txt")} {
		if _, err := Folders(bad, home); err == nil {
			t.Fatalf("Folders(%q) did not fail", bad)
		}
	}
}

// Read-only directories let reads through but are not projects, and they survive a restart (decision 0115).
func TestReadDirs(t *testing.T) {
	root, l := setup(t)
	outside := filepath.Join(root, "outside")
	for _, bad := range []string{"relative/dir", filepath.Join(root, "nope"), filepath.Join(outside, "secret"), "/"} {
		if _, err := l.AddReadDir(bad); err == nil {
			t.Errorf("AddReadDir(%q) succeeded, want error", bad)
		}
	}
	if l.Readable(filepath.Join(outside, "secret"), "") {
		t.Fatal("readable before it was added")
	}
	if got, err := l.AddReadDir(outside); err != nil || !slices.Equal(got, []string{outside}) {
		t.Fatalf("AddReadDir = %v, %v", got, err)
	}
	if _, err := l.AddReadDir(outside); err != nil {
		t.Fatalf("re-adding is idempotent: %v", err)
	}
	l2, err := Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := l2.ReadDirs(); !slices.Equal(got, []string{outside}) {
		t.Fatalf("persisted %v", got)
	}
	if !l2.Readable(filepath.Join(outside, "secret"), "") || !l2.Readable("escape/secret", filepath.Join(root, "proj")) {
		t.Fatal("a file in the read-only directory is not readable")
	}
	if l2.Allowed(filepath.Join(outside, "secret"), "") || slices.Contains(l2.All(), outside) {
		t.Fatal("a read-only directory must not count as a project")
	}
	if got, err := l2.RemoveReadDir(outside); err != nil || len(got) != 0 {
		t.Fatalf("RemoveReadDir = %v, %v", got, err)
	}
	if l2.Readable(filepath.Join(outside, "secret"), "") {
		t.Fatal("still readable after removing")
	}
	if got := l2.All(); !slices.Equal(got, []string{filepath.Join(root, "proj")}) {
		t.Fatalf("projects changed: %v", got)
	}
}

// A folder this user cannot write into would only fail later, when the first chat tries to make its folder there
// (decision 0111: whoever moves it from another device is told at once).
func TestSetChatRootRefusesAFolderThatCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write into a read-only folder")
	}
	root, l := setup(t)
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	var ce *ChatRootError
	if err := l.SetChatRoot(locked); !errors.As(err, &ce) || !strings.Contains(err.Error(), "不能写入") {
		t.Fatalf("SetChatRoot(a folder that cannot be written) = %v, want a refusal saying so", err)
	}
	if l.ChatRoot() != "" {
		t.Fatalf("a refused chat root was kept: %q", l.ChatRoot())
	}
	if left, _ := os.ReadDir(locked); len(left) != 0 {
		t.Fatalf("checking left files behind: %v", left)
	}
	fine := filepath.Join(root, "fine")
	if err := os.Mkdir(fine, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := l.SetChatRoot(fine); err != nil {
		t.Fatalf("a folder anyone can write into was refused: %v", err)
	}
	if left, _ := os.ReadDir(fine); len(left) != 0 {
		t.Fatalf("checking left files behind in the accepted folder: %v", left)
	}
}

func TestDeviceAndProjectAgentStartupEnv(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	cfgPath := filepath.Join(root, "cfg", "config.json")

	// Empty by default.
	if got := l.DeviceAgentEnv(); len(got.Agents) != 0 {
		t.Fatalf("initial DeviceAgentEnv = %+v, want empty", got)
	}

	// Reject unknown AgentKind.
	if _, err := l.SetDeviceAgentEnv(map[protocol.AgentKind]string{"unknown": "export X=1"}); err == nil {
		t.Fatal("SetDeviceAgentEnv accepted unknown agent")
	} else {
		var ae *AgentEnvError
		if !errors.As(err, &ae) {
			t.Fatalf("want AgentEnvError, got %T: %v", err, err)
		}
	}

	// Save device defaults; whitespace-only entries are dropped.
	got, err := l.SetDeviceAgentEnv(map[protocol.AgentKind]string{
		protocol.AgentClaudeCode:  "export HTTPS_PROXY=http://127.0.0.1:7890",
		protocol.AgentAntigravity: "   \n\t ",
	})
	if err != nil {
		t.Fatalf("SetDeviceAgentEnv: %v", err)
	}
	if len(got.Agents) != 1 || got.Agents[protocol.AgentClaudeCode] != "export HTTPS_PROXY=http://127.0.0.1:7890" {
		t.Fatalf("DeviceAgentEnv = %+v", got)
	}

	// Reject invalid AgentKind on project update.
	if _, err := l.UpdateProjectSettings(protocol.UpdateProjectRequest{
		Path:            proj,
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{"bogus": {Script: "export A=1"}},
	}); err == nil {
		t.Fatal("UpdateProjectSettings accepted unknown agent")
	}

	// Update project with per-agent scripts and no_inherit; empty default entry is omitted.
	p, err := l.UpdateProjectSettings(protocol.UpdateProjectRequest{
		Path:       proj,
		Name:       "MyProj",
		InitScript: "npm ci",
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{
			protocol.AgentClaudeCode:  {Script: "export FOO=bar"},
			protocol.AgentAntigravity: {Script: "  ", NoInherit: true},
		},
	})
	if err != nil {
		t.Fatalf("UpdateProjectSettings: %v", err)
	}
	if p.AgentStartupEnv[protocol.AgentClaudeCode].Script != "export FOO=bar" || p.AgentStartupEnv[protocol.AgentClaudeCode].NoInherit {
		t.Fatalf("claude project env = %+v", p.AgentStartupEnv)
	}
	if p.AgentStartupEnv[protocol.AgentAntigravity].Script != "" || !p.AgentStartupEnv[protocol.AgentAntigravity].NoInherit {
		t.Fatalf("agy project env = %+v", p.AgentStartupEnv)
	}

	// Older client omitting AgentStartupEnv (nil map) preserves existing project agent_startup_env.
	p2, err := l.UpdateProject(proj, "Renamed", "npm ci")
	if err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	if p2.AgentStartupEnv[protocol.AgentClaudeCode].Script != "export FOO=bar" || !p2.AgentStartupEnv[protocol.AgentAntigravity].NoInherit {
		t.Fatalf("UpdateProject clobbered agent_startup_env: %+v", p2.AgentStartupEnv)
	}

	// EffectiveAgentEnv resolves device + project chaining, subpath matching, and no_inherit.
	devS, projS, pPath, noInh := l.EffectiveAgentEnv(filepath.Join(proj, "sub"), protocol.AgentClaudeCode)
	if devS != "export HTTPS_PROXY=http://127.0.0.1:7890" || projS != "export FOO=bar" || pPath != proj || noInh {
		t.Fatalf("EffectiveAgentEnv(claude) = (%q, %q, %q, %v)", devS, projS, pPath, noInh)
	}
	// Set agy device default and verify no_inherit suppresses it for proj, while outside dir still inherits it.
	if _, err := l.SetDeviceAgentEnv(map[protocol.AgentKind]string{
		protocol.AgentClaudeCode:  "export HTTPS_PROXY=http://127.0.0.1:7890",
		protocol.AgentAntigravity: "export HTTPS_PROXY=http://127.0.0.1:7891",
	}); err != nil {
		t.Fatal(err)
	}
	devS, projS, pPath, noInh = l.EffectiveAgentEnv(proj, protocol.AgentAntigravity)
	if devS != "" || projS != "" || pPath != proj || !noInh {
		t.Fatalf("EffectiveAgentEnv(agy, no_inherit) = (%q, %q, %q, %v)", devS, projS, pPath, noInh)
	}
	devS, projS, pPath, noInh = l.EffectiveAgentEnv(filepath.Join(root, "outside"), protocol.AgentAntigravity)
	if devS != "export HTTPS_PROXY=http://127.0.0.1:7891" || projS != "" || pPath != "" || noInh {
		t.Fatalf("EffectiveAgentEnv(agy, outside) = (%q, %q, %q, %v)", devS, projS, pPath, noInh)
	}

	// Persists across reload with 0600 permissions.
	l2, err := Open(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if l2.DeviceAgentEnv().Agents[protocol.AgentClaudeCode] != "export HTTPS_PROXY=http://127.0.0.1:7890" {
		t.Fatalf("reloaded DeviceAgentEnv = %+v", l2.DeviceAgentEnv())
	}
	if ps := l2.Projects(); len(ps) != 1 || ps[0].AgentStartupEnv[protocol.AgentClaudeCode].Script != "export FOO=bar" {
		t.Fatalf("reloaded Projects = %+v", ps)
	}

	// Explicit empty map clears project agent_startup_env.
	p3, err := l2.UpdateProjectSettings(protocol.UpdateProjectRequest{
		Path:            proj,
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p3.AgentStartupEnv) != 0 {
		t.Fatalf("cleared AgentStartupEnv = %+v, want empty", p3.AgentStartupEnv)
	}

	// Removing workdir drops project agent_startup_env but keeps device defaults.
	if _, err := l2.UpdateProjectSettings(protocol.UpdateProjectRequest{
		Path:            proj,
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{protocol.AgentClaudeCode: {Script: "export Z=1"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := l2.Remove(proj); err != nil {
		t.Fatal(err)
	}
	if _, err := l2.Add(proj); err != nil {
		t.Fatal(err)
	}
	if ps := l2.Projects(); len(ps[0].AgentStartupEnv) != 0 {
		t.Fatalf("re-added project kept old agent_startup_env: %+v", ps[0].AgentStartupEnv)
	}
	if l2.DeviceAgentEnv().Agents[protocol.AgentClaudeCode] != "export HTTPS_PROXY=http://127.0.0.1:7890" {
		t.Fatalf("Remove clobbered device agent_startup_env")
	}
}

func TestWorktreeRoot(t *testing.T) {
	root, l := setup(t)
	if got := l.WorktreeRoot(); got != "" {
		t.Fatalf("unset worktree root = %q", got)
	}
	want := filepath.Join(root, "outside")
	if err := l.SetWorktreeRoot(want); err != nil {
		t.Fatal(err)
	}
	again, err := Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if again.WorktreeRoot() != want || !slices.Contains(again.All(), filepath.Join(root, "proj")) {
		t.Fatalf("reopened: worktree root %q, workdirs %v", again.WorktreeRoot(), again.All())
	}
	if err := again.SetWorktreeRoot(""); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if again.WorktreeRoot() != "" || strings.Contains(string(b), "worktree_root") {
		t.Fatalf("default worktree root still set: %q, %s", again.WorktreeRoot(), b)
	}
}

func TestSetWorktreeRootRejects(t *testing.T) {
	root, l := setup(t)
	for _, dir := range []string{
		"rel/dir",
		filepath.Join(root, "missing"),
		filepath.Join(root, "outside", "secret"),
		filepath.Join(root, "proj"),
		filepath.Join(root, "proj", "sub"),
		root,
	} {
		var we *WorktreeRootError
		if err := l.SetWorktreeRoot(dir); !errors.As(err, &we) {
			t.Errorf("SetWorktreeRoot(%q) = %v, want WorktreeRootError", dir, err)
		}
	}
	if l.WorktreeRoot() != "" {
		t.Fatalf("rejected worktree root kept: %q", l.WorktreeRoot())
	}
}
