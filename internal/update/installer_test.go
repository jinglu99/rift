package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

const oldProgram = "#!/bin/sh\necho 0.1.4\n"

func saying(version string) string { return "#!/bin/sh\necho " + version + "\n" }

// rig is an installed riftd with a release to update to.
type rig struct {
	*source
	i        *Installer
	c        *Checker
	dir      string // of the program
	program  string
	restarts atomic.Int32

	mu   sync.Mutex
	busy protocol.UpdateBusy
	err  error
	auto bool
}

func newRig(t *testing.T, content string) *rig {
	t.Helper()
	r := &rig{source: newSource(t), dir: t.TempDir()}
	r.program = filepath.Join(r.dir, "riftd")
	if err := os.WriteFile(r.program, []byte(oldProgram), 0o755); err != nil {
		t.Fatal(err)
	}
	r.release("0.1.5", []byte(content))
	r.c = r.checker(filepath.Join(t.TempDir(), "update"))
	r.i = NewInstaller(r.options())
	return r
}

func (r *rig) options() InstallOptions {
	return InstallOptions{Checker: r.c, Program: r.program, Every: 5 * time.Millisecond, Restart: func() { r.restarts.Add(1) },
		Auto: func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.auto },
		Busy: func() (protocol.UpdateBusy, error) { r.mu.Lock(); defer r.mu.Unlock(); return r.busy, r.err }}
}

func (r *rig) with(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
}

func (r *rig) installed(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(r.program)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (r *rig) download(t *testing.T) {
	t.Helper()
	if err := r.i.Check(context.Background(), true); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) kept(t *testing.T, why string) {
	t.Helper()
	if got := r.installed(t); got != oldProgram {
		t.Errorf("%s: program = %q", why, got)
	}
	if n := r.restarts.Load(); n != 0 {
		t.Errorf("%s: restarted %d times", why, n)
	}
	if n := names(t, r.dir); len(n) != 1 {
		t.Errorf("%s: left %v", why, n)
	}
}

func (r *rig) run(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.i.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func (r *rig) reaches(t *testing.T, state protocol.UpdateState) protocol.UpdateStatus {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		st := r.i.Status()
		if st.State == state {
			return st
		}
		if time.Now().After(end) {
			t.Fatalf("waiting for %s: status = %+v", state, st)
		}
	}
}

func TestInstallReplacesTheProgram(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.download(t)
	if st := r.i.Status(); st.State != protocol.UpdateReady || st.Latest != "0.1.5" {
		t.Fatalf("status = %+v", st)
	}
	// Left by an update that was cut off.
	if err := os.WriteFile(filepath.Join(r.dir, ".riftd-update-1"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.i.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := r.installed(t); got != saying("0.1.5") {
		t.Fatalf("program = %q", got)
	}
	st, _ := os.Stat(r.program)
	if st.Mode().Perm() != 0o755 || r.restarts.Load() != 1 || len(names(t, r.dir)) != 1 {
		t.Fatalf("mode %v, %d restarts, files %v", st.Mode(), r.restarts.Load(), names(t, r.dir))
	}
	if st := r.i.Status(); st.State != protocol.UpdateInstalling || st.Latest != "0.1.5" {
		t.Fatalf("until the restart: %+v", st)
	}
}

func TestInstallKeepsTheOldProgram(t *testing.T) {
	for name, content := range map[string]string{
		"another version":        saying("0.1.6"),
		"fails":                  "#!/bin/sh\necho 0.1.5\nexit 3\n",
		"not for this processor": "\x7fELF not really",
	} {
		r := newRig(t, content)
		r.download(t)
		if err := r.i.Install(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
		r.kept(t, name)
		if st := r.i.Status(); st.State != protocol.UpdateFailed || st.Latest != "0.1.5" || st.Error != "新版本在这台设备上运行不了" {
			t.Errorf("%s: status = %+v", name, st)
		}
	}
}

func TestInstallRefusesADamagedPackage(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.download(t)
	file := r.i.Status().File
	if err := os.WriteFile(file, []byte(strings.Replace(saying("0.1.5"), "echo", "evil", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.i.Install(context.Background()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	r.kept(t, "damaged")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the damaged package is still there: %v", err)
	}
	if st := r.i.Status(); st.State != protocol.UpdateFailed || st.Error != "更新包校验没通过" {
		t.Fatalf("status = %+v", st)
	}
	r.download(t)
	if err := r.i.Install(context.Background()); err != nil || r.installed(t) != saying("0.1.5") {
		t.Fatalf("after downloading again: %v", err)
	}
}

func TestInstallSaysWhenItMayNotWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	r := newRig(t, saying("0.1.5"))
	r.download(t)
	if err := os.Chmod(r.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(r.dir, 0o700) })
	if err := r.i.Install(context.Background()); err == nil {
		t.Fatal("no error")
	}
	r.kept(t, "read-only")
	if st := r.i.Status(); st.State != protocol.UpdateFailed || st.Error != "没能替换程序：没有写入权限" {
		t.Fatalf("status = %+v", st)
	}
}

func TestInstallThroughASymlink(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	link := filepath.Join(t.TempDir(), "riftd")
	if err := os.Symlink(r.program, link); err != nil {
		t.Fatal(err)
	}
	opt := r.options()
	opt.Program = link
	r.i = NewInstaller(opt)
	r.download(t)
	if err := r.i.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(link); err != nil || to != r.program || r.installed(t) != saying("0.1.5") {
		t.Fatalf("link → %q (%v), program %q", to, err, r.installed(t))
	}
}

func TestInstallNeedsAPackageAndItsOwnProgram(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	if err := r.i.Install(context.Background()); !errors.Is(err, ErrNotReady) {
		t.Fatalf("nothing downloaded: %v", err)
	}
	r.download(t)
	opt := r.options()
	opt.Program = ""
	r.auto, r.busy = true, protocol.UpdateBusy{Tasks: 1}
	i := NewInstaller(opt)
	if err := i.Install(context.Background()); !errors.Is(err, ErrNotHere) {
		t.Fatalf("inside the desktop app: %v", err)
	}
	// The desktop app asks here before it replaces itself.
	if st := i.Status(); st.State != protocol.UpdateReady || st.Busy == nil || st.Busy.Tasks != 1 {
		t.Fatalf("status = %+v", st)
	}
	r.kept(t, "not this riftd's to replace")
}

func TestInstallOnce(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.download(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := r.i.Install(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := r.restarts.Load(); n != 1 {
		t.Fatalf("restarted %d times", n)
	}
}

func TestWaitsUntilIdle(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.auto = true
	r.busy = protocol.UpdateBusy{Tasks: 1}
	r.run(t)
	r.reaches(t, protocol.UpdateWaiting)
	kinds := reflect.TypeFor[protocol.UpdateBusy]()
	for i := range kinds.NumField() {
		var b protocol.UpdateBusy
		reflect.ValueOf(&b).Elem().Field(i).SetInt(1)
		r.with(func() { r.busy = b })
		time.Sleep(30 * time.Millisecond)
		if st := r.i.Status(); st.State != protocol.UpdateWaiting || st.Busy == nil || *st.Busy != b {
			t.Fatalf("%s: status = %+v", kinds.Field(i).Name, st)
		}
		r.kept(t, kinds.Field(i).Name)
	}
	r.with(func() { r.busy, r.err = protocol.UpdateBusy{}, errors.New("database is locked") })
	time.Sleep(30 * time.Millisecond)
	r.kept(t, "cannot tell")
	r.with(func() { r.err = nil })
	r.reaches(t, protocol.UpdateInstalling)
	for end := time.Now().Add(30 * time.Second); r.restarts.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never restarted")
		}
	}
	if got := r.installed(t); got != saying("0.1.5") {
		t.Fatalf("program = %q", got)
	}
}

// What only holds an update back is not shown, and does not stand in the way of the user.
func TestHeldUpdateWaitsButNotForTheUser(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.auto = true
	hold := true
	opt := r.options()
	opt.Hold = func() bool { r.mu.Lock(); defer r.mu.Unlock(); return hold }
	r.i = NewInstaller(opt)
	r.run(t)
	r.reaches(t, protocol.UpdateWaiting)
	time.Sleep(30 * time.Millisecond)
	r.kept(t, "held")
	if st := r.i.Status(); st.Busy != nil {
		t.Errorf("status = %+v", st)
	}
	if err := r.i.Install(context.Background()); err != nil || r.installed(t) != saying("0.1.5") {
		t.Errorf("the user asked for it: %v", err)
	}

	r = newRig(t, saying("0.1.5"))
	r.auto = true
	opt = r.options()
	opt.Hold = func() bool { return false }
	r.i = NewInstaller(opt)
	r.run(t)
	for end := time.Now().Add(30 * time.Second); r.restarts.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never installed once it was over")
		}
	}
}

// What starts while the new program is being tried out is not cut off either.
func TestLooksAgainRightBeforeReplacing(t *testing.T) {
	flag := filepath.Join(t.TempDir(), "tried")
	r := newRig(t, "#!/bin/sh\ntouch "+flag+"\nsleep 1\necho 0.1.5\n")
	r.auto = true
	r.run(t)
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(flag); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the new program was never tried")
		}
	}
	r.with(func() { r.busy = protocol.UpdateBusy{Tasks: 1} })
	r.reaches(t, protocol.UpdateWaiting)
	time.Sleep(1500 * time.Millisecond)
	r.kept(t, "a task started meanwhile")
	if st := r.i.Status(); st.State != protocol.UpdateWaiting {
		t.Fatalf("status = %+v", st)
	}
}

func TestManualWaitsForTheUser(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.run(t)
	r.reaches(t, protocol.UpdateReady)
	time.Sleep(50 * time.Millisecond)
	r.kept(t, "manual")
	r.with(func() { r.busy = protocol.UpdateBusy{Terminals: 1} })
	if st := r.i.Status(); st.State != protocol.UpdateReady || st.Busy == nil || st.Busy.Terminals != 1 {
		t.Fatalf("status = %+v", st)
	}
	// The user has been told, and wants it now.
	if err := r.i.Install(context.Background()); err != nil || r.restarts.Load() != 1 {
		t.Fatalf("on request: %v, %d restarts", err, r.restarts.Load())
	}
}

func TestSwitchingToManualWhileWaiting(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.auto, r.busy = true, protocol.UpdateBusy{Tasks: 1}
	r.run(t)
	r.reaches(t, protocol.UpdateWaiting)
	r.with(func() { r.auto = false })
	r.with(func() { r.busy = protocol.UpdateBusy{} })
	time.Sleep(50 * time.Millisecond)
	r.kept(t, "switched to manual")
	if st := r.i.Status(); st.State != protocol.UpdateReady {
		t.Fatalf("status = %+v", st)
	}
	r.with(func() { r.auto = true })
	r.reaches(t, protocol.UpdateInstalling)
}

func TestDoesNotRetryAFailedInstallEveryMinute(t *testing.T) {
	tries := filepath.Join(t.TempDir(), "tries")
	r := newRig(t, "#!/bin/sh\necho x >> "+tries+"\nexit 1\n")
	r.auto = true
	r.run(t)
	r.reaches(t, protocol.UpdateFailed)
	count := func() int { b, _ := os.ReadFile(tries); return strings.Count(string(b), "x") }
	time.Sleep(100 * time.Millisecond)
	if n := count(); n != 1 {
		t.Fatalf("tried %d times", n)
	}
	r.download(t)
	for end := time.Now().Add(30 * time.Second); count() != 2; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("asked to check again, tried %d times", count())
		}
	}
	// A fixed release is a new version, and gets its own chance.
	r.release("0.1.6", []byte(saying("0.1.6")))
	if err := r.c.Check(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	r.reaches(t, protocol.UpdateInstalling)
}

// The packages of two versions have the same file name; only the damaged one goes.
func TestDropKeepsANewerPackage(t *testing.T) {
	r := newRig(t, saying("0.1.5"))
	r.download(t)
	_, path, old, _ := r.c.Package()
	r.release("0.1.6", []byte(saying("0.1.6")))
	r.download(t)
	r.c.drop(path, old)
	if st := r.c.Status(); st.State != protocol.UpdateReady || st.Latest != "0.1.6" {
		t.Fatalf("status = %+v", st)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != saying("0.1.6") {
		t.Fatalf("package = %q, %v", b, err)
	}
}
