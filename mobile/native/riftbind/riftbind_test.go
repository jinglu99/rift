package riftbind

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestStartServesLoopbackWhileLoggedOut(t *testing.T) {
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
