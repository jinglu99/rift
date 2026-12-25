package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"rift/internal/protocol"
)

const (
	// DefaultEnvInitTimeout bounds one startup environment script run.
	DefaultEnvInitTimeout = 30 * time.Second
	maxCapturedEnvBytes   = 1 << 20
	maxTestStderrBytes    = 4 << 10
)

// EnvInitRequest describes the device/project startup environment scripts to evaluate before launching an agent.
type EnvInitRequest struct {
	Agent         protocol.AgentKind
	Dir           string
	ProjectPath   string
	DeviceScript  string
	ProjectScript string
	Timeout       time.Duration
	// BaseEnv overrides os.Environ() when non-nil (tests).
	BaseEnv []string
	// Shell overrides $SHELL when non-empty (tests).
	Shell string
}

// EnvInitError reports a startup environment failure; Error() is always sanitized and never includes script or stderr text.
type EnvInitError struct {
	Msg      string
	ExitCode int
	TimedOut bool
	Stderr   string
}

func (e *EnvInitError) Error() string { return e.Msg }

var posixShells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "ash": true, "mksh": true,
}

func pickPOSIXShell(override string) string {
	sh := override
	if sh == "" {
		sh = os.Getenv("SHELL")
	}
	if sh != "" && posixShells[filepath.Base(sh)] {
		return sh
	}
	return "/bin/sh"
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// WithPWD returns a copy of env with PWD set to dir (when dir is non-empty).
func WithPWD(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if dir != "" {
			if k, _, _ := strings.Cut(kv, "="); k == "PWD" {
				continue
			}
		}
		out = append(out, kv)
	}
	if dir != "" {
		out = append(out, "PWD="+dir)
	}
	return out
}

// StripEnvKeys returns a copy of env with any matching keys (case-insensitive) removed.
func StripEnvKeys(env []string, keys ...string) []string {
	if len(env) == 0 || len(keys) == 0 {
		return slices.Clone(env)
	}
	drop := make(map[string]bool, len(keys))
	for _, k := range keys {
		drop[strings.ToUpper(k)] = true
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if drop[strings.ToUpper(k)] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// WithVars is env with vars in place of what it has under the same names.
func WithVars(env, vars []string) []string {
	if len(vars) == 0 {
		return env
	}
	out := make([]string, 0, len(env)+len(vars))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(vars, func(v string) bool { return strings.HasPrefix(v, k+"=") }) {
			out = append(out, kv)
		}
	}
	return append(out, vars...)
}

// PrepareEnv runs the configured startup scripts and returns the resulting process environment, or (nil, nil) when both scripts are empty.
func PrepareEnv(ctx context.Context, req EnvInitRequest) ([]string, error) {
	if strings.TrimSpace(req.DeviceScript) == "" && strings.TrimSpace(req.ProjectScript) == "" {
		return nil, nil
	}
	env, _, err := runEnvInit(ctx, req, false)
	if err != nil {
		return nil, err
	}
	return env, nil
}

// TestEnv evaluates startup scripts and returns a sanitized summary containing variable names only (never values).
func TestEnv(ctx context.Context, req EnvInitRequest) protocol.TestAgentEnvResponse {
	start := time.Now()
	base := req.BaseEnv
	if base == nil {
		base = os.Environ()
	}
	if strings.TrimSpace(req.DeviceScript) == "" && strings.TrimSpace(req.ProjectScript) == "" {
		return protocol.TestAgentEnvResponse{
			OK:        true,
			ExitCode:  0,
			ElapsedMS: time.Since(start).Milliseconds(),
		}
	}
	env, stderr, err := runEnvInit(ctx, req, true)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		resp := protocol.TestAgentEnvResponse{
			OK:        false,
			ExitCode:  -1,
			Error:     err.Error(),
			Stderr:    stderr,
			ElapsedMS: elapsed,
		}
		var ie *EnvInitError
		if errors.As(err, &ie) {
			resp.ExitCode = ie.ExitCode
			resp.TimedOut = ie.TimedOut
			if ie.Stderr != "" {
				resp.Stderr = ie.Stderr
			}
		}
		return resp
	}
	added, changed, removed := diffEnvNames(base, env)
	var warnings []string
	if req.Agent == protocol.AgentClaudeCode && envValue(env, "ANTHROPIC_BASE_URL") != "" {
		warnings = append(warnings, "检测到 ANTHROPIC_BASE_URL：Claude Code 在 OAuth 订阅模式下会忽略该变量，自定义端点请在「模型供应商」中配置。")
	}
	return protocol.TestAgentEnvResponse{
		OK:        true,
		ExitCode:  0,
		Added:     added,
		Changed:   changed,
		Removed:   removed,
		Warnings:  warnings,
		Stderr:    stderr,
		ElapsedMS: elapsed,
	}
}

type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if l.buf.Len() < l.max {
		rem := l.max - l.buf.Len()
		if len(p) > rem {
			l.buf.Write(p[:rem])
			l.truncated = true
		} else {
			l.buf.Write(p)
		}
	} else if len(p) > 0 {
		l.truncated = true
	}
	return n, nil
}

func (l *limitedBuffer) String() string {
	s := strings.TrimSpace(l.buf.String())
	if s == "" {
		return ""
	}
	if l.truncated {
		return s + "\n(stderr 已截断，最多保留 4 KB)"
	}
	return s
}

func runEnvInit(ctx context.Context, req EnvInitRequest, captureStderr bool) ([]string, string, error) {
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultEnvInitTimeout
	}
	tmpDir, err := os.MkdirTemp("", "rift-env-*")
	if err != nil {
		return nil, "", &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1}
	}
	defer os.RemoveAll(tmpDir)

	var wrapper strings.Builder
	wrapper.WriteString(`_rift_dump() {
  _rift_rc=$?
  set +a
  trap - EXIT
  if [ "$_rift_rc" -eq 0 ]; then
    unset _rift_rc
    if [ -x /usr/bin/env ]; then
      /usr/bin/env -0 >&3
    else
      env -0 >&3
    fi
    exit 0
  fi
  exit "$_rift_rc"
}
trap _rift_dump EXIT
set --
`)
	if strings.TrimSpace(req.DeviceScript) != "" {
		dp := filepath.Join(tmpDir, "device.sh")
		if err := os.WriteFile(dp, []byte(req.DeviceScript+"\n"), 0o600); err != nil {
			return nil, "", &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1}
		}
		fmt.Fprintf(&wrapper, ". %s\n_rift_s=$?\nif [ \"$_rift_s\" -ne 0 ]; then exit \"$_rift_s\"; fi\nunset _rift_s\n", shQuote(dp))
	}
	if strings.TrimSpace(req.ProjectScript) != "" {
		pp := filepath.Join(tmpDir, "project.sh")
		if err := os.WriteFile(pp, []byte(req.ProjectScript+"\n"), 0o600); err != nil {
			return nil, "", &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1}
		}
		fmt.Fprintf(&wrapper, ". %s\n_rift_s=$?\nif [ \"$_rift_s\" -ne 0 ]; then exit \"$_rift_s\"; fi\nunset _rift_s\n", shQuote(pp))
	}
	wp := filepath.Join(tmpDir, "wrapper.sh")
	if err := os.WriteFile(wp, []byte(wrapper.String()), 0o600); err != nil {
		return nil, "", &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1}
	}

	envR, envW, err := os.Pipe()
	if err != nil {
		return nil, "", &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1}
	}
	defer envR.Close()

	base := req.BaseEnv
	if base == nil {
		base = os.Environ()
	}
	childEnv := slices.Clone(base)
	if req.Agent != "" {
		childEnv = append(childEnv, "RIFT_AGENT_KIND="+string(req.Agent))
	}
	if req.ProjectPath != "" {
		childEnv = append(childEnv, "RIFT_PROJECT_PATH="+req.ProjectPath)
	}

	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell := pickPOSIXShell(req.Shell)
	cmd := exec.Command(shell, "-lc", `. "$1"`, "rift-env", wp)
	if req.Dir != "" {
		cmd.Dir = req.Dir
	}
	cmd.Env = childEnv
	cmd.Stdout = io.Discard
	var stderrBuf *limitedBuffer
	if captureStderr {
		stderrBuf = &limitedBuffer{max: maxTestStderrBytes}
		cmd.Stderr = stderrBuf
	} else {
		cmd.Stderr = io.Discard
	}
	cmd.ExtraFiles = []*os.File{envW}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		envW.Close()
		return nil, "", &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1}
	}
	envW.Close()

	type envRead struct {
		data     []byte
		overflow bool
		err      error
	}
	readCh := make(chan envRead, 1)
	go func() {
		data, rerr := io.ReadAll(io.LimitReader(envR, maxCapturedEnvBytes+1))
		overflow := len(data) > maxCapturedEnvBytes
		if overflow {
			_, _ = io.Copy(io.Discard, envR)
		}
		readCh <- envRead{data: data, overflow: overflow, err: rerr}
	}()

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	var werr error
	timedOut := false
	canceled := false
	select {
	case werr = <-waitCh:
	case <-rctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		werr = <-waitCh
		if errors.Is(rctx.Err(), context.DeadlineExceeded) {
			timedOut = true
		} else {
			canceled = true
		}
	}

	var res envRead
	select {
	case res = <-readCh:
	case <-time.After(2 * time.Second):
		envR.Close()
		res = <-readCh
	}

	stderr := ""
	if stderrBuf != nil {
		stderr = stderrBuf.String()
	}

	if timedOut {
		return nil, stderr, &EnvInitError{Msg: "Agent 启动环境初始化超时", ExitCode: -1, TimedOut: true, Stderr: stderr}
	}
	if canceled {
		return nil, stderr, &EnvInitError{Msg: "Agent 启动环境初始化已取消", ExitCode: -1, Stderr: stderr}
	}
	if werr != nil {
		var ee *exec.ExitError
		if errors.As(werr, &ee) && ee.ExitCode() >= 0 {
			return nil, stderr, &EnvInitError{
				Msg:      fmt.Sprintf("Agent 启动环境初始化失败（退出码 %d）", ee.ExitCode()),
				ExitCode: ee.ExitCode(),
				Stderr:   stderr,
			}
		}
		return nil, stderr, &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1, Stderr: stderr}
	}
	if res.err != nil || res.overflow || len(res.data) == 0 {
		return nil, stderr, &EnvInitError{Msg: "Agent 启动环境初始化没能启动", ExitCode: -1, Stderr: stderr}
	}
	parsed := parseNullEnv(res.data)
	return parsed, stderr, nil
}

var internalEnvKeys = map[string]bool{
	"_":                 true,
	"SHLVL":             true,
	"OLDPWD":            true,
	"RIFT_AGENT_KIND":   true,
	"RIFT_PROJECT_PATH": true,
}

func parseNullEnv(data []byte) []string {
	parts := bytes.Split(data, []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		kv := string(p)
		k, _, ok := strings.Cut(kv, "=")
		if !ok || k == "" || internalEnvKeys[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func envMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" || internalEnvKeys[k] || k == "PWD" {
			continue
		}
		m[k] = v
	}
	return m
}

func envValue(env []string, name string) string {
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func diffEnvNames(base, next []string) (added, changed, removed []string) {
	b := envMap(base)
	n := envMap(next)
	for k, nv := range n {
		bv, ok := b[k]
		if !ok {
			added = append(added, k)
		} else if bv != nv {
			changed = append(changed, k)
		}
	}
	for k := range b {
		if _, ok := n[k]; !ok {
			removed = append(removed, k)
		}
	}
	slices.Sort(added)
	slices.Sort(changed)
	slices.Sort(removed)
	return added, changed, removed
}
