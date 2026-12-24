package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	defaultEvery = 6 * time.Hour
	// checkLimit bounds one check with its download, so a stalled connection cannot hold off all later ones.
	checkLimit  = time.Hour
	maxManifest = 64 << 10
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
	// AutoDownload lets the timed checks download what they find; nil means yes.
	AutoDownload func() bool
}

// Checker keeps track of the newest release and has its package ready.
type Checker struct {
	opt Options

	mu      sync.Mutex
	st      protocol.UpdateStatus
	running *check
}

type check struct {
	done chan struct{}
	err  error
}

func New(opt Options) *Checker {
	if opt.Every == 0 {
		opt.Every = defaultEvery
	}
	if opt.Client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = 30 * time.Second
		opt.Client = &http.Client{Transport: tr}
	}
	c := &Checker{opt: opt, st: protocol.UpdateStatus{State: protocol.UpdateCurrent}}
	if opt.URL == "" {
		c.st.State = protocol.UpdateOff
	}
	return c
}

func (c *Checker) Status() protocol.UpdateStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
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
	t := time.NewTicker(c.opt.Every)
	defer t.Stop()
	for {
		if err := c.Check(ctx, c.opt.AutoDownload == nil || c.opt.AutoDownload()); err != nil && ctx.Err() == nil {
			log.Printf("检查更新：%v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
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
		// The other check may have been one that was not allowed to download.
		if r.err != nil || !download || c.Status().State != protocol.UpdateAvailable {
			return r.err
		}
	}
}

func (c *Checker) check(ctx context.Context, download bool) error {
	ctx, cancel := context.WithTimeout(ctx, checkLimit)
	defer cancel()
	before := c.Status()
	st, err := c.look(ctx, download)
	if err == nil {
		c.set(st)
		return nil
	}
	// What was downloaded earlier is still good to install.
	if before.State == protocol.UpdateReady {
		if _, statErr := os.Stat(before.File); statErr == nil {
			c.set(before)
			return err
		}
	}
	st = protocol.UpdateStatus{State: protocol.UpdateFailed, Latest: st.Latest, Size: st.Size, Error: err.Error()}
	for _, known := range []error{errOffline, errNoPackage, ErrInvalid} {
		if errors.Is(err, known) {
			st.Error = known.Error()
		}
	}
	c.set(st)
	return err
}

// look returns the status after a check that went well; with an error, only the release it was about.
func (c *Checker) look(ctx context.Context, download bool) (protocol.UpdateStatus, error) {
	m, err := c.manifest(ctx)
	if err != nil {
		return protocol.UpdateStatus{}, err
	}
	if !Newer(m.Version, c.opt.Version) {
		c.clean("")
		return protocol.UpdateStatus{State: protocol.UpdateCurrent}, nil
	}
	name := c.opt.Asset(m.Version)
	f, ok := m.Files[name]
	st := protocol.UpdateStatus{Latest: m.Version, Size: f.Size}
	if !ok {
		return st, errNoPackage
	}
	file := filepath.Join(c.opt.Dir, name)
	if !matches(file, f) {
		if !download {
			st.State = protocol.UpdateAvailable
			return st, nil
		}
		st.State = protocol.UpdateDownloading
		c.set(st)
		if err := c.download(ctx, m.Version, name, f); err != nil {
			return st, err
		}
	}
	c.clean(name)
	st.State, st.File = protocol.UpdateReady, file
	return st, nil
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.opt.URL, "/")+path, nil)
	if err != nil {
		return nil, fmt.Errorf("%w：%w", errOffline, err)
	}
	resp, err := c.opt.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w：%w", errOffline, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%w：%s 返回 %d", errOffline, path, resp.StatusCode)
	}
	return resp.Body, nil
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
