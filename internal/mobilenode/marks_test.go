//go:build rifttest

package mobilenode

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/projectmarks"
	"rift/internal/protocol"
	"rift/internal/server/servertest"
)

// What the user set for projects gets to the phone and from it, is there while no device is, and goes with the account.
func TestThePhoneKeepsWhatWasSaidOfProjects(t *testing.T) {
	r := newRig(t)
	mac, err := projectmarks.Open(filepath.Join(t.TempDir(), "project-marks.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.mux.HandleFunc("POST /v1/project-sync", func(w http.ResponseWriter, req *http.Request) {
		var in protocol.ProjectSync
		_ = json.NewDecoder(req.Body).Decode(&in)
		out, _ := (&projectmarks.Syncer{Store: mac}).Receive(in, true)
		_ = json.NewEncoder(w).Encode(out)
	})
	const web, api = "repo:github.com/me/web#", "repo:github.com/me/api#"
	if err := mac.Say(web, protocol.MarkMuted, "1"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_, o := r.phone(dir)
	n, err := Start(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	auth := "Local " + n.Secret()
	if code, _ := get(t, n.URL()+"/v1/project-marks", ""); code != http.StatusUnauthorized {
		t.Errorf("without the secret = %d", code)
	}
	login, _ := json.Marshal(protocol.LocalLoginRequest{ServerURL: r.srv.URL, Login: servertest.AdminLogin, Password: servertest.AdminPassword})
	if code, body := call(t, http.MethodPost, n.URL()+"/v1/login", auth, string(login)); code != http.StatusOK {
		t.Fatalf("login = %d %s", code, body)
	}
	marks := func(query string) string {
		_, body := get(t, n.URL()+"/v1/project-marks"+query, auth)
		return body
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("never: %s", what)
			}
		}
	}
	until("it hears of what was said on the mac", func() bool { return strings.Contains(marks(""), web) })
	if code, body := call(t, http.MethodPut, n.URL()+"/v1/project-marks", auth, `{"projects":["`+api+`"],"muted":true}`); code != http.StatusOK || !strings.Contains(body, api) {
		t.Fatalf("muting = %d %s", code, body)
	}
	until("the mac hears of what was said on the phone", func() bool { on, _ := mac.Muted(api); return on })
	if err := mac.Say(web, protocol.MarkMuted, "0"); err != nil {
		t.Fatal(err)
	}
	if got := marks("?from=" + r.desktop); !strings.Contains(got, `"muted":false`) {
		t.Errorf("asked anew: %s", got)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	kept, err := projectmarks.Open(filepath.Join(dir, "project-marks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if on, said := kept.Muted(api); !on || !said {
		t.Error("not there once the app starts again")
	}
}
