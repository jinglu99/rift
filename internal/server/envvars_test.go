package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func (r *providerRig) envVar(name string, devices ...string) protocol.EnvVarMeta {
	if len(devices) == 0 {
		devices = []string{r.mac.DeviceID}
	}
	return protocol.EnvVarMeta{Name: name, Note: "查数用", DeviceIDs: devices, WriteID: "w_1"}
}

func TestEnvVarLifecycle(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	got, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", r.envVar("ACME_APP_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "ev_1" || got.Revision != 1 || got.WriteID != "w_1" || got.UpdatedAt == "" {
		t.Fatalf("created = %+v", got)
	}
	edit := r.envVar("ACME_APP_KEY", r.mac.DeviceID, r.box.DeviceID)
	edit.Revision, edit.WriteID, edit.Note = 1, "w_2", " 新\n说明 "
	if got, err = r.s.PutEnvVar(ctx, r.box.DeviceCredential, "ev_1", edit); err != nil || got.Revision != 2 {
		t.Fatalf("updated = %+v, %v", got, err)
	}
	// A device that read revision 1 lost the race.
	_, err = r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", edit)
	wantStatus(t, err, http.StatusConflict)

	list, err := r.s.EnvVars(ctx, r.box.DeviceCredential)
	if err != nil || len(list.Vars) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if v := list.Vars[0]; v.Name != "ACME_APP_KEY" || v.Note != "新 说明" || v.Revision != 2 || v.WriteID != "w_2" || len(v.DeviceIDs) != 2 {
		t.Fatalf("stored = %+v", v)
	}
	if list, _ := r.s.EnvVars(ctx, r.laptop.DeviceCredential); len(list.Vars) != 0 {
		t.Fatalf("another account sees %+v", list)
	}

	wantStatus(t, r.s.DeleteEnvVar(ctx, r.mac.DeviceCredential, "ev_1", 1), http.StatusConflict)
	wantStatus(t, r.s.DeleteEnvVar(ctx, r.laptop.DeviceCredential, "ev_1", 2), http.StatusNotFound)
	if err := r.s.DeleteEnvVar(ctx, r.mac.DeviceCredential, "ev_1", 2); err != nil {
		t.Fatal(err)
	}
	if list, _ = r.s.EnvVars(ctx, r.mac.DeviceCredential); len(list.Vars) != 0 {
		t.Fatalf("after delete = %+v", list)
	}
	// The name is free again, the id is not: some device may still hold the value filed under it.
	if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_2", r.envVar("ACME_APP_KEY")); err != nil {
		t.Fatalf("the name stayed taken: %v", err)
	}
	_, err = r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", r.envVar("OTHER"))
	wantStatus(t, err, http.StatusConflict)
}

func TestEnvVarNameTaken(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", r.envVar("Token")); err != nil {
		t.Fatal(err)
	}
	_, err := r.s.PutEnvVar(ctx, r.box.DeviceCredential, "ev_2", r.envVar("TOKEN", r.box.DeviceID))
	wantStatus(t, err, http.StatusConflict)
	if !strings.Contains(err.Error(), dev(protocol.KindComputer).Name) {
		t.Errorf("the refusal does not say where the name is in use: %v", err)
	}
	if _, err := r.s.PutEnvVar(ctx, r.box.DeviceCredential, "ev_3", r.envVar("OTHER", r.box.DeviceID)); err != nil {
		t.Fatal(err)
	}
	rename := r.envVar("token", r.box.DeviceID)
	rename.Revision = 1
	_, err = r.s.PutEnvVar(ctx, r.box.DeviceCredential, "ev_3", rename)
	wantStatus(t, err, http.StatusConflict)
	if _, err := r.s.PutEnvVar(ctx, r.laptop.DeviceCredential, "ev_1", r.envVar("Token", r.laptop.DeviceID)); err != nil {
		t.Errorf("another account's name got in the way: %v", err)
	}
}

func TestEnvVarRefusesValue(t *testing.T) {
	r := newProviderRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	const secret = "sk-never-on-the-server"
	send := func(body string) int {
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/env-vars/ev_1", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+r.mac.DeviceCredential)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	good := `"name":"TOKEN","note":"","device_ids":["` + r.mac.DeviceID + `"],"revision":0,"write_id":"w_1"`
	if st := send(`{` + good + `,"value":"` + secret + `"}`); st != http.StatusBadRequest {
		t.Fatalf("a body with a value = %d", st)
	}
	if st := send(`{` + good + `}`); st != http.StatusOK {
		t.Fatalf("the same body without it = %d", st)
	}
	files, _ := filepath.Glob(filepath.Join(r.dir, "*"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); strings.Contains(string(b), secret) {
			t.Errorf("%s holds the value", f)
		}
	}
}

func TestEnvVarRefused(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		id     string
		edit   func(*protocol.EnvVarMeta)
		status int
	}{
		"bad id":         {"ev/1", func(*protocol.EnvVarMeta) {}, http.StatusBadRequest},
		"bad name":       {"ev_1", func(v *protocol.EnvVarMeta) { v.Name = "ANTHROPIC_BASE_URL" }, http.StatusBadRequest},
		"no write id":    {"ev_1", func(v *protocol.EnvVarMeta) { v.WriteID = "" }, http.StatusBadRequest},
		"no devices":     {"ev_1", func(v *protocol.EnvVarMeta) { v.DeviceIDs = nil }, http.StatusBadRequest},
		"same twice":     {"ev_1", func(v *protocol.EnvVarMeta) { v.DeviceIDs = []string{r.mac.DeviceID, r.mac.DeviceID} }, http.StatusBadRequest},
		"a phone":        {"ev_1", func(v *protocol.EnvVarMeta) { v.DeviceIDs = []string{r.phone.DeviceID} }, http.StatusNotFound},
		"someone else's": {"ev_1", func(v *protocol.EnvVarMeta) { v.DeviceIDs = []string{r.mac.DeviceID, r.laptop.DeviceID} }, http.StatusNotFound},
		"never existed":  {"ev_1", func(v *protocol.EnvVarMeta) { v.Revision = 3 }, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			v := r.envVar("TOKEN")
			tc.edit(&v)
			_, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, tc.id, v)
			wantStatus(t, err, tc.status)
		})
	}
	_, err := r.s.PutEnvVar(ctx, "nobody", "ev_1", r.envVar("TOKEN"))
	wantStatus(t, err, http.StatusUnauthorized)
}

func TestEnvVarDevicesAndHeld(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", r.envVar("TOKEN", r.mac.DeviceID, r.box.DeviceID)); err != nil {
		t.Fatal(err)
	}
	report := func(cred string, held map[string]int64) {
		t.Helper()
		if err := r.s.PutEnvVarHeld(ctx, cred, protocol.EnvVarHeld{Held: held}); err != nil {
			t.Fatal(err)
		}
	}
	held := func() map[string]int64 {
		t.Helper()
		list, err := r.s.EnvVars(ctx, r.mac.DeviceCredential)
		if err != nil || len(list.Vars) != 1 {
			t.Fatalf("list = %+v, %v", list, err)
		}
		return list.Vars[0].Held
	}
	report(r.mac.DeviceCredential, map[string]int64{"ev_1": 1, "ev_unknown": 4})
	report(r.box.DeviceCredential, map[string]int64{"ev_1": 1})
	if h := held(); len(h) != 2 || h[r.mac.DeviceID] != 1 || h[r.box.DeviceID] != 1 {
		t.Fatalf("held = %v", h)
	}
	// Each report replaces the device's last one.
	report(r.box.DeviceCredential, nil)
	if h := held(); len(h) != 1 {
		t.Fatalf("held after the box dropped it = %v", h)
	}
	report(r.box.DeviceCredential, map[string]int64{"ev_1": 1})
	if err := r.s.RemoveDevice(ctx, r.mac.DeviceCredential, r.box.DeviceID); err != nil {
		t.Fatal(err)
	}
	if h := held(); len(h) != 1 {
		t.Fatalf("held after the box left the account = %v", h)
	}
	// The removed box is still on the list, which changes only when the person edits it; adding it anew is refused.
	keep := r.envVar("TOKEN", r.mac.DeviceID, r.box.DeviceID)
	keep.Revision = 1
	if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", keep); err != nil {
		t.Errorf("an edit that leaves the removed device alone: %v", err)
	}
	_, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_2", r.envVar("OTHER", r.box.DeviceID))
	wantStatus(t, err, http.StatusNotFound)
}

func TestWebCannotWriteEnvVars(t *testing.T) {
	r := newProviderRig(t)
	if _, err := r.s.PutEnvVar(context.Background(), r.mac.DeviceCredential, "ev_1", r.envVar("TOKEN")); err != nil {
		t.Fatal(err)
	}
	_, client := r.web(t)
	c := client()
	c.login("admin", adminPass)
	const at = "/web/api/v1/account/server/env-vars"
	if st, body, _ := c.do("GET", at, nil); st != http.StatusOK || !strings.Contains(body, "TOKEN") {
		t.Errorf("the web reads the list = %d %s", st, body)
	}
	v := r.envVar("TOKEN")
	v.Revision = 1
	if st, _, _ := c.do("PUT", at+"/ev_1", v); st != http.StatusNotFound {
		t.Errorf("the web edits a variable = %d", st)
	}
	if st, _, _ := c.do("DELETE", at+"/ev_1?revision=1", nil); st != http.StatusNotFound {
		t.Errorf("the web deletes a variable = %d", st)
	}
	if st, _, _ := c.do("PUT", at+"-held", protocol.EnvVarHeld{}); st != http.StatusNotFound {
		t.Errorf("the web reports held values = %d", st)
	}
}

// A device that logged out has dropped its values: signed in again as the same device, it does not show as having them.
func TestLoggingOutForgetsWhatWasHeld(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", r.envVar("TOKEN", r.mac.DeviceID, r.box.DeviceID)); err != nil {
		t.Fatal(err)
	}
	if err := r.s.PutEnvVarHeld(ctx, r.box.DeviceCredential, protocol.EnvVarHeld{Held: map[string]int64{"ev_1": 1}}); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Logout(ctx, r.box.DeviceCredential); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := r.s.db.QueryRow(`SELECT COUNT(*) FROM account_env_var_devices`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d records of what it held stayed, %v", n, err)
	}
}

func TestReplaceEnvVar(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	for id, name := range map[string]string{"ev_1": "TOKEN", "ev_2": "TAKEN"} {
		if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, id, r.envVar(name)); err != nil {
			t.Fatal(err)
		}
	}
	names := func() string {
		l, err := r.s.EnvVars(ctx, r.mac.DeviceCredential)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range l.Vars {
			out = append(out, v.ID+"="+v.Name)
		}
		return strings.Join(out, " ")
	}
	was := names()
	bad := r.envVar("TAKEN", r.box.DeviceID)
	bad.ID = "ev_3"
	_, err := r.s.ReplaceEnvVar(ctx, r.box.DeviceCredential, "ev_1", 1, bad)
	wantStatus(t, err, http.StatusConflict)
	good := r.envVar("TOKEN", r.box.DeviceID)
	good.ID = "ev_3"
	_, err = r.s.ReplaceEnvVar(ctx, r.box.DeviceCredential, "ev_1", 7, good)
	wantStatus(t, err, http.StatusConflict)
	_, err = r.s.ReplaceEnvVar(ctx, r.laptop.DeviceCredential, "ev_1", 1, good)
	if err == nil {
		t.Error("another account replaced it")
	}
	if got := names(); got != was {
		t.Fatalf("refused replacements left %s, was %s", got, was)
	}
	v, err := r.s.ReplaceEnvVar(ctx, r.box.DeviceCredential, "ev_1", 1, good)
	if err != nil || v.Revision != 1 || names() != "ev_2=TAKEN ev_3=TOKEN" {
		t.Errorf("replaced = %+v, %v, leaving %s", v, err, names())
	}
}

func TestPlainEnvVar(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	plain := protocol.EnvVarMeta{Name: "DB_HOST", Note: "测试库", Kind: protocol.EnvVarPlain, WriteID: "w_1"}
	if v, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_1", plain); err != nil || v.Kind != protocol.EnvVarPlain || v.Revision != 1 {
		t.Fatalf("created = %+v, %v", v, err)
	}
	if _, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, "ev_2", r.envVar("TOKEN")); err != nil {
		t.Fatal(err)
	}
	l, err := r.s.EnvVars(ctx, r.box.DeviceCredential)
	if err != nil || len(l.Vars) != 2 || l.Vars[0].Kind != protocol.EnvVarPlain || l.Vars[0].DeviceIDs == nil || len(l.Vars[0].DeviceIDs) != 0 || l.Vars[1].Kind != "" {
		t.Fatalf("list = %+v, %v", l, err)
	}
	edit := plain
	edit.Revision, edit.WriteID = 1, "w_2"
	if v, err := r.s.PutEnvVar(ctx, r.box.DeviceCredential, "ev_1", edit); err != nil || v.Revision != 2 {
		t.Fatalf("edited = %+v, %v", v, err)
	}

	for name, tc := range map[string]struct {
		id  string
		put protocol.EnvVarMeta
	}{
		"plain with devices":   {"ev_9", protocol.EnvVarMeta{Name: "A", Kind: protocol.EnvVarPlain, WriteID: "w", DeviceIDs: []string{r.mac.DeviceID}}},
		"unknown kind":         {"ev_9", protocol.EnvVarMeta{Name: "A", Kind: "odd", WriteID: "w", DeviceIDs: []string{r.mac.DeviceID}}},
		"plain made a secret":  {"ev_1", protocol.EnvVarMeta{Name: "DB_HOST", WriteID: "w", Revision: 2, DeviceIDs: []string{r.mac.DeviceID}}},
		"a secret made plain":  {"ev_2", protocol.EnvVarMeta{Name: "TOKEN", Kind: protocol.EnvVarPlain, WriteID: "w", Revision: 1}},
		"a name plain may not": {"ev_9", protocol.EnvVarMeta{Name: "https_proxy", Kind: protocol.EnvVarPlain, WriteID: "w"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.s.PutEnvVar(ctx, r.mac.DeviceCredential, tc.id, tc.put)
			wantStatus(t, err, http.StatusBadRequest)
		})
	}

	// Another kind under the same name comes as a new variable.
	secret := r.envVar("DB_HOST")
	if v, err := r.s.ReplaceEnvVar(ctx, r.mac.DeviceCredential, "ev_1", 2, protocol.EnvVarMeta{ID: "ev_3", Name: secret.Name, WriteID: "w_3", DeviceIDs: secret.DeviceIDs}); err != nil || v.Kind != "" {
		t.Fatalf("replaced = %+v, %v", v, err)
	}
}
