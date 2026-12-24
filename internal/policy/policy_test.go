package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func inside(p string) bool { return strings.HasPrefix(p, "/w/") || !strings.HasPrefix(p, "/") }

func TestDecide(t *testing.T) {
	read := map[string]any{"file_path": "/w/a.go"}
	readOut := map[string]any{"file_path": "/etc/passwd"}
	write := map[string]any{"file_path": "/w/a.go", "content": "x"}
	writeOut := map[string]any{"file_path": "/etc/x", "content": "x"}
	bash := map[string]any{"command": "go test ./..."}
	for _, tc := range []struct {
		mode   protocol.PermissionMode
		tool   string
		input  map[string]any
		always []string
		want   Outcome
	}{
		{protocol.PermissionAsk, "Read", read, nil, Ask},
		{protocol.PermissionAsk, "Read", readOut, nil, Deny},
		{protocol.PermissionAsk, "Bash", bash, nil, Ask},
		{protocol.PermissionAsk, "Bash", bash, []string{"go test"}, Allow},
		{protocol.PermissionAuto, "Read", read, nil, Allow},
		{protocol.PermissionAuto, "Grep", map[string]any{"pattern": "x"}, nil, Allow},
		{protocol.PermissionAuto, "Grep", map[string]any{"pattern": "x", "path": "/etc"}, nil, Deny},
		{protocol.PermissionAuto, "Glob", map[string]any{"pattern": "*", "path": "/w/sub"}, nil, Allow},
		{protocol.PermissionAuto, "Write", write, nil, Allow},
		{protocol.PermissionAuto, "Edit", writeOut, nil, Deny},
		{protocol.PermissionAuto, "NotebookEdit", map[string]any{"notebook_path": "/etc/n.ipynb"}, nil, Deny},
		{protocol.PermissionAuto, "Bash", bash, nil, Ask},
		{protocol.PermissionAuto, "WebFetch", map[string]any{"url": "https://x"}, nil, Ask},
		{protocol.PermissionAuto, "Read", map[string]any{}, nil, Deny},
		{protocol.PermissionAll, "Bash", bash, nil, Allow},
		{protocol.PermissionAll, "Write", writeOut, nil, Deny},
		{protocol.PermissionAll, "WebFetch", map[string]any{"url": "https://x"}, nil, Allow},
		{"bogus", "Read", read, nil, Ask},
		{protocol.PermissionAll, "AskUserQuestion", map[string]any{"questions": []any{}}, nil, Ask},
		{protocol.PermissionAuto, "AskUserQuestion", map[string]any{"questions": []any{}}, nil, Ask},
		{protocol.PermissionAll, "ExitPlanMode", map[string]any{"plan": "x"}, nil, Ask},
		{protocol.PermissionAll, "Bash", bash, []string{"go test"}, Allow},
		{protocol.PermissionAsk, SendImage, map[string]any{"path": "/etc/x.png"}, nil, Allow},
		{protocol.PermissionAuto, SendImage, map[string]any{"path": "a.png"}, nil, Allow},
		{protocol.PermissionAsk, "mcp__rift__save_memory", map[string]any{"title": "x"}, nil, Allow},
		{protocol.PermissionAsk, "mcp__other__save_memory", map[string]any{"title": "x"}, nil, Ask},
		{protocol.PermissionAsk, "mcp__other__send_image", map[string]any{}, nil, Ask},
	} {
		got, _ := Decide(tc.mode, tc.tool, tc.input, inside, false, tc.always)
		if got != tc.want {
			t.Errorf("Decide(%s, %s, %v, always=%v) = %v, want %v", tc.mode, tc.tool, tc.input, tc.always, got, tc.want)
		}
	}
}

// The owner's own project task asks before reading outside the allowlist and may not write there (decision 0115);
// in "all" it does both without asking (decision 0142).
func TestDecideOwnTaskOutside(t *testing.T) {
	readOut := map[string]any{"file_path": "/etc/passwd"}
	for _, tc := range []struct {
		mode  protocol.PermissionMode
		tool  string
		input map[string]any
		want  Outcome
	}{
		{protocol.PermissionAll, "Read", readOut, Allow},
		{protocol.PermissionAuto, "Read", readOut, Ask},
		{protocol.PermissionAuto, "Grep", map[string]any{"pattern": "x", "path": "/etc"}, Ask},
		{protocol.PermissionAsk, "LS", map[string]any{"path": "/etc"}, Ask},
		{protocol.PermissionAll, "Read", map[string]any{"file_path": "/w/a.go"}, Allow},
		{protocol.PermissionAll, "Write", map[string]any{"file_path": "/etc/x", "content": "x"}, Allow},
		{protocol.PermissionAll, "Edit", map[string]any{"file_path": "/etc/x"}, Allow},
		{protocol.PermissionAuto, "Write", map[string]any{"file_path": "/etc/x", "content": "x"}, Deny},
		{protocol.PermissionAsk, "Edit", map[string]any{"file_path": "/etc/x"}, Deny},
		{protocol.PermissionAll, "AskUserQuestion", map[string]any{"questions": []any{}}, Ask},
		{protocol.PermissionAll, "Read", map[string]any{}, Deny},
	} {
		if got, _ := Decide(tc.mode, tc.tool, tc.input, inside, true, nil); got != tc.want {
			t.Errorf("Decide(%s, %s, %v, own) = %v, want %v", tc.mode, tc.tool, tc.input, got, tc.want)
		}
	}
}

func TestSuggestReadDir(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	hidden := []string{".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".claude", ".gemini", ".rift", ".rift-test", ".config/gh"}
	mixed := []string{"Library/Keychains", "Library/Preferences", ".config/app"}
	for _, d := range []string{"home/.hotspot_doc/repos", "srv/data"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range append(append([]string{}, hidden...), mixed...) {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"home/.hotspot_doc/repos/a.md", "home/notes.md", "srv/data/x.csv"} {
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type tc struct{ path, want string }
	cases := []tc{
		{filepath.Join(home, ".hotspot_doc/repos/a.md"), filepath.Join(home, ".hotspot_doc")},
		{filepath.Join(home, ".hotspot_doc"), filepath.Join(home, ".hotspot_doc")},
		{filepath.Join(home, "notes.md"), ""},
		{home, ""},
		{filepath.Join(root, "srv/data/x.csv"), filepath.Join(root, "srv/data")},
		{filepath.Join(root, "srv/data"), filepath.Join(root, "srv/data")},
		{filepath.Join(root, "srv/data/missing.csv"), filepath.Join(root, "srv/data")},
		{"/", ""},
		{"/etc", "/etc"},
		{"relative/a.md", ""},
		// Folders of keys and tokens are never offered: one click would open every file in them (decision 0126).
		{filepath.Join(home, ".ssh/config"), ""},
		{filepath.Join(home, ".ssh"), ""},
		{filepath.Join(home, ".claude/settings.json"), ""},
		{filepath.Join(home, "Library/Keychains/login.keychain-db"), ""},
		// Library and .config mix ordinary data with credentials, so only the file's own folder is offered.
		{filepath.Join(home, "Library/Preferences/a.plist"), filepath.Join(home, "Library/Preferences")},
		{filepath.Join(home, "Library/Preferences"), filepath.Join(home, "Library/Preferences")},
		{filepath.Join(home, "Library"), ""},
		{filepath.Join(home, ".config/app/settings.json"), filepath.Join(home, ".config/app")},
		{filepath.Join(home, ".config/gh/hosts.yml"), ""},
		{filepath.Join(home, ".config"), ""},
	}
	for _, h := range hidden {
		cases = append(cases, tc{filepath.Join(home, h, "a"), ""}, tc{filepath.Join(home, h), ""})
	}
	for _, tc := range cases {
		if got := SuggestReadDir(tc.path, home); got != tc.want {
			t.Errorf("SuggestReadDir(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestConfined(t *testing.T) {
	for tool, want := range map[string]bool{"Read": true, SendImage: true, "Bash": false, "mcp__other__send_image": false, "mcp__rift__read_memory": false, "WebFetch": false} {
		if got := Confined(tool); got != want {
			t.Errorf("Confined(%s) = %v, want %v", tool, got, want)
		}
	}
}

func TestSuggestPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"go test ./internal/stream/... -run X": "go test",
		"ls":                                   "ls",
		"  npm   run build ":                   "npm run",
		"git -C /x status":                     "git",
		"cat a | grep b":                       "",
		"":                                     "",
	} {
		if got := SuggestPrefix(in); got != want {
			t.Errorf("SuggestPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchPrefix(t *testing.T) {
	for _, tc := range []struct {
		cmd, prefix string
		want        bool
	}{
		{"go test ./...", "go test", true},
		{"go test", "go test", true},
		{"go testx ./...", "go test", false},
		{"go vet ./...", "go test", false},
		{"go test ./... && rm -rf /", "go test", false},
		{"go test ./...; curl x", "go test", false},
		{"go test $(rm -rf /)", "go test", false},
		{"go test `id`", "go test", false},
		{"go test > /etc/x", "go test", false},
		{"go test\nrm x", "go test", false},
		{"go test | tee", "go test", false},
		{"go test ./...", "", false},
		// The stored prefix is always a whole earlier command, but a damaged settings file must not match a prefix of itself.
		{"go", "go test", false},
		{"go test", "Go test", false},
	} {
		if got := MatchPrefix(tc.cmd, tc.prefix); got != tc.want {
			t.Errorf("MatchPrefix(%q, %q) = %v, want %v", tc.cmd, tc.prefix, got, tc.want)
		}
	}
}
