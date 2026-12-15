package terminal

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Without a shell of its own the terminal runs the user's login shell as a login shell.
func TestDefaultShellIsTheLoginShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/ksh")
	m := New(Options{Logf: func(string, ...any) {}})
	if m.opt.Shell != "/bin/ksh" || !slices.Equal(m.opt.ShellArgs, []string{"-l"}) {
		t.Fatalf("shell = %q %q", m.opt.Shell, m.opt.ShellArgs)
	}
	t.Setenv("SHELL", "")
	if m := New(Options{Logf: func(string, ...any) {}}); m.opt.Shell == "" || !slices.Equal(m.opt.ShellArgs, []string{"-l"}) {
		t.Fatalf("shell without $SHELL = %q %q", m.opt.Shell, m.opt.ShellArgs)
	}
	// On Linux the shell comes from the account's entry when the environment does not say.
	if runtime.GOOS == "linux" {
		if sh := passwdShell(); sh != "" {
			if _, err := os.Stat(sh); err != nil {
				t.Errorf("passwdShell = %q: %v", sh, err)
			}
		}
	}
}

// A terminal that is closing is replaced by a fresh one instead of refusing the request.
func TestAttachWhileClosingStartsAFreshTerminal(t *testing.T) {
	// The old shell ignores the hang-up, so it stays in the manager for Grace after being closed.
	m, _ := newManager(t, Options{Grace: 3 * time.Second})
	d := dir(t)
	a, h, r := attach(t, m, "t_1", d)
	write(t, a, "trap '' HUP; echo SH=$$\n")
	sh := pidOf(t, r, "SH")
	t.Cleanup(func() { _ = syscall.Kill(sh, syscall.SIGKILL) })
	a.Close()

	// The client says which terminal it knew, and is told that this one is another.
	b, h2, replay, err := m.Attach("t_1", d, 80, 24, h.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	r2 := newReader(b, h2, replay)
	if h2.SessionID == h.SessionID || !h2.Restarted || len(replay) != 0 {
		t.Fatalf("hello while the old terminal is closing = %+v replay %q, old = %s", h2, replay, h.SessionID)
	}
	write(t, b, "echo NEW=$$\n")
	if got := pidOf(t, r2, "NEW"); got == sh {
		t.Fatal("still on the closing shell")
	}
	// The old shell is gone for good once the grace period ends.
	gone(t, sh)
}

// Whatever the shell wrote just before exiting is still delivered before the terminal ends, and a job that keeps
// the terminal's output open does not keep the session open: the reader gets a moment, then the terminal ends
// with the shell's exit code.
func TestShellExitIsNotHeldByOutputThatStaysOpen(t *testing.T) {
	lg := &logs{}
	// A pipe stands in for the terminal and the test keeps its writing end open, as a background job would.
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pw.Close() })
	m := New(Options{Shell: "/bin/sh", ShellArgs: []string{"-c", "exit 7"}, Logf: lg.logf,
		Start: func(cmd *exec.Cmd, _ *pty.Winsize) (*os.File, error) {
			cmd.Stdout, cmd.Stderr = pw, pw
			if err := cmd.Start(); err != nil {
				return nil, err
			}
			return pr, nil
		}})
	t.Cleanup(func() { closeWithin(t, m) })
	started := time.Now()
	a, _, r := attach(t, m, "t_1", dir(t))
	// The shell has exited by now; its last words reach the reader a moment later.
	time.Sleep(100 * time.Millisecond)
	if _, err := pw.Write([]byte("last words\n")); err != nil {
		t.Fatal(err)
	}
	r.until(t, "last words")
	select {
	case <-a.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the shell exited but the terminal stayed open while its output was still held open")
	}
	if _, exited, code := a.Ended(); !exited || code != 7 {
		t.Fatalf("ended = exited %v code %d, want exit code 7", exited, code)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatalf("the terminal ended %v after the shell exited", time.Since(started))
	}
	if _, _, _, err := m.Attach("t_1", dir(t), 80, 24, "", 0); err != nil {
		t.Fatalf("a new terminal after the shell exited: %v", err)
	}
}

// Leaving twice, or after another client took over, does nothing to the client that is attached now.
func TestDetachIsHarmlessWhenRepeatedOrStale(t *testing.T) {
	m, _ := newManager(t, Options{Idle: time.Hour})
	d := dir(t)
	a, _, _ := attach(t, m, "t_1", d)
	b, _, r := attach(t, m, "t_1", d)
	a.Detach()
	if err := b.Write([]byte("echo STILL=$$\n")); err != nil {
		t.Fatalf("the current client was detached by a stale one: %v", err)
	}
	pidOf(t, r, "STILL")
	b.Detach()
	b.Detach()
	for _, err := range []error{b.Write([]byte("x")), b.Resize(100, 30)} {
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("after detaching = %v, want ErrClosed", err)
		}
	}
	if _, ok := <-b.Done(); ok {
		t.Fatal("Done still open after detaching")
	}
	// Resizing to nothing, or to something absurd, is ignored rather than passed to the terminal.
	if err := b.Resize(0, 0); err != nil {
		t.Fatalf("resize to nothing = %v", err)
	}
}
