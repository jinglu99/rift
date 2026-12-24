package mobilenode

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/update"
)

const apk = "the new app"

// releases serves 0.1.5 with an app for the phone, and counts what is asked for.
func releases(t *testing.T) (update.Options, *atomic.Int32) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(apk))
	name := update.PhoneAsset("0.1.5")
	raw, _ := json.Marshal(update.Manifest{Version: "0.1.5", Files: map[string]update.File{name: {Size: int64(len(apk)), SHA256: hex.EncodeToString(sum[:])}}})
	files := map[string][]byte{"/latest/download/" + update.ManifestName: raw, "/latest/download/" + update.SignatureName: update.Sign(raw, priv),
		"/download/v0.1.5/" + name: []byte(apk)}
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if b, ok := files[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(s.Close)
	return update.Options{URL: s.URL, Key: pub, Version: "0.1.4"}, &hits
}

type phone struct {
	*Node
	t   *testing.T
	dir string
}

func startPhone(t *testing.T, o update.Options) *phone {
	t.Helper()
	p := &phone{t: t, dir: t.TempDir()}
	n, err := Start(context.Background(), Options{DataDir: p.dir, Name: "phone", Platform: "android/arm64", Updates: o})
	if err != nil {
		t.Fatal(err)
	}
	p.Node = n
	t.Cleanup(func() { _ = n.Close() })
	return p
}

func (p *phone) ask(method, path, body string, auth bool) (int, protocol.UpdateStatus) {
	p.t.Helper()
	req, _ := http.NewRequest(method, p.URL()+path, strings.NewReader(body))
	if auth {
		req.Header.Set("Authorization", "Local "+p.Secret())
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var st protocol.UpdateStatus
	_ = json.Unmarshal(raw, &st)
	return resp.StatusCode, st
}

func (p *phone) until(state protocol.UpdateState) protocol.UpdateStatus {
	p.t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		code, st := p.ask("GET", "/v1/update", "", true)
		if code == http.StatusOK && st.State == state {
			return st
		}
		if time.Now().After(end) {
			p.t.Fatalf("waiting for %s: %d %+v", state, code, st)
		}
	}
}

// Nobody is logged in here: an app too old to log in must be able to update all the same.
func TestPhoneDownloadsTheNewApp(t *testing.T) {
	o, _ := releases(t)
	p := startPhone(t, o)
	st := p.until(protocol.UpdateReady)
	if st.Version != "0.1.4" || st.Latest != "0.1.5" || st.Size != int64(len(apk)) || st.File != "" {
		t.Fatalf("status = %+v", st)
	}
	file, err := p.UpdatePackage()
	if err != nil || filepath.Dir(file) != filepath.Join(p.dir, "update") {
		t.Fatalf("package = %s, %v", file, err)
	}
	if b, _ := os.ReadFile(file); string(b) != apk {
		t.Fatalf("package = %q", b)
	}
	if err := os.WriteFile(file, []byte("the evil ap"), 0o600); err != nil {
		t.Fatal(err)
	}
	if file, err := p.UpdatePackage(); !errors.Is(err, update.ErrInvalid) {
		t.Fatalf("a damaged package = %s, %v", file, err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("it is still there")
	}
}

func TestPhoneAsksBeforeUsingUpTheUsersData(t *testing.T) {
	o, _ := releases(t)
	metered := true
	o.AutoDownload = func() bool { return !metered }
	p := startPhone(t, o)
	if st := p.until(protocol.UpdateAvailable); st.Latest != "0.1.5" || st.Size != int64(len(apk)) {
		t.Fatalf("status = %+v", st)
	}
	if _, err := p.UpdatePackage(); !errors.Is(err, update.ErrNotReady) {
		t.Fatalf("package before it was downloaded: %v", err)
	}
	// Looking again is not a yes either.
	if code, st := p.ask("POST", "/v1/update/check", "", true); code != http.StatusAccepted || st.State != protocol.UpdateChecking {
		t.Fatalf("check = %d %+v", code, st)
	}
	p.until(protocol.UpdateAvailable)
	if code, _ := p.ask("POST", "/v1/update/check", `{"download":true}`, true); code != http.StatusAccepted {
		t.Fatalf("download = %d", code)
	}
	p.until(protocol.UpdateReady)
}

func TestPhoneUpdatesAreOffAndLocked(t *testing.T) {
	o, hits := releases(t)
	p := startPhone(t, update.Options{Version: "0.1.4", Key: o.Key})
	if code, st := p.ask("POST", "/v1/update/check", `{"download":true}`, true); code != http.StatusAccepted || st.State != protocol.UpdateOff {
		t.Fatalf("check = %d %+v", code, st)
	}
	for _, r := range [][2]string{{"GET", "/v1/update"}, {"POST", "/v1/update/check"}} {
		if code, _ := p.ask(r[0], r[1], "", false); code != http.StatusUnauthorized {
			t.Errorf("%s %s without the secret = %d", r[0], r[1], code)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("asked the releases page %d times", hits.Load())
	}
}

func TestPhoneStopsCheckingOnceClosed(t *testing.T) {
	o, hits := releases(t)
	o.Every = 5 * time.Millisecond
	p := startPhone(t, o)
	p.until(protocol.UpdateReady)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	n := hits.Load()
	time.Sleep(100 * time.Millisecond)
	if hits.Load() != n {
		t.Fatal("still checking")
	}
}
