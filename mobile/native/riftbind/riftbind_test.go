package riftbind

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartServesLoopbackWhileLoggedOut(t *testing.T) {
	// Start points it into the data directory, which is gone after this test.
	t.Setenv("TMPDIR", os.TempDir())
	b := NewNode(t.TempDir(), "phone")
	out, err := b.Start()
	if err != nil {
		t.Fatal(err)
	}
	var addr struct{ URL, Secret string }
	if err := json.Unmarshal([]byte(out), &addr); err != nil || !strings.HasPrefix(addr.URL, "http://127.0.0.1:") || addr.Secret == "" {
		t.Fatalf("start = %s %v", out, err)
	}
	// Android rebuilds the screens in the same process, e.g. after Back and reopening; they start the node again.
	if again, err := b.Start(); err != nil || again != out {
		t.Fatalf("second start = %s %v, want the running node %s", again, err, out)
	}
	req, _ := http.NewRequest("GET", addr.URL+"/v1/account", nil)
	req.Header.Set("Authorization", "Local "+addr.Secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var acct struct {
		LoggedIn bool `json:"logged_in"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&acct)
	resp.Body.Close()
	if resp.StatusCode != 200 || acct.LoggedIn {
		t.Fatalf("account = %d %+v", resp.StatusCode, acct)
	}
	b.Resume()
	if err := b.Stop(); err != nil {
		t.Fatal(err)
	}
}

type heard struct{ said []string }

func (h *heard) OnPages(text string) { h.said = append(h.said, text) }

func TestWatchPagesHearsAtOnceAndAfterEveryStart(t *testing.T) {
	t.Setenv("TMPDIR", os.TempDir())
	b := NewNode(t.TempDir(), "phone")
	b.ClosePages() // nothing runs yet
	h := &heard{}
	b.WatchPages(h)
	if len(h.said) != 0 {
		t.Fatalf("heard %q before the start", h.said)
	}
	if _, err := b.Start(); err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	late := &heard{}
	b.WatchPages(late)
	if len(h.said) != 1 || h.said[0] != "" || len(late.said) != 1 {
		t.Fatalf("heard %q, then %q", h.said, late.said)
	}
}

type deaf struct{}

func (deaf) OnChange(_, _, _, _, _ string) {}

func TestWatchKeepsSettingsAndForgetsWhenStopped(t *testing.T) {
	t.Setenv("TMPDIR", os.TempDir())
	dir := t.TempDir()
	b := NewNode(dir, "phone")
	if err := b.SetWatch("{"); err == nil {
		t.Fatal("took broken settings")
	}
	if err := b.SetWatch(`{"enabled":true,"muted":["dir:d:/w"],"viewing":"d/t"}`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "watch-settings.json"))
	if err != nil || !strings.Contains(string(raw), `"dir:d:/w"`) || strings.Contains(string(raw), "d/t") {
		t.Fatalf("kept %s, %v", raw, err)
	}
	// The screens say what is on them before they ask to watch.
	if got := b.watchSettings(); got.Viewing != "d/t" {
		t.Fatalf("starts with %+v", got)
	}
	if got := NewNode(dir, "phone").watchSettings(); !got.Enabled || len(got.Muted) != 1 || got.Viewing != "" {
		t.Fatalf("without screens starts with %+v", got)
	}
	// The service watches on its own when the system starts it again without the screens.
	if err := b.Watch(deaf{}); err != nil {
		t.Fatal(err)
	}
	if err := b.Watch(deaf{}); err != nil {
		t.Fatalf("watching already: %v", err)
	}
	state := filepath.Join(dir, "watch-state.json")
	if err := os.WriteFile(state, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.StopWatch()
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("state is kept: %v", err)
	}
	b.StopWatch()
	if err := b.Stop(); err != nil {
		t.Fatal(err)
	}
}
