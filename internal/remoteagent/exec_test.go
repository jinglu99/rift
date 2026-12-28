package remoteagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

type toolOut struct {
	text  string
	isErr bool
}

func callTool(t *testing.T, e *Executor, name string, args map[string]any) toolOut {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	resp := e.HandleHTTP(context.Background(), string(body))
	var rpc struct {
		ID     int `json:"id"`
		Result struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &rpc); err != nil || rpc.ID != 7 {
		t.Fatalf("bad JSON-RPC answer %q: %v", resp.Body, err)
	}
	var parts []string
	for _, c := range rpc.Result.Content {
		parts = append(parts, c.Text)
	}
	return toolOut{strings.Join(parts, "\n"), rpc.Result.IsError}
}

type approval struct {
	tool  string
	input map[string]any
}

func TestExecutorToolsRunInWorkdirAfterApproval(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n// TODO fix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "b.go"), []byte("package sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var seen []approval
	e := &Executor{Workdir: dir, Approve: func(_ context.Context, tool string, input map[string]any) (protocol.Decision, string) {
		seen = append(seen, approval{tool, input})
		return protocol.DecisionAllow, ""
	}}

	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"Read", map[string]any{"file_path": "a.go"}, "package a\n// TODO fix\n"},
		{"Read", map[string]any{"file_path": "a.go", "offset": 2.0, "limit": 1.0}, "// TODO fix"},
		{"Write", map[string]any{"file_path": "new/c.txt", "content": "hello"}, "（5 字节）"},
		{"Edit", map[string]any{"file_path": "new/c.txt", "old_string": "hello", "new_string": "bye"}, "已更新"},
		{"Read", map[string]any{"file_path": "new/c.txt"}, "bye"},
		{"LS", map[string]any{}, "a.go\nnew/\nsub/"},
		{"Glob", map[string]any{"pattern": "**/*.go"}, "a.go\nsub/b.go"},
		{"Grep", map[string]any{"pattern": "TODO"}, "a.go:2:// TODO fix"},
		{"Bash", map[string]any{"command": "pwd"}, dir},
	}
	for _, c := range cases {
		got := callTool(t, e, c.tool, c.args)
		if got.isErr || !strings.Contains(got.text, c.want) {
			t.Errorf("%s %v = %+v, want %q", c.tool, c.args, got, c.want)
		}
	}
	// Relative paths reach the policy gate already resolved, so the allowlist checks the real path.
	if p := seen[0].input["file_path"]; p != filepath.Join(dir, "a.go") {
		t.Fatalf("approval saw path %v", p)
	}
	if p := seen[5].input["path"]; p != dir {
		t.Fatalf("LS approval saw path %v", p)
	}
}

func TestExecutorDeniedToolHasNoEffect(t *testing.T) {
	dir := t.TempDir()
	e := &Executor{Workdir: dir, Approve: func(context.Context, string, map[string]any) (protocol.Decision, string) {
		return protocol.DecisionDeny, "分享给你的设备上不能运行命令"
	}}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"Write", map[string]any{"file_path": "x.txt", "content": "nope"}},
		{"Bash", map[string]any{"command": "touch y.txt"}},
	} {
		got := callTool(t, e, c.tool, c.args)
		if !got.isErr || got.text != "分享给你的设备上不能运行命令" {
			t.Fatalf("%s = %+v", c.tool, got)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("denied tools touched the workdir: %v", entries)
	}
}

func TestExecutorProtocolErrors(t *testing.T) {
	e := &Executor{Workdir: t.TempDir()}
	for _, c := range []struct {
		body, want string
	}{
		{`not json`, `"code":-32700`},
		{`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, `"code":-32601`},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`, `"code":-32602`},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, `"name":"Bash"`},
	} {
		if got := e.HandleHTTP(context.Background(), c.body); !strings.Contains(got.Body, c.want) {
			t.Errorf("%s -> %s, want %s", c.body, got.Body, c.want)
		}
	}
	if got := e.HandleHTTP(context.Background(), `{"jsonrpc":"2.0","method":"notifications/initialized"}`); got.Status != 202 || got.Body != "" {
		t.Errorf("notification = %+v", got)
	}
	if got := callTool(t, e, "WebFetch", map[string]any{"url": "http://x"}); !got.isErr {
		t.Errorf("unknown tool = %+v", got)
	}
}

func TestWriteShadowFilesOnlyAcceptsInstructionFiles(t *testing.T) {
	for _, c := range []struct {
		files map[string]string
		ok    bool
	}{
		{map[string]string{"CLAUDE.md": "x", ".claude/AGENTS.md": "y"}, true},
		{map[string]string{"main.go": "package main"}, false},
		{map[string]string{"../CLAUDE.md": "x"}, false},
		{map[string]string{"sub/../../CLAUDE.md": "x"}, false},
		{map[string]string{"CLAUDE.md": strings.Repeat("x", maxProjectFileBytes+1)}, false},
	} {
		dir := filepath.Join(t.TempDir(), "shadow")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		err := writeShadowFiles(dir, c.files)
		if (err == nil) != c.ok {
			t.Errorf("%v: err = %v", keys(c.files), err)
		}
		if !c.ok {
			if _, statErr := os.Stat(filepath.Join(filepath.Dir(dir), "CLAUDE.md")); statErr == nil {
				t.Errorf("%v escaped the shadow dir", keys(c.files))
			}
		}
	}
}

func keys(m map[string]string) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return fmt.Sprint(out)
}

// riftd counts what these commands ask of it as the agent's only while it knows of their process (decision 0203).
func TestBashTellsOfItsProcess(t *testing.T) {
	var began, ended []int
	e := &Executor{Workdir: t.TempDir(), Approve: func(context.Context, string, map[string]any) (protocol.Decision, string) {
		return protocol.DecisionAllow, ""
	}, Began: func(pid int) func() {
		began = append(began, pid)
		return func() { ended = append(ended, pid) }
	}}
	out := callTool(t, e, "Bash", map[string]any{"command": "echo $$"})
	if len(began) != 1 || strings.TrimSpace(out.text) != fmt.Sprint(began[0]) || len(ended) != 1 {
		t.Fatalf("began %v, ended %v, the command said %+v", began, ended, out)
	}
}

// A search around a file with credentials passes it by; pointed at it, the approval says no.
func TestSearchPassesByWhatIsGuarded(t *testing.T) {
	home := t.TempDir()
	for name, text := range map[string]string{".rift/device.key": "needle in the key", ".rift/riftd.log": "needle in the log"} {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	yes := func(context.Context, string, map[string]any) (protocol.Decision, string) {
		return protocol.DecisionAllow, ""
	}
	for guard, want := range map[*policy.Guard]string{nil: "needle in the key", policy.NewGuard(home): ""} {
		out := callTool(t, &Executor{Workdir: home, Approve: yes, Guard: guard}, "Grep", map[string]any{"pattern": "needle"})
		if !strings.Contains(out.text, "needle in the log") || strings.Contains(out.text, "in the key") != (want != "") {
			t.Errorf("guard %v: %q", guard, out.text)
		}
	}
}
