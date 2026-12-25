package envrun

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

const token, value = "task-token-0123456789", "acme-secret-value"

// riftd is a stand-in for riftd's socket; it answers status and body to a caller with the task's token.
func riftd(t *testing.T, status int, body any) string {
	t.Helper()
	return riftdSeeing(t, status, body, func(*http.Request) {})
}

func riftdSeeing(t *testing.T, status int, body any, see func(*http.Request)) string {
	t.Helper()
	// macOS caps unix socket paths at 104 bytes; t.TempDir is too deep.
	dir, err := os.MkdirTemp("", "renv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.URL.Path != "/v1/agent/env" {
			t.Errorf("asked %s as %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		see(r)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return taskFile(t, sock)
}

func taskFile(t *testing.T, sock string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"rift": map[string]any{
		"command": "/x/riftd", "args": []string{"mcp", "--socket", sock}, "env": map[string]string{"RIFT_AGENT_TOKEN": token}}}})
	p := filepath.Join(t.TempDir(), "t.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func run(t *testing.T, file, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	code = Run(args, Options{TaskFile: file, Environ: append(os.Environ(), "TOKEN=from outside"), Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errs})
	return code, out.String(), errs.String()
}

func sh(script string) []string { return []string{"TOKEN", "--", "sh", "-c", script} }

func TestRun(t *testing.T) {
	f := riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"TOKEN": value}})
	if code, out, errs := run(t, f, "", sh(`echo "got $TOKEN"; echo "err $TOKEN" >&2; test "$TOKEN" = `+value)...); code != 0 || out != "got [TOKEN]\n" || errs != "err [TOKEN]\n" {
		t.Errorf("= %d %q %q", code, out, errs)
	}
	if code, _, _ := run(t, f, "", sh("exit 7")...); code != 7 {
		t.Errorf("exit 7 came back as %d", code)
	}
	if code, out, _ := run(t, f, "piped in", sh("cat")...); code != 0 || out != "piped in" {
		t.Errorf("stdin = %d %q", code, out)
	}
	if code, _, _ := run(t, f, "", sh("kill -TERM $$")...); code != 128+int(syscall.SIGTERM) {
		t.Errorf("a killed command came back as %d", code)
	}
	if code, _, errs := run(t, f, "", "TOKEN", "--", "no-such-program-here"); code != 127 || !strings.Contains(errs, "no-such-program-here") {
		t.Errorf("a missing program = %d %q", code, errs)
	}
	if _, out, _ := run(t, f, "", sh("env")...); strings.Contains(out, token) || strings.Contains(out, value) || strings.Contains(out, "from outside") {
		t.Errorf("the command's environment shows %q", out)
	}
}

func TestRunRefuses(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	touch := sh("touch " + marker)
	ok := riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"TOKEN": value}})
	for name, tc := range map[string]struct {
		file string
		args []string
		says string
	}{
		"no arguments":    {ok, nil, "用法"},
		"no command":      {ok, []string{"TOKEN", "--"}, "用法"},
		"no dashes":       {ok, []string{"TOKEN", "touch", marker}, "用法"},
		"no names":        {ok, []string{"--", "touch", marker}, "用法"},
		"outside a task":  {"", touch, "Rift 的任务里"},
		"file is gone":    {filepath.Join(t.TempDir(), "x"), touch, "Rift 的任务里"},
		"riftd is down":   {taskFile(t, "/nowhere/s"), touch, "连不上 Rift"},
		"not approved":    {riftd(t, 403, protocol.ErrorResponse{Error: "用户还没有批准"}), touch, "用户还没有批准"},
		"no value here":   {riftd(t, 404, protocol.ErrorResponse{Error: "这台设备没有 TOKEN 的值"}), touch, "这台设备没有 TOKEN 的值"},
		"one is missing":  {riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"OTHER": value}}), touch, "TOKEN"},
		"answer not ours": {riftd(t, 200, "?"), touch, "看不懂"},
	} {
		code, out, errs := run(t, tc.file, "", tc.args...)
		if code != 125 || out != "" || !strings.Contains(errs, tc.says) || strings.Contains(errs, value) || strings.Contains(errs, token) {
			t.Errorf("%s = %d %q %q", name, code, out, errs)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s: the command ran", name)
		}
	}
}

func TestList(t *testing.T) {
	f := riftd(t, 200, protocol.AgentEnvList{Vars: []protocol.EnvVarRef{{Name: "TOKEN", Note: "查数用", HasValue: true}, {Name: "AWAY", Devices: []string{"Work"}}}})
	code, out, _ := run(t, f, "", "--list")
	if code != 0 || !strings.Contains(out, "TOKEN\t可以使用\t查数用\n") || !strings.Contains(out, "AWAY\t这台设备没有值，Work 上有") {
		t.Errorf("list = %d %q", code, out)
	}
	if code, out, _ := run(t, riftd(t, 200, protocol.AgentEnvList{}), "", "--list"); code != 0 || !strings.Contains(out, "没有环境变量") {
		t.Errorf("empty list = %d %q", code, out)
	}
}

func TestSignalsReachTheCommand(t *testing.T) {
	f := riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"TOKEN": value}})
	ready := filepath.Join(t.TempDir(), "ready")
	go func() {
		for range 500 {
			if _, err := os.Stat(ready); err == nil {
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if code, out, _ := run(t, f, "", sh(`trap 'echo stopping; exit 3' TERM; touch `+ready+`; while :; do sleep 0.05; done`)...); code != 3 || out != "stopping\n" {
		t.Errorf("= %d %q", code, out)
	}
}

func TestReturnsWhenGrandchildKeepsPipe(t *testing.T) {
	f := riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"TOKEN": value}})
	begin := time.Now()
	code, out, _ := run(t, f, "", sh("sleep 60 & echo started")...)
	if took := time.Since(begin); code != 0 || out != "started\n" || took > 20*time.Second {
		t.Errorf("= %d %q after %v", code, out, took)
	}
}

func TestInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bin")
	for _, exe := range []string{"/old/riftd", "/new/riftd", "/new/riftd"} {
		if err := Install(dir, exe); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(filepath.Join(dir, Name)); err != nil || got != exe {
			t.Errorf("link = %q, %v, want %q", got, err, exe)
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v", fi.Mode().Perm())
	}
}

func TestHelp(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		if code, out, errs := run(t, "", "", arg); code != 0 || !strings.Contains(out, "用法") || !strings.Contains(out, "--set") || errs != "" {
			t.Errorf("%s = %d %q %q", arg, code, out, errs)
		}
	}
}

func TestSet(t *testing.T) {
	var got protocol.AgentSaveEnvRequest
	saving := func(status int, body any) string {
		return riftdSeeing(t, status, body, func(r *http.Request) {
			if r.Method != http.MethodPut {
				t.Errorf("saved with %s", r.Method)
			}
			got = protocol.AgentSaveEnvRequest{}
			_ = json.NewDecoder(r.Body).Decode(&got)
		})
	}
	code, out, errs := run(t, saving(200, struct{}{}), value+"\n", "--set", "TOKEN", "--note", "推代码")
	if code != 0 || got != (protocol.AgentSaveEnvRequest{Name: "TOKEN", Note: "推代码", Value: value}) || !strings.Contains(out, "已保存 TOKEN") || strings.Contains(out+errs, value) {
		t.Errorf("= %d %q %q, sent %+v", code, out, errs, got)
	}
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		says  string
	}{
		"nothing piped in": {" \n", []string{"--set", "TOKEN"}, "没有读到值"},
		"no name":          {value, []string{"--set"}, "用法"},
		"a bad name":       {value, []string{"--set", "A-B"}, "用法"},
		"value as a word":  {"", []string{"--set", "TOKEN", value}, "用法"},
		"note without one": {value, []string{"--set", "TOKEN", "--note"}, "用法"},
	} {
		if code, out, errs := run(t, saving(200, struct{}{}), tc.stdin, tc.args...); code != 125 || !strings.Contains(errs, tc.says) || strings.Contains(out+errs, value) {
			t.Errorf("%s = %d %q %q", name, code, out, errs)
		}
	}
	if code, out, errs := run(t, saving(403, protocol.ErrorResponse{Error: "用户还没有批准"}), value, "--set", "TOKEN"); code != 125 || !strings.Contains(errs, "还没有批准") || strings.Contains(out+errs, value) {
		t.Errorf("refused = %d %q %q", code, out, errs)
	}
}

// slowReader takes its time over each piece, as a loop reading lines does.
type slowWriter struct {
	bytes.Buffer
	each time.Duration
}

func (w *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(w.each)
	return w.Buffer.Write(p)
}

func TestSlowReaderGetsEverything(t *testing.T) {
	defer func(d time.Duration) { pipeGrace = d }(pipeGrace)
	pipeGrace = 300 * time.Millisecond
	f := riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"TOKEN": value}})
	out := &slowWriter{each: 200 * time.Millisecond}
	var errs bytes.Buffer
	code := Run(sh("head -c 300000 /dev/zero | tr '\\0' x"), Options{TaskFile: f, Environ: os.Environ(), Stdin: strings.NewReader(""), Stdout: out, Stderr: &errs})
	if code != 0 || out.Len() != 300000 {
		t.Errorf("= %d with %d of 300000 bytes, %q", code, out.Len(), errs.String())
	}
}

func TestPlainIsNotHidden(t *testing.T) {
	f := riftd(t, 200, protocol.AgentEnvResponse{Values: map[string]string{"TOKEN": value, "DB_HOST": "db.example.com"}, Plain: []string{"DB_HOST"}})
	code, out, _ := run(t, f, "", "TOKEN", "DB_HOST", "--", "sh", "-c", `echo "$DB_HOST $TOKEN"`)
	if code != 0 || out != "db.example.com [TOKEN]\n" {
		t.Errorf("= %d %q", code, out)
	}
}
