package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

const pkg = "riftd-linux-amd64"

// source is a releases page; what it serves can change while it runs.
type source struct {
	*httptest.Server
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey

	mu    sync.Mutex
	files map[string][]byte
	hits  map[string]int
	// html answers everything with a page, as a public Wi-Fi does before logging in.
	html bool
	// hold, when set, runs halfway through a package.
	hold func(r *http.Request)
}

func newSource(t *testing.T) *source {
	t.Helper()
	s := &source{files: map[string][]byte{}, hits: map[string]int{}}
	s.pub, s.priv = testKey(t)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		b, ok := s.files[r.URL.Path]
		html, hold := s.html, s.hold
		s.mu.Unlock()
		switch {
		case html:
			_, _ = w.Write([]byte("<html>请先登录</html>"))
		case !ok:
			http.NotFound(w, r)
		case hold != nil && strings.HasPrefix(r.URL.Path, "/download/"):
			_, _ = w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			hold(r)
			_, _ = w.Write(b[len(b)/2:])
		default:
			_, _ = w.Write(b)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *source) release(version string, content []byte) {
	sum := sha256.Sum256(content)
	raw, _ := json.Marshal(Manifest{Version: version, Files: map[string]File{pkg: {Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}}})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["/latest/download/"+ManifestName] = raw
	s.files["/latest/download/"+SignatureName] = Sign(raw, s.priv)
	s.files[path(version)] = content
}

func (s *source) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *source) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

func path(version string) string { return "/download/v" + version + "/" + pkg }

func (s *source) checker(dir string) *Checker {
	return New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: dir, Asset: func(string) string { return pkg }})
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func mustCheck(t *testing.T, c *Checker) {
	t.Helper()
	if err := c.Check(context.Background(), true); err != nil {
		t.Fatal(err)
	}
}

func wantReady(t *testing.T, c *Checker, version, content string) {
	t.Helper()
	st := c.Status()
	if st.State != protocol.UpdateReady || st.Latest != version || st.Size != int64(len(content)) || st.Error != "" {
		t.Fatalf("status = %+v", st)
	}
	if b, err := os.ReadFile(st.File); err != nil || string(b) != content {
		t.Fatalf("package = %q, %v", b, err)
	}
}

func TestDownloadsANewerRelease(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	dir := filepath.Join(t.TempDir(), "update")
	c := s.checker(dir)
	mustCheck(t, c)
	wantReady(t, c, "0.1.5", "new riftd")
	d, _ := os.Stat(dir)
	f, _ := os.Stat(c.Status().File)
	if d.Mode().Perm() != 0o700 || f.Mode().Perm() != 0o600 {
		t.Errorf("modes = %v, %v", d.Mode(), f.Mode())
	}
}

func TestStaysOnTheSameOrOlderVersion(t *testing.T) {
	for _, v := range []string{"0.1.4", "0.1.3"} {
		s := newSource(t)
		s.release(v, []byte("x"))
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, pkg), []byte("left by the last update"), 0o600); err != nil {
			t.Fatal(err)
		}
		c := s.checker(dir)
		mustCheck(t, c)
		if st := c.Status(); st != (protocol.UpdateStatus{State: protocol.UpdateCurrent}) || s.count(path(v)) != 0 {
			t.Errorf("%s: status = %+v, %d downloads", v, st, s.count(path(v)))
		}
		if n := names(t, dir); len(n) != 0 {
			t.Errorf("%s: left behind %v", v, n)
		}
	}
}

func TestOffWithoutAnAddress(t *testing.T) {
	c := New(Options{Version: "0.1.4", Dir: t.TempDir(), Client: &http.Client{Transport: refuse{t}}})
	c.Run(context.Background())
	mustCheck(t, c)
	if st := c.Status(); st != (protocol.UpdateStatus{State: protocol.UpdateOff}) {
		t.Fatalf("status = %+v", st)
	}
}

// The page asking may know the device's version only as of a minute ago.
func TestStatusNamesTheRunningVersion(t *testing.T) {
	s := newSource(t)
	s.release("0.1.4", []byte("x"))
	c := s.checker(t.TempDir())
	i := NewInstaller(InstallOptions{Checker: c})
	for range 2 {
		if st := i.Status(); st.Version != "0.1.4" {
			t.Fatalf("status = %+v", st)
		}
		mustCheck(t, c)
	}
}

type refuse struct{ t *testing.T }

func (r refuse) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Errorf("asked %s", req.URL)
	return nil, errors.New("no network")
}

func TestOnlyTellsWhenItMayNotDownload(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	c := s.checker(t.TempDir())
	if err := c.Check(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if st := c.Status(); st != (protocol.UpdateStatus{State: protocol.UpdateAvailable, Latest: "0.1.5", Size: 9}) || s.count(path("0.1.5")) != 0 {
		t.Fatalf("status = %+v, %d downloads", st, s.count(path("0.1.5")))
	}
	mustCheck(t, c)
	wantReady(t, c, "0.1.5", "new riftd")
	// Once downloaded, a check that may not download has nothing left to ask for.
	if err := c.Check(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	wantReady(t, c, "0.1.5", "new riftd")
}

func TestRefusesABadPackage(t *testing.T) {
	for name, served := range map[string]string{"changed": "new r1ftd", "short": "new", "long": "new riftd and more"} {
		s := newSource(t)
		s.release("0.1.5", []byte("new riftd"))
		s.set(func() { s.files[path("0.1.5")] = []byte(served) })
		dir := t.TempDir()
		c := s.checker(dir)
		if err := c.Check(context.Background(), true); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
		if st := c.Status(); st.State != protocol.UpdateFailed || st.Error != "更新包校验没通过" || st.File != "" {
			t.Errorf("%s: status = %+v", name, st)
		}
		if n := names(t, dir); len(n) != 0 {
			t.Errorf("%s: left %v", name, n)
		}
	}
}

// A package that never ends is given up on at the size the manifest promised.
func TestStopsAtThePromisedSize(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	endless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/download/") {
			http.Redirect(w, r, s.URL+r.URL.Path, http.StatusFound)
			return
		}
		for r.Context().Err() == nil {
			if _, err := w.Write(make([]byte, 1<<16)); err != nil {
				return
			}
		}
	}))
	t.Cleanup(endless.Close)
	c := New(Options{URL: endless.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Asset: func(string) string { return pkg }})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Check(ctx, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestRefusesACaptivePortal(t *testing.T) {
	s := newSource(t)
	s.html = true
	dir := t.TempDir()
	c := s.checker(dir)
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("took a login page for a release")
	}
	if st := c.Status(); st.State != protocol.UpdateFailed || len(names(t, dir)) != 0 {
		t.Fatalf("status = %+v, files %v", st, names(t, dir))
	}
}

func TestKeepsAFinishedDownload(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	dir := t.TempDir()
	mustCheck(t, s.checker(dir))
	c := s.checker(dir)
	mustCheck(t, c)
	wantReady(t, c, "0.1.5", "new riftd")
	if n := s.count(path("0.1.5")); n != 1 {
		t.Fatalf("downloaded %d times", n)
	}
	if err := os.WriteFile(c.Status().File, []byte("new r1ftd"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustCheck(t, c)
	wantReady(t, c, "0.1.5", "new riftd")
}

func TestStaysReadyOffline(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	c := s.checker(t.TempDir())
	mustCheck(t, c)
	s.Close()
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("checked without a network")
	}
	wantReady(t, c, "0.1.5", "new riftd")
}

func TestFailsOffline(t *testing.T) {
	s := newSource(t)
	s.Close()
	c := s.checker(t.TempDir())
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("checked without a network")
	}
	if st := c.Status(); st.State != protocol.UpdateFailed || st.Error != "连不上 GitHub，稍后会再试" {
		t.Fatalf("status = %+v", st)
	}
}

func TestReplacesAnOlderDownload(t *testing.T) {
	s := newSource(t)
	dir := t.TempDir()
	c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: dir, Asset: func(v string) string { return pkg }})
	s.release("0.1.5", []byte("new riftd"))
	mustCheck(t, c)
	s.release("0.1.6", []byte("newer riftd"))
	mustCheck(t, c)
	wantReady(t, c, "0.1.6", "newer riftd")
	if n := names(t, dir); len(n) != 1 {
		t.Fatalf("kept %v", n)
	}
}

// Until the newer package is complete, the one already here can still be installed.
func TestKeepsTheOlderDownloadWhenTheNewerFails(t *testing.T) {
	s := newSource(t)
	c := s.checker(t.TempDir())
	s.release("0.1.5", []byte("new riftd"))
	mustCheck(t, c)
	s.release("0.1.6", []byte("newer riftd"))
	s.set(func() { delete(s.files, path("0.1.6")) })
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("no error")
	}
	wantReady(t, c, "0.1.5", "new riftd")
}

func TestOneDownloadAtATime(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	started, release := make(chan struct{}), make(chan struct{})
	s.hold = func(*http.Request) { close(started); <-release }
	c := s.checker(t.TempDir())
	errs := make(chan error, 2)
	go func() { errs <- c.Check(context.Background(), true) }()
	<-started
	if st := c.Status(); st.State != protocol.UpdateDownloading || st.Latest != "0.1.5" {
		t.Errorf("status = %+v", st)
	}
	go func() { errs <- c.Check(context.Background(), true) }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	wantReady(t, c, "0.1.5", "new riftd")
	if n := s.count(path("0.1.5")); n != 1 {
		t.Fatalf("downloaded %d times", n)
	}
}

// Whoever waits for another's check does not go down with it.
func TestAWaitingCheckOutlivesTheOneItWaitsFor(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	c := s.checker(t.TempDir())
	started := make(chan struct{})
	first, cancel := context.WithCancel(context.Background())
	s.hold = func(r *http.Request) { close(started); <-r.Context().Done() }
	gone, done := make(chan error, 1), make(chan error, 1)
	go func() { gone <- c.Check(first, true) }()
	<-started
	go func() { done <- c.Check(context.Background(), true) }()
	time.Sleep(50 * time.Millisecond)
	s.set(func() { s.hold = nil })
	cancel()
	if err := <-gone; err == nil {
		t.Error("the cancelled one worked")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	wantReady(t, c, "0.1.5", "new riftd")
}

// Nor does it start over a check that failed for a reason of its own, like a connection that went silent.
func TestAWaitingCheckSharesARealFailure(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Stall: 300 * time.Millisecond, Asset: func(string) string { return pkg }})
	started := make(chan struct{})
	s.hold = func(r *http.Request) { close(started); <-r.Context().Done() }
	errs := make(chan error, 2)
	go func() { errs <- c.Check(context.Background(), true) }()
	<-started
	go func() { errs <- c.Check(context.Background(), true) }()
	for range 2 {
		if err := <-errs; err == nil {
			t.Error("no error")
		}
	}
	if n := s.count(path("0.1.5")); n != 1 {
		t.Fatalf("downloaded %d times", n)
	}
}

func TestStoppedDownloadLeavesNothingUsable(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	dir := t.TempDir()
	c := s.checker(dir)
	ctx, cancel := context.WithCancel(context.Background())
	s.hold = func(r *http.Request) { cancel(); <-r.Context().Done() }
	if err := c.Check(ctx, true); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(names(t, dir), pkg) {
		t.Fatal("half a package passes for a whole one")
	}
	s.set(func() { s.hold = nil })
	mustCheck(t, c)
	wantReady(t, c, "0.1.5", "new riftd")
	if n := names(t, dir); len(n) != 1 {
		t.Fatalf("left %v", n)
	}
}

func TestNoPackageForThisDevice(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	for _, asset := range []string{"", "riftd-plan9-mips"} {
		c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Asset: func(string) string { return asset }})
		if err := c.Check(context.Background(), true); err == nil {
			t.Fatal("no error")
		}
		if st := c.Status(); st.State != protocol.UpdateFailed || st.Error != "新版本没有适合这台设备的安装包" {
			t.Errorf("%q: status = %+v", asset, st)
		}
	}
}

func TestLeavesFoldersAlone(t *testing.T) {
	s := newSource(t)
	s.release("0.1.4", []byte("x"))
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "previous.app", "Contents"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustCheck(t, s.checker(dir))
	if n := names(t, dir); !slices.Equal(n, []string{"previous.app"}) {
		t.Fatalf("kept %v", n)
	}
}

func TestSaysWhenItCannotSave(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	file := filepath.Join(t.TempDir(), "in the way")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := s.checker(file)
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("no error")
	}
	// The status goes to the owner's other devices and the web, which are not told where the device keeps things.
	if st := c.Status(); st.State != protocol.UpdateFailed || st.Error != "没能保存更新包" {
		t.Fatalf("status = %+v", st)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		return
	}
	c = s.checker(dir)
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("no error")
	}
	if st := c.Status(); st.Error != "没能保存更新包：没有写入权限" {
		t.Fatalf("status = %+v", st)
	}
}

func TestSaysTheDiskIsFull(t *testing.T) {
	err := fmt.Errorf("%w：%w", errSave, &os.PathError{Op: "write", Path: "/home/me/.rift/update/x", Err: syscall.ENOSPC})
	if got := message(err); got != "没能保存更新包：磁盘满了" {
		t.Fatalf("message = %q", got)
	}
}

// riftd starts with the computer, often before its Wi-Fi is up.
func TestRunTriesAgainSoonAfterBeingOffline(t *testing.T) {
	s := newSource(t)
	c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Every: time.Hour, Retry: time.Millisecond,
		Asset: func(string) string { return pkg }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	until(t, c, protocol.UpdateFailed)
	s.release("0.1.5", []byte("new riftd"))
	until(t, c, protocol.UpdateReady)
}

func TestRunTriesAgainSoonAfterACaptivePortal(t *testing.T) {
	s := newSource(t)
	s.html = true
	s.release("0.1.5", []byte("new riftd"))
	c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Every: time.Hour, Retry: time.Millisecond,
		Asset: func(string) string { return pkg }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	until(t, c, protocol.UpdateFailed)
	s.set(func() { s.html = false })
	until(t, c, protocol.UpdateReady)
}

// A failure that another try does not mend waits for the next regular check.
func TestRunDoesNotDownloadABadPackageOverAndOver(t *testing.T) {
	s := newSource(t)
	s.release("0.1.5", []byte("new riftd"))
	s.set(func() { s.files[path("0.1.5")] = []byte("new r1ftd") })
	c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Every: time.Hour, Retry: time.Millisecond,
		Asset: func(string) string { return pkg }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	until(t, c, protocol.UpdateFailed)
	time.Sleep(100 * time.Millisecond)
	if n := s.count(path("0.1.5")); n != 1 {
		t.Fatalf("downloaded %d times", n)
	}
}

func TestSaysItIsChecking(t *testing.T) {
	s := newSource(t)
	c := s.checker(t.TempDir())
	if st := c.Status(); st.State != protocol.UpdateChecking {
		t.Fatalf("before the first check: %+v", st)
	}
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("no error")
	}
	asked, answer := make(chan struct{}), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-answer
		http.NotFound(w, r)
	}))
	defer slow.Close()
	c.opt.URL = slow.URL
	done := make(chan error, 1)
	go func() { done <- c.Check(context.Background(), true) }()
	<-asked
	if st := c.Status(); st != (protocol.UpdateStatus{State: protocol.UpdateChecking}) {
		t.Errorf("while checking: %+v", st)
	}
	close(answer)
	<-done
	if st := c.Status(); st.State != protocol.UpdateFailed {
		t.Errorf("after: %+v", st)
	}
}

func TestGivesUpOnlyWhenNothingArrives(t *testing.T) {
	s := newSource(t)
	content := []byte(strings.Repeat("riftd ", 8))
	s.release("0.1.5", content)
	const stall = 2 * time.Second
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/download/") {
			http.Redirect(w, r, s.URL+r.URL.Path, http.StatusFound)
			return
		}
		// Slower altogether than the stall limit, never silent for as long.
		for i := range content {
			_, _ = w.Write(content[i : i+1])
			w.(http.Flusher).Flush()
			time.Sleep(stall / 24)
		}
	}))
	defer slow.Close()
	checker := func(url string) *Checker {
		return New(Options{URL: url, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Stall: stall, Asset: func(string) string { return pkg }})
	}
	c := checker(slow.URL)
	mustCheck(t, c)
	wantReady(t, c, "0.1.5", string(content))

	s.hold = func(r *http.Request) { <-r.Context().Done() }
	c = checker(s.URL)
	if err := c.Check(context.Background(), true); err == nil {
		t.Fatal("a silent download finished")
	}
	if st := c.Status(); st.State != protocol.UpdateFailed || st.Error != "连不上 GitHub，稍后会再试" {
		t.Fatalf("status = %+v", st)
	}
}

func until(t *testing.T, c *Checker, state protocol.UpdateState) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); c.Status().State != state; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waiting for %s: status = %+v", state, c.Status())
		}
	}
}

func TestRunChecksAgainAndAgain(t *testing.T) {
	s := newSource(t)
	s.release("0.1.4", []byte("x"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := New(Options{URL: s.URL, Key: s.pub, Version: "0.1.4", Dir: t.TempDir(), Every: time.Millisecond,
		Asset: func(string) string { return pkg }, AutoDownload: func() bool { return false }})
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	until(t, c, protocol.UpdateCurrent)
	s.release("0.1.5", []byte("new riftd"))
	until(t, c, protocol.UpdateAvailable)
	cancel()
	<-done
}
