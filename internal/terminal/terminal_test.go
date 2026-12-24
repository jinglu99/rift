package terminal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

type logs struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *logs) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(&l.buf, format+"\n", args...)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func newManager(t *testing.T, opt Options) (*Manager, *logs) {
	t.Helper()
	lg := &logs{}
	opt.Shell, opt.ShellArgs = "/bin/bash", []string{"--noprofile", "--norc", "+H", "-i"}
	if opt.Env == nil {
		opt.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "PS1=$ ", "BASH_SILENCE_DEPRECATION_WARNING=1", "RIFT_SECRET=leak", "TERM=dumb"}
	}
	opt.Logf = lg.logf
	m := New(opt)
	t.Cleanup(func() { closeWithin(t, m) })
	return m, lg
}

func dir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// reader collects what an attachment receives and tracks the client's offset.
type reader struct {
	a   *Attachment
	pos int64
	got bytes.Buffer
}

func newReader(a *Attachment, h Hello, replay []byte) *reader {
	r := &reader{a: a, pos: h.Offset + int64(len(replay))}
	r.got.Write(replay)
	return r
}

func (r *reader) until(t *testing.T, re string) []string {
	t.Helper()
	rx := regexp.MustCompile(re)
	deadline := time.After(10 * time.Second)
	for {
		if m := rx.FindStringSubmatch(r.got.String()); m != nil {
			return m
		}
		select {
		case b := <-r.a.Out():
			r.got.Write(b)
			r.pos += int64(len(b))
		case <-r.a.Done():
			for {
				select {
				case b := <-r.a.Out():
					r.got.Write(b)
				default:
					if m := rx.FindStringSubmatch(r.got.String()); m != nil {
						return m
					}
					t.Fatalf("detached before %q; got %q", re, r.got.String())
				}
			}
		case <-deadline:
			t.Fatalf("no %q; got %q", re, r.got.String())
		}
	}
}

func attach(t *testing.T, m *Manager, task, d string) (*Attachment, Hello, *reader) {
	t.Helper()
	a, h, replay, err := m.Attach(task, d, 80, 24, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	return a, h, newReader(a, h, replay)
}

func write(t *testing.T, a *Attachment, s string) {
	t.Helper()
	if err := a.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
}

func gone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("process %d is still running", pid)
}

func pidOf(t *testing.T, r *reader, name string) int {
	t.Helper()
	n, err := strconv.Atoi(r.until(t, name+`=(\d+)`)[1])
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestStartsInProjectDirWithCleanEnv(t *testing.T) {
	m, _ := newManager(t, Options{})
	d := dir(t)
	a, _, r := attach(t, m, "t_1", d)
	write(t, a, "echo \"CWD=$(pwd)\" R=${RIFT_SECRET:-none} T=$TERM\n")
	r.until(t, regexp.QuoteMeta("CWD="+d)+` R=none T=xterm-256color`)
}

func TestShellEnv(t *testing.T) {
	cases := []struct {
		in, want []string
	}{
		{[]string{"A=1", "RIFT_TOKEN=x", "TERM=dumb"}, []string{"A=1", "TERM=xterm-256color", "COLORTERM=truecolor", "LANG=en_US.UTF-8"}},
		{[]string{"LANG=zh_CN.UTF-8"}, []string{"LANG=zh_CN.UTF-8", "TERM=xterm-256color", "COLORTERM=truecolor"}},
	}
	for _, c := range cases {
		if got := shellEnv(c.in); !slices.Equal(got, c.want) {
			t.Errorf("shellEnv(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestResize(t *testing.T) {
	m, _ := newManager(t, Options{})
	a, _, r := attach(t, m, "t_1", dir(t))
	write(t, a, "echo S=$(stty size)\n")
	// Wait for the prompt as well: in the instant between such a command's output and its prompt, macOS
	// (with bash's job control on) puts a size change straight back to the old one.
	r.until(t, `(?s)S=24 80.*\$ $`)
	if err := a.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]uint16{{0, 10}, {10, 0}, {2000, 10}} {
		if err := a.Resize(bad[0], bad[1]); err != nil {
			t.Fatal(err)
		}
	}
	write(t, a, "echo Z=$(stty size)\n")
	r.until(t, `Z=40 120`)
}

func TestReattachReplaysFromOffset(t *testing.T) {
	m, _ := newManager(t, Options{})
	d := dir(t)
	a, h, r := attach(t, m, "t_1", d)
	write(t, a, "echo FIRST\"\"MARK\n")
	r.until(t, `FIRSTMARK\r?\n`)
	write(t, a, "sleep 0.5; echo LATER\"\"MARK\n")
	time.Sleep(100 * time.Millisecond)
	for len(a.Out()) > 0 {
		b := <-a.Out()
		r.pos += int64(len(b))
		r.got.Write(b)
	}
	since := r.pos
	a.Detach()
	time.Sleep(time.Second)

	b, h2, replay, err := m.Attach("t_1", d, 80, 24, h.SessionID, since)
	if err != nil {
		t.Fatal(err)
	}
	if h2.SessionID != h.SessionID || h2.Restarted || h2.Truncated || h2.Offset != since {
		t.Fatalf("hello = %+v, want same session from %d", h2, since)
	}
	r2 := newReader(b, h2, replay)
	r2.until(t, `LATERMARK`)
	if strings.Contains(r2.got.String(), "FIRSTMARK") {
		t.Fatalf("replayed output from before the offset: %q", r2.got.String())
	}
}

func TestNewClientReplacesOld(t *testing.T) {
	m, _ := newManager(t, Options{})
	d := dir(t)
	a, _, _ := attach(t, m, "t_1", d)
	b, _, _ := attach(t, m, "t_1", d)
	select {
	case <-a.Done():
	case <-time.After(time.Second):
		t.Fatal("old client still attached")
	}
	if replaced, _, _ := a.Ended(); !replaced {
		t.Fatal("old client not told it was replaced")
	}
	if err := a.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("old client write = %v", err)
	}
	if err := b.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownSessionIsRestarted(t *testing.T) {
	m, _ := newManager(t, Options{})
	_, h, _, err := m.Attach("t_1", dir(t), 80, 24, "term_gone", 99)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Restarted || h.Offset != 0 {
		t.Fatalf("hello = %+v", h)
	}
}

func TestBufferKeepsOnlyTheEnd(t *testing.T) {
	m, _ := newManager(t, Options{Buffer: 1024})
	d := dir(t)
	a, _, r := attach(t, m, "t_1", d)
	write(t, a, "for i in $(seq 1 400); do echo line$i; done; echo DONE\"\"MARK\n")
	r.until(t, `DONEMARK`)
	a.Detach()
	_, h, replay, err := m.Attach("t_1", d, 80, 24, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Truncated || h.Offset == 0 || len(replay) > 1024 || !bytes.Contains(replay, []byte("DONEMARK")) {
		t.Fatalf("hello = %+v, replay %d bytes", h, len(replay))
	}
}

func TestShellExitEndsTerminal(t *testing.T) {
	m, _ := newManager(t, Options{})
	d := dir(t)
	a, h, _ := attach(t, m, "t_1", d)
	write(t, a, "exit 3\n")
	select {
	case <-a.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("still attached after exit")
	}
	if _, exited, code := a.Ended(); !exited || code != 3 {
		t.Fatalf("exited = %v code = %d", exited, code)
	}
	_, h2, _, err := m.Attach("t_1", d, 80, 24, h.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if h2.SessionID == h.SessionID || !h2.Restarted {
		t.Fatalf("hello after exit = %+v", h2)
	}
}

func TestCloseEndsShellAndItsJobs(t *testing.T) {
	m, _ := newManager(t, Options{})
	a, _, r := attach(t, m, "t_1", dir(t))
	write(t, a, "sleep 1000 & echo JOB=$!; echo SH=$$\n")
	job := pidOf(t, r, "JOB")
	sh := pidOf(t, r, "SH")
	a.Close()
	gone(t, sh)
	gone(t, job)
	if err := a.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("write after close = %v", err)
	}
}

// bash on Linux exits on SIGHUP without passing it to its jobs, so riftd hangs up the session itself;
// a process that left with setsid is not chased (decision 0058).
func TestCloseHangsUpJobsTheShellDoesNotForward(t *testing.T) {
	lg := &logs{}
	away := `perl -e 'use POSIX; fork and exit; setsid; print "AWAY=$$\n"; exec "sleep", "1000"'`
	script := "set -m; sleep 1000 & echo JOB=$!; " + away + "; trap 'exit 0' HUP; echo READY; while :; do sleep 0.1; done"
	m := New(Options{Shell: "/bin/bash", ShellArgs: []string{"--noprofile", "--norc", "-c", script},
		Env: []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}, Logf: lg.logf})
	t.Cleanup(func() { closeWithin(t, m) })
	a, _, r := attach(t, m, "t_1", dir(t))
	job := pidOf(t, r, "JOB")
	left := pidOf(t, r, "AWAY")
	t.Cleanup(func() { _ = syscall.Kill(left, syscall.SIGKILL) })
	r.until(t, "READY")
	a.Close()
	gone(t, job)
	if err := syscall.Kill(left, 0); err != nil {
		t.Fatalf("a process that left the session was killed: %v", err)
	}
}

func TestCloseKillsShellIgnoringHangup(t *testing.T) {
	m, _ := newManager(t, Options{Grace: 200 * time.Millisecond})
	a, _, r := attach(t, m, "t_1", dir(t))
	write(t, a, "trap '' HUP; echo SH=$$\n")
	sh := pidOf(t, r, "SH")
	m.CloseTask("t_1")
	gone(t, sh)
}

func TestIdleTerminalIsClosed(t *testing.T) {
	m, _ := newManager(t, Options{Idle: 200 * time.Millisecond})
	a, _, r := attach(t, m, "t_1", dir(t))
	write(t, a, "echo SH=$$\n")
	sh := pidOf(t, r, "SH")
	a.Detach()
	gone(t, sh)
}

func TestReattachStopsIdleTimer(t *testing.T) {
	m, _ := newManager(t, Options{Idle: 300 * time.Millisecond})
	d := dir(t)
	a, h, r := attach(t, m, "t_1", d)
	write(t, a, "echo SH=$$\n")
	sh := pidOf(t, r, "SH")
	a.Detach()
	if _, _, _, err := m.Attach("t_1", d, 80, 24, h.SessionID, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if err := syscall.Kill(sh, 0); err != nil {
		t.Fatalf("attached terminal was closed: %v", err)
	}
}

func TestTooManyTerminals(t *testing.T) {
	starts := 0
	m, _ := newManager(t, Options{MaxTotal: 1, Start: func(cmd *exec.Cmd, size *pty.Winsize) (*os.File, error) {
		starts++
		return pty.StartWithAttrs(cmd, size, &syscall.SysProcAttr{Setsid: true, Setctty: true})
	}})
	d := dir(t)
	attach(t, m, "t_1", d)
	attach(t, m, "t_1", d)
	if _, _, _, err := m.Attach("t_2", d, 80, 24, "", 0); !errors.Is(err, ErrTooMany) {
		t.Fatalf("second terminal: %v", err)
	}
	if starts != 1 {
		t.Fatalf("started %d shells, want 1", starts)
	}
}

func TestStartFailure(t *testing.T) {
	m := New(Options{Shell: "/nonexistent/shell", Logf: func(string, ...any) {}})
	if _, _, _, err := m.Attach("t_1", t.TempDir(), 80, 24, "", 0); err == nil {
		t.Fatal("started a missing shell")
	}
}

func TestOutputNeverLogged(t *testing.T) {
	m, lg := newManager(t, Options{})
	a, _, r := attach(t, m, "t_1", dir(t))
	write(t, a, "echo SECRET\"\"OUTPUT_7f3a; echo SECRET_INPUT_c41e > /dev/null\n")
	r.until(t, `SECRETOUTPUT_7f3a`)
	a.Close()
	m.Close()
	got := lg.String()
	if !strings.Contains(got, "terminal: task=t_1 opened") || !strings.Contains(got, "closed exit=") {
		t.Fatalf("missing open/close log lines: %q", got)
	}
	for _, s := range []string{"SECRET", "echo"} {
		if strings.Contains(got, s) {
			t.Fatalf("log has terminal content %q: %q", s, got)
		}
	}
}

// closeWithin fails instead of hanging when a shell survives Close.
func closeWithin(t *testing.T, m *Manager) {
	done := make(chan struct{})
	go func() { m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Error("terminals still running 15s after Close")
	}
}

func TestAttachCommandRunsOnlyThatCommand(t *testing.T) {
	m, _ := newManager(t, Options{})
	d := dir(t)
	argv := []string{"/bin/sh", "-c", `printf 'code? '; read c; echo "got $c in $PWD"; exit 4`}
	a, h, replay, err := m.AttachCommand("login:claude", argv, nil, d, 80, 24, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newReader(a, h, replay)
	r.until(t, `code\? `)
	b, _, replay2, err := m.AttachCommand("login:claude", argv, nil, d, 80, 24, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if replaced, _, _ := a.Ended(); !replaced {
		t.Fatal("a second opener did not take the same command over")
	}
	r2 := newReader(b, Hello{}, replay2)
	write(t, b, "abc\n")
	r2.until(t, "got abc in "+regexp.QuoteMeta(d))
	select {
	case <-b.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("still attached after the command exited")
	}
	if _, exited, code := b.Ended(); !exited || code != 4 {
		t.Fatalf("exited = %v code = %d", exited, code)
	}
}

func TestAttachCommandWithBaseEnvReplacesBaseAndKeepsExtras(t *testing.T) {
	m := New(Options{Env: []string{"PATH=/usr/bin:/bin", "DROPPED_VAR=old"}})
	defer m.Close()
	d := t.TempDir()
	base := []string{"PATH=/usr/bin:/bin", "HTTPS_PROXY=http://127.0.0.1:7890"}
	extra := []string{"LOGIN_EXTRA=1"}
	a, _, replay, err := m.AttachCommandWithBaseEnv("login-env", []string{"/bin/sh", "-c", `printf 'P=%s E=%s D=%s T=%s\n' "$HTTPS_PROXY" "$LOGIN_EXTRA" "$DROPPED_VAR" "$TERM"`}, base, extra, d, 80, 24, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newReader(a, Hello{}, replay)
	r.until(t, `P=http://127\.0\.0\.1:7890 E=1 D= T=xterm-256color`)
}

func TestRunningCountsOpenTerminals(t *testing.T) {
	m, _ := newManager(t, Options{})
	if n := m.Running(); n != 0 {
		t.Fatalf("%d running before any was opened", n)
	}
	a, _, _ := attach(t, m, "t_1", dir(t))
	attach(t, m, "t_2", dir(t))
	if n := m.Running(); n != 2 {
		t.Fatalf("%d running, want 2", n)
	}
	// Closing the window leaves the shell and what it runs; only its end counts.
	a.Detach()
	if n := m.Running(); n != 2 {
		t.Fatalf("%d running after a window closed, want 2", n)
	}
	m.CloseTask("t_1")
	for end := time.Now().Add(30 * time.Second); m.Running() != 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d running, want 1", m.Running())
		}
	}
}
