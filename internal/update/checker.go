package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"rift/internal/protocol"
)

const (
	defaultEvery = 6 * time.Hour
	defaultRetry = time.Minute
	defaultStall = time.Minute
	maxManifest  = 64 << 10
)

var (
	errOffline   = errors.New("连不上 GitHub，稍后会再试")
	errNoPackage = errors.New("新版本没有适合这台设备的安装包")
	errSave      = errors.New("没能保存更新包")
)

type Options struct {
	// URL is the releases page, like https://github.com/jinglu99/rift/releases; empty turns updates off.
	URL string
	Key ed25519.PublicKey
	// Version is the running one.
	Version string
	// Asset names this device's package in a release, "" when there is none.
	Asset func(version string) string
	// Dir holds the newest package and nothing else but folders, which are left alone.
	Dir    string
	Client *http.Client
	// Every is the time between checks; 0 means 6 hours.
	Every time.Duration
	// Retry is the wait after a check that got no answer, doubling up to Every; 0 means a minute.
	Retry time.Duration
	// Stall is how long a connection may stay silent before it is given up; 0 means a minute.
	Stall time.Duration
	// AutoDownload lets the timed checks download what they find; nil means yes.
	AutoDownload func() bool
}

// Checker keeps track of the newest release and has its package ready.
type Checker struct {
	opt Options

	mu sync.Mutex
	st protocol.UpdateStatus
	// pkg is what the manifest says of st.File, while the package is ready.
	pkg     File
	running *check
}

type check struct {
	done chan struct{}
	err  error
	// dropped is set when whoever asked for it gave it up.
	dropped bool
}

func New(opt Options) *Checker {
	if opt.Every == 0 {
		opt.Every = defaultEvery
	}
	if opt.Retry == 0 {
		opt.Retry = defaultRetry
	}
	if opt.Stall == 0 {
		opt.Stall = defaultStall
	}
	if opt.Client == nil {
		opt.Client = &http.Client{}
	}
	c := &Checker{opt: opt, st: protocol.UpdateStatus{State: protocol.UpdateChecking}}
	if opt.URL == "" {
		c.st.State = protocol.UpdateOff
	}
	return c
}

// message is what the owner is told of err, on other devices too: no paths, those are only logged.
func message(err error) string {
	for _, known := range []error{errOffline, errNoPackage, ErrInvalid, errDoesNotRun} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	what := errSave
	if errors.Is(err, errReplace) {
		what = errReplace
	}
	switch {
	case errors.Is(err, syscall.ENOSPC):
		return what.Error() + "：磁盘满了"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return what.Error() + "：没有写入权限"
	}
	return what.Error()
}

func (c *Checker) Status() protocol.UpdateStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
}

// Package is the downloaded version, its file and what the manifest says of it; ok is false while there is none.
func (c *Checker) Package() (version, path string, f File, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.State != protocol.UpdateReady {
		return "", "", File{}, false
	}
	return c.st.Latest, c.st.File, c.pkg, true
}

// Verified is the downloaded package after reading it once more; one that is no longer what was downloaded is dropped.
func (c *Checker) Verified() (string, error) {
	_, path, f, ok := c.Package()
	if !ok {
		return "", ErrNotReady
	}
	if !matches(path, f) {
		c.drop(path, f)
		return "", ErrInvalid
	}
	return path, nil
}

// drop throws away the package at path that should have been f and turned out to be damaged since it was downloaded; not
// a newer one that has taken its place, and its file name, in the meantime.
func (c *Checker) drop(path string, f File) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.State == protocol.UpdateReady && c.st.File == path && c.pkg == f {
		_ = os.Remove(path)
		c.st = protocol.UpdateStatus{State: protocol.UpdateFailed, Latest: c.st.Latest, Size: c.st.Size, Error: ErrInvalid.Error()}
	}
}

func (c *Checker) set(st protocol.UpdateStatus) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st = st
}

// Run checks now and then every so often until ctx ends.
func (c *Checker) Run(ctx context.Context) {
	if c.opt.URL == "" {
		return
	}
	// Timers stand still while a laptop sleeps, so the time of the next check is looked up on the wall clock.
	t := time.NewTicker(min(time.Minute, c.opt.Retry, c.opt.Every))
	defer t.Stop()
	retry := c.opt.Retry
	for {
		err := c.Check(ctx, c.opt.AutoDownload == nil || c.opt.AutoDownload())
		if err != nil && ctx.Err() == nil {
			log.Printf("检查更新：%v", err)
		}
		wait := c.opt.Every
		// Without a usable answer (no network yet, or a Wi-Fi's login page instead) the next try costs nothing. A bad
		// package would only be downloaded in vain again.
		if err != nil && (errors.Is(err, errOffline) || c.Status().Latest == "") {
			wait = min(retry, c.opt.Every)
			retry = wait * 2
		} else {
			retry = c.opt.Retry
		}
		for next := time.Now().Round(0).Add(wait); time.Now().Round(0).Before(next); {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// Check looks for a newer release and, if download is set, gets its package. Only one check runs at a time: another
// call waits for it and shares its outcome.
func (c *Checker) Check(ctx context.Context, download bool) error {
	if c.opt.URL == "" {
		return nil
	}
	for {
		c.mu.Lock()
		r := c.running
		if r == nil {
			r = &check{done: make(chan struct{})}
			c.running = r
			c.mu.Unlock()
			r.err = c.check(ctx, download)
			r.dropped = r.err != nil && ctx.Err() != nil
			c.mu.Lock()
			c.running = nil
			c.mu.Unlock()
			close(r.done)
			return r.err
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-r.done:
		}
		// That says nothing about this one.
		if r.dropped {
			continue
		}
		// The other check may have been one that was not allowed to download.
		if r.err != nil || !download || c.Status().State != protocol.UpdateAvailable {
			return r.err
		}
	}
}

func (c *Checker) check(ctx context.Context, download bool) error {
	before := c.Status()
	if before.State != protocol.UpdateReady {
		c.set(protocol.UpdateStatus{State: protocol.UpdateChecking})
	}
	st, pkg, err := c.look(ctx, download)
	if err == nil {
		// Together: a newer package can have the same file name as the one before.
		c.mu.Lock()
		c.st, c.pkg = st, pkg
		c.mu.Unlock()
		return nil
	}
	// What was downloaded earlier is still good to install.
	if before.State == protocol.UpdateReady {
		if _, statErr := os.Stat(before.File); statErr == nil {
			c.set(before)
			return err
		}
	}
	c.set(protocol.UpdateStatus{State: protocol.UpdateFailed, Latest: st.Latest, Size: st.Size, Error: message(err)})
	return err
}

// look returns the status after a check that went well; with an error, only the release it was about.
func (c *Checker) look(ctx context.Context, download bool) (protocol.UpdateStatus, File, error) {
	m, err := c.manifest(ctx)
	if err != nil {
		return protocol.UpdateStatus{}, File{}, err
	}
	if !Newer(m.Version, c.opt.Version) {
		c.clean("")
		return protocol.UpdateStatus{State: protocol.UpdateCurrent}, File{}, nil
	}
	name := c.opt.Asset(m.Version)
	f, ok := m.Files[name]
	st := protocol.UpdateStatus{Latest: m.Version, Size: f.Size}
	if !ok {
		return st, f, errNoPackage
	}
	file := filepath.Join(c.opt.Dir, name)
	if !matches(file, f) {
		if !download {
			st.State = protocol.UpdateAvailable
			return st, f, nil
		}
		st.State = protocol.UpdateDownloading
		c.set(st)
		if err := c.download(ctx, m.Version, name, f); err != nil {
			return st, f, err
		}
	}
	c.clean(name)
	st.State, st.File = protocol.UpdateReady, file
	return st, f, nil
}

func (c *Checker) manifest(ctx context.Context) (Manifest, error) {
	var parts [2][]byte
	for i, name := range []string{ManifestName, SignatureName} {
		body, err := c.get(ctx, "/latest/download/"+name)
		if err != nil {
			return Manifest{}, err
		}
		parts[i], err = io.ReadAll(io.LimitReader(body, maxManifest))
		body.Close()
		if err != nil {
			return Manifest{}, fmt.Errorf("%w：%w", errOffline, err)
		}
	}
	return Parse(parts[0], parts[1], c.opt.Key)
}

// get reads from the releases page; packages come from their own version's address, so a release published in between
// cannot mix files of two versions.
func (c *Checker) get(ctx context.Context, path string) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.opt.URL, "/")+path, nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w：%w", errOffline, err)
	}
	b := &body{cancel: cancel, stall: c.opt.Stall, silent: time.AfterFunc(c.opt.Stall, cancel)}
	resp, err := c.opt.Client.Do(req)
	if err != nil {
		b.stop()
		return nil, fmt.Errorf("%w：%w", errOffline, err)
	}
	b.ReadCloser = resp.Body
	if resp.StatusCode != http.StatusOK {
		b.Close()
		return nil, fmt.Errorf("%w：%s 返回 %d", errOffline, path, resp.StatusCode)
	}
	return b, nil
}

// body gives up a response that has stopped arriving. A slow one may take as long as it needs.
type body struct {
	io.ReadCloser
	cancel context.CancelFunc
	silent *time.Timer
	stall  time.Duration
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.silent.Reset(b.stall)
	}
	return n, err
}

func (b *body) Close() error {
	err := b.ReadCloser.Close()
	b.stop()
	return err
}

func (b *body) stop() {
	b.silent.Stop()
	b.cancel()
}

func (c *Checker) download(ctx context.Context, version, name string, f File) error {
	if err := os.MkdirAll(c.opt.Dir, 0o700); err != nil {
		return fmt.Errorf("%w：%w", errSave, err)
	}
	body, err := c.get(ctx, "/download/v"+version+"/"+name)
	if err != nil {
		return err
	}
	defer body.Close()
	part := filepath.Join(c.opt.Dir, name+".part")
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("%w：%w", errSave, err)
	}
	defer os.Remove(part)
	h := sha256.New()
	src := &reader{r: io.LimitReader(body, f.Size+1)}
	n, err := io.Copy(io.MultiWriter(out, h), src)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	switch {
	case src.err != nil:
		return fmt.Errorf("%w：%w", errOffline, src.err)
	case err != nil:
		return fmt.Errorf("%w：%w", errSave, err)
	case n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256:
		return fmt.Errorf("%w：%s", ErrInvalid, name)
	}
	if err := os.Rename(part, filepath.Join(c.opt.Dir, name)); err != nil {
		return fmt.Errorf("%w：%w", errSave, err)
	}
	return nil
}

// reader remembers its own failure, to tell a broken connection from a full disk.
type reader struct {
	r   io.Reader
	err error
}

func (r *reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}

func matches(path string, f File) bool {
	in, err := os.Open(path)
	if err != nil {
		return false
	}
	defer in.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(in, f.Size+1))
	return err == nil && n == f.Size && hex.EncodeToString(h.Sum(nil)) == f.SHA256
}

// clean removes every downloaded file but keep. What cannot be removed only takes up space.
func (c *Checker) clean(keep string) {
	es, _ := os.ReadDir(c.opt.Dir)
	for _, e := range es {
		if !e.IsDir() && e.Name() != keep {
			_ = os.Remove(filepath.Join(c.opt.Dir, e.Name()))
		}
	}
}
