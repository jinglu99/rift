package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

func baseTestEnv() []string {
	return []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"HOME=" + os.TempDir(),
		"KEEP_ME=orig",
		"DROP_ME=bye",
	}
}

func TestPrepareEnvEmptyFastPath(t *testing.T) {
	env, err := PrepareEnv(context.Background(), EnvInitRequest{
		Agent:         protocol.AgentClaudeCode,
		DeviceScript:  "  \n\t ",
		ProjectScript: "",
	})
	if err != nil || env != nil {
		t.Fatalf("PrepareEnv(empty) = (%v, %v), want (nil, nil)", env, err)
	}
}

func TestPrepareEnvChainingOverrideUnsetAndStdoutIsolation(t *testing.T) {
	dir := t.TempDir()
	env, err := PrepareEnv(context.Background(), EnvInitRequest{
		Agent:         protocol.AgentClaudeCode,
		Dir:           dir,
		ProjectPath:   dir,
		Shell:         "/bin/sh",
		BaseEnv:       baseTestEnv(),
		DeviceScript:  "echo noisy-stdout-from-device\nexport HTTPS_PROXY=http://127.0.0.1:7890\nexport KEEP_ME=device\nexport ONLY_DEV=$RIFT_AGENT_KIND",
		ProjectScript: "echo noisy-stdout-from-project\nexport HTTPS_PROXY=http://10.0.0.2:8080\nexport PROJ_PATH=$RIFT_PROJECT_PATH\nunset DROP_ME\nexit 0",
	})
	if err != nil {
		t.Fatalf("PrepareEnv: %v", err)
	}
	m := envMap(env)
	if m["HTTPS_PROXY"] != "http://10.0.0.2:8080" {
		t.Fatalf("HTTPS_PROXY = %q, want project override", m["HTTPS_PROXY"])
	}
	if m["KEEP_ME"] != "device" {
		t.Fatalf("KEEP_ME = %q, want device", m["KEEP_ME"])
	}
	if m["ONLY_DEV"] != string(protocol.AgentClaudeCode) {
		t.Fatalf("ONLY_DEV = %q, want claude-code", m["ONLY_DEV"])
	}
	if m["PROJ_PATH"] != dir {
		t.Fatalf("PROJ_PATH = %q, want %q", m["PROJ_PATH"], dir)
	}
	if _, ok := m["DROP_ME"]; ok {
		t.Fatalf("DROP_ME was not unset: %v", m["DROP_ME"])
	}
	for _, kv := range env {
		if strings.Contains(kv, "noisy-stdout") {
			t.Fatalf("stdout leaked into env: %q", kv)
		}
	}
}

func TestPrepareEnvFailureAndTimeoutAreSanitized(t *testing.T) {
	secret := "SUPER_SECRET_PROXY_PASS_987654"
	_, err := PrepareEnv(context.Background(), EnvInitRequest{
		Agent:        protocol.AgentClaudeCode,
		Shell:        "/bin/sh",
		BaseEnv:      baseTestEnv(),
		DeviceScript: "echo " + secret + " >&2\nexit 7",
	})
	if err == nil {
		t.Fatal("expected failure")
	}
	if err.Error() != "Agent 启动环境初始化失败（退出码 7）" {
		t.Fatalf("error = %q", err.Error())
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in error: %q", err.Error())
	}
	var ie *EnvInitError
	if !errors.As(err, &ie) || ie.ExitCode != 7 {
		t.Fatalf("want EnvInitError exit 7, got %+v", err)
	}

	// Timeout kills the process group and reports sanitized timeout error.
	// A login shell takes a few hundred milliseconds to start on a loaded Mac, and nothing in the
	// script runs before it has, so the limit has to leave that room.
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	_, err = PrepareEnv(context.Background(), EnvInitRequest{
		Agent:        protocol.AgentClaudeCode,
		Shell:        "/bin/sh",
		BaseEnv:      baseTestEnv(),
		Timeout:      2 * time.Second,
		DeviceScript: "sleep 30 & echo $! > " + shQuote(pidFile) + "\nwait",
	})
	if err == nil || err.Error() != "Agent 启动环境初始化超时" {
		t.Fatalf("timeout error = %v", err)
	}
	rawPID, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("child pid file not written: %v", rerr)
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if perr != nil || pid <= 0 {
		t.Fatalf("invalid child pid %q: %v", string(rawPID), perr)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if kerr := syscall.Kill(pid, 0); errors.Is(kerr, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child process %d survived timeout kill", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPrepareEnvHonorsSetEAndClearsPositionalParams(t *testing.T) {
	shells := []string{"/bin/sh"}
	if _, err := os.Stat("/bin/zsh"); err == nil {
		shells = append(shells, "/bin/zsh")
	}
	for _, sh := range shells {
		// set -e inside a user script must abort on failing command instead of being disabled by `||`.
		_, err := PrepareEnv(context.Background(), EnvInitRequest{
			Agent:        protocol.AgentClaudeCode,
			Shell:        sh,
			BaseEnv:      baseTestEnv(),
			DeviceScript: "set -e\nfalse\nexport SHOULD_NOT_HAPPEN=1",
		})
		if err == nil {
			t.Fatalf("%s: expected set -e failure, got nil", sh)
		}

		// Positional parameters ($#, $1) must not leak wrapper.sh path into user scripts (e.g. nvm.sh).
		env, err := PrepareEnv(context.Background(), EnvInitRequest{
			Agent:        protocol.AgentClaudeCode,
			Shell:        sh,
			BaseEnv:      baseTestEnv(),
			DeviceScript: "if [ $# -ne 0 ] || [ -n \"${1:-}\" ]; then exit 42; fi\nset -a\nCLEAN_ARGS=1",
		})
		if err != nil {
			t.Fatalf("%s: positional params check failed: %v", sh, err)
		}
		if !slices.Contains(env, "CLEAN_ARGS=1") {
			t.Fatalf("%s: missing CLEAN_ARGS=1 in %v", sh, env)
		}
		for _, kv := range env {
			if strings.HasPrefix(kv, "_rift_") {
				t.Fatalf("%s: internal variable leaked into env: %q", sh, kv)
			}
		}
	}
}

func TestTestEnvDiffsNamesOnlyAndWarnsOnAnthropicBaseURL(t *testing.T) {
	secret := "sk-secret-value-never-returned"
	resp := TestEnv(context.Background(), EnvInitRequest{
		Agent:         protocol.AgentClaudeCode,
		Shell:         "/bin/sh",
		BaseEnv:       baseTestEnv(),
		DeviceScript:  "export HTTPS_PROXY=http://user:" + secret + "@127.0.0.1:7890\nexport ANTHROPIC_BASE_URL=https://gw.example",
		ProjectScript: "export KEEP_ME=modified\nunset DROP_ME",
	})
	if !resp.OK || resp.ExitCode != 0 {
		t.Fatalf("TestEnv failed: %+v", resp)
	}
	if !slices.Contains(resp.Added, "HTTPS_PROXY") || !slices.Contains(resp.Added, "ANTHROPIC_BASE_URL") {
		t.Fatalf("Added = %v", resp.Added)
	}
	if !slices.Contains(resp.Changed, "KEEP_ME") {
		t.Fatalf("Changed = %v", resp.Changed)
	}
	if !slices.Contains(resp.Removed, "DROP_ME") {
		t.Fatalf("Removed = %v", resp.Removed)
	}
	if len(resp.Warnings) == 0 || !strings.Contains(resp.Warnings[0], "ANTHROPIC_BASE_URL") {
		t.Fatalf("Warnings = %v", resp.Warnings)
	}
	for _, list := range [][]string{resp.Added, resp.Changed, resp.Removed, resp.Warnings} {
		for _, item := range list {
			if strings.Contains(item, secret) {
				t.Fatalf("secret leaked in TestEnv response: %q", item)
			}
		}
	}

	// Antigravity should not emit the Claude Code OAuth ANTHROPIC_BASE_URL warning.
	agyResp := TestEnv(context.Background(), EnvInitRequest{
		Agent:        protocol.AgentAntigravity,
		Shell:        "/bin/sh",
		BaseEnv:      baseTestEnv(),
		DeviceScript: "export ANTHROPIC_BASE_URL=https://gw.example",
	})
	if !agyResp.OK || len(agyResp.Warnings) != 0 {
		t.Fatalf("agy TestEnv warnings = %v, want empty", agyResp.Warnings)
	}
}

func TestTestEnvFailureCapturesTruncatedStderr(t *testing.T) {
	resp := TestEnv(context.Background(), EnvInitRequest{
		Agent:        protocol.AgentClaudeCode,
		Shell:        "/bin/sh",
		BaseEnv:      baseTestEnv(),
		DeviceScript: "echo 'missing-proxy.sh: not found' >&2\nexit 2",
	})
	if resp.OK || resp.ExitCode != 2 || resp.Error != "Agent 启动环境初始化失败（退出码 2）" {
		t.Fatalf("resp = %+v", resp)
	}
	if !strings.Contains(resp.Stderr, "missing-proxy.sh: not found") {
		t.Fatalf("stderr = %q", resp.Stderr)
	}
}

func TestWithPWDAndStripEnvKeys(t *testing.T) {
	env := []string{"PWD=/old", "ANTHROPIC_BASE_URL=https://x", "anthropic_base_url=https://y", "HTTPS_PROXY=http://p"}
	got := WithPWD(StripEnvKeys(env, "ANTHROPIC_BASE_URL"), "/new")
	if !slices.Contains(got, "PWD=/new") || slices.Contains(got, "PWD=/old") {
		t.Fatalf("WithPWD = %v", got)
	}
	if !slices.Contains(got, "HTTPS_PROXY=http://p") {
		t.Fatalf("lost HTTPS_PROXY: %v", got)
	}
	for _, kv := range got {
		if strings.Contains(strings.ToUpper(kv), "ANTHROPIC_BASE_URL") {
			t.Fatalf("ANTHROPIC_BASE_URL not stripped: %v", got)
		}
	}
}

func TestPickPOSIXShellFallback(t *testing.T) {
	if got := pickPOSIXShell("/opt/homebrew/bin/fish"); got != "/bin/sh" {
		t.Fatalf("fish fallback = %q, want /bin/sh", got)
	}
	if got := pickPOSIXShell("/bin/zsh"); got != "/bin/zsh" {
		t.Fatalf("zsh = %q, want /bin/zsh", got)
	}
}
