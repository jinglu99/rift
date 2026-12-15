package policy

import (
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
		{protocol.PermissionAsk, "mcp__other__send_image", map[string]any{}, nil, Ask},
	} {
		got, _ := Decide(tc.mode, tc.tool, tc.input, inside, tc.always)
		if got != tc.want {
			t.Errorf("Decide(%s, %s, %v, always=%v) = %v, want %v", tc.mode, tc.tool, tc.input, tc.always, got, tc.want)
		}
	}
}

func TestConfined(t *testing.T) {
	for tool, want := range map[string]bool{"Read": true, SendImage: true, "Bash": false, "mcp__other__send_image": false, "WebFetch": false} {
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
