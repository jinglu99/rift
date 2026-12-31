package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"rift/internal/protocol"
)

const (
	defaultIdleCheck = time.Minute
	// tryLimit is generous since macOS scans every new program before it first runs (decision 0132).
	tryLimit   = 30 * time.Second
	tempPrefix = ".riftd-update-"
)

var (
	ErrNotReady = errors.New("还没有下载好的新版本")
	ErrNotHere  = errors.New("这台设备随桌面端更新")

	errDoesNotRun = errors.New("新版本在这台设备上运行不了")
	errReplace    = errors.New("没能替换程序")
	errBusy       = errors.New("the device has something to do again")
)

type InstallOptions struct {
	Checker *Checker
	// Program is the running riftd's file; empty when something else replaces it, like the desktop app it came in.
	Program string
	// Busy counts what a restart would cut off; while it fails nothing is installed by itself.
	Busy func() (protocol.UpdateBusy, error)
	// Hold keeps it from installing by itself a while longer for something the user should not notice being cut off; it
	// neither shows nor stands in the way of an install the user asks for.
	Hold func() bool
	// Auto lets a downloaded version install itself once the device is idle.
	Auto func() bool
	// Restart is called once, when the new program is in place.
	Restart func()
	// Every is the time between looks at whether the device is idle; 0 means a minute.
	Every time.Duration
}

// Installer puts the version a Checker downloaded in place of the running riftd.
type Installer struct {
	opt InstallOptions
	// one holds installs apart.
	one sync.Mutex

	mu sync.Mutex
	// installing is set while a version is put in place, and stays set until the restart once it is.
	installing string
	placed     bool
	// failed is why version failedOn could not be installed; it is not tried again by itself before failedAt+defaultEvery.
	failed   error
	failedOn string
	failedAt time.Time
}

func NewInstaller(opt InstallOptions) *Installer {
	if opt.Every == 0 {
		opt.Every = defaultIdleCheck
	}
	return &Installer{opt: opt}
}

// Run checks for new versions until ctx ends, and installs them when it may.
func (i *Installer) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { i.opt.Checker.Run(ctx) })
	if i.opt.Program == "" {
		return
	}
	t := time.NewTicker(i.opt.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !i.mayInstall() {
			continue
		}
		if err := i.install(ctx, true); err != nil && !errors.Is(err, errBusy) && ctx.Err() == nil {
			log.Printf("安装更新：%v", err)
		}
	}
}

func (i *Installer) mayInstall() bool {
	st := i.Status()
	return st.State == protocol.UpdateWaiting && i.idle()
}

func (i *Installer) idle() bool {
	if !i.opt.Auto() || i.opt.Hold != nil && i.opt.Hold() {
		return false
	}
	b, err := i.opt.Busy()
	return err == nil && b == (protocol.UpdateBusy{})
}

// Check looks for a newer version now. Asking for it also gives an install that failed another chance.
func (i *Installer) Check(ctx context.Context, download bool) error {
	i.mu.Lock()
	i.failed = nil
	i.mu.Unlock()
	return i.opt.Checker.Check(ctx, download)
}

func (i *Installer) Status() protocol.UpdateStatus {
	st := i.status()
	st.Version = i.opt.Checker.opt.Version
	return st
}

func (i *Installer) status() protocol.UpdateStatus {
	st := i.opt.Checker.Status()
	i.mu.Lock()
	installing, failed := i.installing, i.failed
	if i.failedOn != st.Latest || time.Now().Round(0).Sub(i.failedAt) >= defaultEvery {
		failed = nil
	}
	i.mu.Unlock()
	if installing != "" {
		return protocol.UpdateStatus{State: protocol.UpdateInstalling, Latest: installing, Size: st.Size}
	}
	if st.State != protocol.UpdateReady {
		return st
	}
	if failed != nil {
		return protocol.UpdateStatus{State: protocol.UpdateFailed, Latest: st.Latest, Size: st.Size, Error: message(failed)}
	}
	if b, err := i.opt.Busy(); err == nil && b != (protocol.UpdateBusy{}) {
		st.Busy = &b
	}
	if i.opt.Program != "" && i.opt.Auto() {
		st.State = protocol.UpdateWaiting
	}
	return st
}

// Install puts the downloaded version in place whatever the device is doing; when it returns nil, riftd is about to restart.
func (i *Installer) Install(ctx context.Context) error { return i.install(ctx, false) }

func (i *Installer) install(ctx context.Context, onlyIdle bool) error {
	if i.opt.Program == "" {
		return ErrNotHere
	}
	i.one.Lock()
	defer i.one.Unlock()
	i.mu.Lock()
	placed := i.placed
	i.mu.Unlock()
	if placed {
		return nil
	}
	version, path, f, ok := i.opt.Checker.Package()
	if !ok {
		return ErrNotReady
	}
	i.set(func() { i.installing, i.failed = version, nil })
	still := func() bool { return !onlyIdle || i.idle() }
	err := i.replace(ctx, version, path, f, still)
	switch {
	case err == nil:
		i.set(func() { i.placed = true })
		log.Printf("已换上 %s，马上重启", version)
		i.opt.Restart()
		return nil
	case errors.Is(err, errBusy), ctx.Err() != nil:
		i.set(func() { i.installing = "" })
	case errors.Is(err, ErrInvalid):
		i.opt.Checker.drop(path, f)
		i.set(func() { i.installing = "" })
	default:
		i.set(func() { i.installing, i.failed, i.failedOn, i.failedAt = "", err, version, time.Now().Round(0) })
	}
	return err
}

func (i *Installer) set(f func()) {
	i.mu.Lock()
	defer i.mu.Unlock()
	f()
}

// replace swaps the program for the package at path in one step, after checking it once more and trying it out.
func (i *Installer) replace(ctx context.Context, version, path string, f File, still func() bool) error {
	program, err := filepath.EvalSymlinks(i.opt.Program)
	if err != nil {
		return fmt.Errorf("%w：%w", errReplace, err)
	}
	dir := filepath.Dir(program)
	left, _ := filepath.Glob(filepath.Join(dir, tempPrefix+"*"))
	for _, p := range left {
		_ = os.Remove(p)
	}
	// Next to the program, so that putting it in place is a single rename.
	tmp, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return fmt.Errorf("%w：%w", errReplace, err)
	}
	defer os.Remove(tmp.Name())
	err = copyChecked(tmp, path, f)
	if err == nil {
		err = errors.Join(tmp.Chmod(0o755), tmp.Sync())
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("%w：%w", errReplace, err)
	}
	if err := try(ctx, tmp.Name(), version); err != nil {
		return fmt.Errorf("%w：%w", errDoesNotRun, err)
	}
	if !still() {
		return errBusy
	}
	if err := os.Rename(tmp.Name(), program); err != nil {
		return fmt.Errorf("%w：%w", errReplace, err)
	}
	return nil
}

func copyChecked(dst io.Writer, path string, f File) error {
	in, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w：安装包不见了", ErrInvalid)
	}
	if err != nil {
		return err
	}
	defer in.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(in, f.Size+1))
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return fmt.Errorf("%w：%s", ErrInvalid, filepath.Base(path))
	}
	return nil
}

// try runs the new program once, which finds a wrong processor or a system it does not support before it is relied on.
func try(ctx context.Context, program, version string) error {
	ctx, cancel := context.WithTimeout(ctx, tryLimit)
	defer cancel()
	for {
		cmd := exec.CommandContext(ctx, program, "version")
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
		cmd.WaitDelay = time.Second
		out, err := cmd.Output()
		// A process riftd started just now can still hold the file open for writing until it has loaded its own program.
		if errors.Is(err, syscall.ETXTBSY) && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if err != nil {
			return err
		}
		if got := strings.TrimSpace(string(out)); got != version {
			return fmt.Errorf("它说自己是 %.40q，应为 %s", got, version)
		}
		return nil
	}
}
