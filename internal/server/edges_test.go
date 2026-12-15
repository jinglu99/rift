package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
)

// A password or a one-time code that turns out to belong to another account is refused before anything is issued.
func TestLoginMustBeTheExpectedAccount(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA")
	mom := r.invite(t, admin.DeviceCredential, "mom", "longenough")
	lc, err := r.s.LoginCode(ctx, admin.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimPrefix(lc.Link, "https://srv.test#")
	for _, c := range []struct {
		name string
		req  protocol.LoginRequest
	}{
		{"password", protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)}},
		{"login code", protocol.LoginRequest{Code: code, Device: dev(protocol.KindServer)}},
	} {
		c.req.RequireUser = mom.UserID
		var e *Error
		if _, err := r.s.Login(ctx, c.req); !errors.As(err, &e) || e.Status != http.StatusConflict || e.Msg != ErrOtherAccount.Msg {
			t.Errorf("%s for another account = %v", c.name, err)
		}
	}
	if devs, _ := r.s.Devices(ctx, admin.DeviceCredential); len(devs) != 1 || len(r.ts.Keys()) != 1 {
		t.Fatalf("a refused login issued something: devices %+v keys %+v", devs, r.ts.Keys())
	}
	// The code was not spent by the refusal: its own account can still use it.
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Code: code, Device: dev(protocol.KindServer), RequireUser: admin.Account.UserID}); err != nil {
		t.Fatalf("login with the code afterwards: %v", err)
	}
	if devs, _ := r.s.Devices(ctx, admin.DeviceCredential); len(devs) != 2 || devs[1].Kind != protocol.KindServer {
		t.Fatalf("devices = %+v", devs)
	}
}

func TestLoginCodeForADisabledAccount(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA")
	mom := r.invite(t, admin.DeviceCredential, "mom", "longenough")
	momDev := r.device(t, "mom", "longenough", protocol.KindComputer, "nMom")
	lc, err := r.s.LoginCode(ctx, momDev.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimPrefix(lc.Link, "https://srv.test#")
	if err := r.s.SetDisabled(ctx, admin.DeviceCredential, mom.UserID, true); err != nil {
		t.Fatal(err)
	}
	before := len(r.ts.Keys())
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Code: code, Device: dev(protocol.KindServer)}); err != ErrDisabled {
		t.Fatalf("login code of a disabled account: %v", err)
	}
	if len(r.ts.Keys()) != before {
		t.Fatal("a disabled account was issued a tailnet key")
	}
}

func TestAcceptInviteChecksTheDevice(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA").DeviceCredential
	inv, err := r.s.CreateInvite(ctx, admin, protocol.CreateInviteRequest{DisplayName: "Mom"})
	if err != nil {
		t.Fatal(err)
	}
	code := inviteCode(t, inv.Link)
	nameless := protocol.LoginDevice{Kind: protocol.KindComputer}
	for _, req := range []protocol.AcceptInviteRequest{
		{Login: "mom", Password: "longenough", Device: &nameless},
		{Login: "mom", Password: strings.Repeat("p", 257)},
	} {
		var e *Error
		if _, err := r.s.AcceptInvite(ctx, code, req); !errors.As(err, &e) || e.Status != http.StatusBadRequest {
			t.Fatalf("accept %+v: %v", req, err)
		}
		if name, err := r.s.InviteName(ctx, code); err != nil || name != "Mom" {
			t.Fatalf("a refused attempt spent the invite: %q %v", name, err)
		}
	}
	if _, err := r.s.AcceptInvite(ctx, code, protocol.AcceptInviteRequest{Login: "mom", Password: "longenough"}); err != nil {
		t.Fatalf("accept after refused attempts: %v", err)
	}
}

func TestPasswordLengthLimit(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA").DeviceCredential
	var e *Error
	err := r.s.ChangePassword(ctx, admin, protocol.ChangePasswordRequest{OldPassword: adminPass, NewPassword: strings.Repeat("p", 257)})
	if !errors.As(err, &e) || e.Status != http.StatusBadRequest || e.Msg != "密码太长" {
		t.Fatalf("password over 256 bytes = %v", err)
	}
	if err := r.s.ChangePassword(ctx, admin, protocol.ChangePasswordRequest{OldPassword: adminPass, NewPassword: strings.Repeat("p", 256)}); err != nil {
		t.Fatalf("password of exactly 256 bytes = %v", err)
	}
}

func TestAdminChangesAnUnknownUser(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA").DeviceCredential
	for _, op := range []struct {
		name string
		call func() error
	}{
		{"disable", func() error { return r.s.SetDisabled(ctx, admin, "u_nope", true) }},
		{"enable", func() error { return r.s.SetDisabled(ctx, admin, "u_nope", false) }},
	} {
		var e *Error
		if err := op.call(); !errors.As(err, &e) || e.Status != http.StatusNotFound {
			t.Errorf("%s an unknown user = %v", op.name, err)
		}
	}
}

func TestRegisterNeedsANodeAndMayRename(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	var e *Error
	if err := r.s.Register(ctx, resp.DeviceCredential, protocol.RegisterDeviceRequest{}); !errors.As(err, &e) || e.Status != http.StatusBadRequest || e.Msg != "缺少 node_id" {
		t.Fatalf("register without a node: %v", err)
	}
	if err := r.s.Register(ctx, resp.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nA", Name: "  Work laptop  ", Platform: "linux/arm64"}); err != nil {
		t.Fatal(err)
	}
	// Registering again with only the node keeps the name and platform.
	if err := r.s.Register(ctx, resp.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nA"}); err != nil {
		t.Fatal(err)
	}
	devs, _ := r.s.Devices(ctx, resp.DeviceCredential)
	if len(devs) != 1 || devs[0].Name != "Work laptop" || devs[0].Platform != "linux/arm64" || devs[0].NodeID != "nA" {
		t.Fatalf("devices = %+v", devs)
	}
}

func TestSigningKeyThatCannotBeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signing.key")
	for _, content := range []string{"not hex at all", "abcd", strings.Repeat("z", 64), strings.Repeat("0", 70)} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadKey(path); err == nil || !strings.Contains(err.Error(), "is corrupt") {
			t.Errorf("key %q: %v", content, err)
		}
	}
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(seed)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := loadKey(path)
	if err != nil || !key.Equal(ed25519.NewKeyFromSeed(seed)) {
		t.Fatalf("key from a good file = %v", err)
	}

	// A server whose key is damaged refuses to start: a new key would invalidate every device's login.
	r := newRig(t)
	r.s.Close()
	if err := os.WriteFile(filepath.Join(r.dir, "signing.key"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), Options{DataDir: r.dir, PasswordIterations: 1000}); err == nil {
		s.Close()
		t.Fatal("server started with a damaged signing key")
	}
}

func TestDefaultDownloadURL(t *testing.T) {
	const releases = "https://github.com/jinglu99/rift/releases"
	for version, want := range map[string]string{"": releases + "/latest/download", "dev": releases + "/latest/download", "0.1.1": releases + "/download/v0.1.1"} {
		if got := DefaultDownloadURL(version); got != want {
			t.Errorf("DefaultDownloadURL(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestHTTPInvitesSharesAndAdmin(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	do := func(method, path, cred string, body any) (int, string) {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, &b)
		if cred != "" {
			req.Header.Set("Authorization", "Bearer "+cred)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA")
	cred := admin.DeviceCredential

	// Accepting an invite in the browser flow; the invite is spent only by a request that succeeds.
	inv, err := r.s.CreateInvite(ctx, cred, protocol.CreateInviteRequest{DisplayName: "Mom"})
	if err != nil {
		t.Fatal(err)
	}
	code := inviteCode(t, inv.Link)
	accept := protocol.AcceptInviteRequest{Login: "mom", Password: "longenough"}
	shares := "/v1/devices/" + admin.DeviceID + "/shares"
	for _, c := range []struct {
		method, path string
		body         any
		want         int
		msg          string
	}{
		{"POST", "/v1/invites/nope/accept", accept, http.StatusUnauthorized, "邀请链接无效或已过期"},
		{"POST", "/v1/invites/" + code + "/accept", protocol.AcceptInviteRequest{Login: "mom", Password: "longenough", Device: &protocol.LoginDevice{Kind: protocol.KindComputer}}, http.StatusBadRequest, "缺少设备名"},
		{"POST", "/v1/invites/" + code + "/accept", "not an object", http.StatusBadRequest, "请求格式不对"},
		{"POST", "/v1/invites/" + code + "/accept", accept, http.StatusOK, ""},
		{"POST", "/v1/invites/" + code + "/accept", accept, http.StatusUnauthorized, ""},
		{"DELETE", shares + "?user_id=u_mom", nil, http.StatusOK, ""},
		{"DELETE", shares + "?user_id=u_mom", nil, http.StatusOK, ""},
		{"POST", "/v1/admin/users/u_nope/disable", nil, http.StatusNotFound, "找不到这个用户"},
		{"POST", "/v1/admin/users/u_nope/enable", nil, http.StatusNotFound, "找不到这个用户"},
		{"POST", "/v1/devices/register", "not an object", http.StatusBadRequest, "请求格式不对"},
		{"PUT", "/v1/password", "not an object", http.StatusBadRequest, "请求格式不对"},
		{"PUT", shares, "not an object", http.StatusBadRequest, "请求格式不对"},
		{"POST", "/v1/admin/invites", "not an object", http.StatusBadRequest, "请求格式不对"},
	} {
		if st, body := do(c.method, c.path, cred, c.body); st != c.want || c.msg != "" && !strings.Contains(body, c.msg) {
			t.Errorf("%s %s = %d %s, want %d %q", c.method, c.path, st, body, c.want, c.msg)
		}
	}
	// Shares go away and come back only for the device's own account.
	if st, body := do("PUT", shares, cred, protocol.PutShareRequest{UserID: "u_nope"}); st != http.StatusBadRequest {
		t.Fatalf("share with an unknown user = %d %s", st, body)
	}
	mom := r.invite(t, cred, "mom2", "longenough")
	if st, body := do("PUT", shares, cred, protocol.PutShareRequest{UserID: mom.UserID}); st != http.StatusOK {
		t.Fatalf("share = %d %s", st, body)
	}
	if st, body := do("DELETE", shares+"?user_id="+mom.UserID, "", nil); st != http.StatusUnauthorized {
		t.Fatalf("delete share without credential = %d %s", st, body)
	}
	if st, body := do("DELETE", shares+"?user_id="+mom.UserID, cred, nil); st != http.StatusOK {
		t.Fatalf("delete share = %d %s", st, body)
	}
	if st, body := do("GET", shares, cred, nil); st != http.StatusOK || strings.Contains(body, mom.UserID) {
		t.Fatalf("shares after deleting = %d %s", st, body)
	}

	// Stopping an account removes its devices, so it has to log in again after it is restored.
	for _, c := range []struct {
		path string
		want int
	}{
		{"/v1/admin/users/" + mom.UserID + "/disable", http.StatusOK},
		{"/v1/admin/users/" + mom.UserID + "/enable", http.StatusOK},
	} {
		if st, body := do("POST", c.path, cred, nil); st != c.want {
			t.Errorf("%s = %d %s", c.path, st, body)
		}
		if st, _ := do("POST", c.path, "", nil); st != http.StatusUnauthorized {
			t.Errorf("%s without credential = %d", c.path, st)
		}
	}
	momCred := r.device(t, "mom2", "longenough", protocol.KindComputer, "nMom").DeviceCredential
	if st, _ := do("POST", "/v1/admin/users/"+admin.Account.UserID+"/disable", momCred, nil); st != http.StatusForbidden {
		t.Fatalf("non-admin disables the admin = %d", st)
	}
}

func TestMergePolicyFromNothing(t *testing.T) {
	for _, raw := range []string{"", "  \n\t"} {
		out, changed, err := mergePolicy([]byte(raw))
		if err != nil || !changed {
			t.Fatalf("mergePolicy(%q) = changed %v, %v", raw, changed, err)
		}
		m := decode(t, out)
		if owners, _ := m["tagOwners"].(map[string]any); owners[protocol.TagDevice] == nil || owners[protocol.TagClient] == nil {
			t.Fatalf("tagOwners = %v", m["tagOwners"])
		}
		if g, _ := m["grants"].([]any); len(g) != 1 {
			t.Fatalf("grants = %v", g)
		}
	}
}

// Someone editing the policy by hand can drop Rift's entries; the periodic check puts them back and stops when told to.
func TestMaintainPolicyRestoresDroppedEntries(t *testing.T) {
	f := tsapitest.New(`{}`)
	defer f.Close()
	ps := tsapi.New(f.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		MaintainPolicy(ctx, ps, 20*time.Millisecond)
	}()
	hasGrant := func() bool {
		m := decode(t, f.Policy())
		g, _ := m["grants"].([]any)
		return len(g) == 1
	}
	deadline := time.Now().Add(5 * time.Second)
	for !hasGrant() {
		if time.Now().After(deadline) {
			t.Fatalf("policy was not written: %s", f.Policy())
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.EditPolicy(`{"acls":[{"action":"accept","src":["*"],"dst":["*:*"]}]}`)
	deadline = time.Now().Add(5 * time.Second)
	for !hasGrant() {
		if time.Now().After(deadline) {
			t.Fatalf("dropped entries were not restored: %s", f.Policy())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("policy check kept running after it was stopped")
	}
}

// A share may name at most twenty folders.
func TestShareWithTooManyFolders(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	mac := r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	mom := r.invite(t, mac.DeviceCredential, "mom", "longenough")
	dirs := make([]string, maxShareWorkdirs+1)
	for i := range dirs {
		dirs[i] = "~/p" + strings.Repeat("x", i)
	}
	var e *Error
	if _, err := r.s.PutShare(ctx, mac.DeviceCredential, mac.DeviceID, protocol.PutShareRequest{UserID: mom.UserID, Workdirs: dirs}); !errors.As(err, &e) || e.Msg != "目录太多" {
		t.Fatalf("share with %d folders = %v", len(dirs), err)
	}
	if _, err := r.s.PutShare(ctx, mac.DeviceCredential, mac.DeviceID, protocol.PutShareRequest{UserID: mom.UserID, Workdirs: dirs[:maxShareWorkdirs]}); err != nil {
		t.Fatalf("share with %d folders = %v", maxShareWorkdirs, err)
	}
}

func TestHealthAndPubkeyNeedNoLogin(t *testing.T) {
	r := newRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
		t.Fatalf("healthz = %d %q", resp.StatusCode, body)
	}
	resp, err = http.Get(srv.URL + "/v1/pubkey")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var pub protocol.PubkeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&pub); err != nil || resp.StatusCode != http.StatusOK || pub.Pubkey != r.s.Pubkey() {
		t.Fatalf("pubkey = %d %+v %v", resp.StatusCode, pub, err)
	}
}

// A login name left empty is answered like any other wrong login and is not counted towards a lock.
func TestLoginWithoutALoginName(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for range MaxFailures + 2 {
		if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "  ", Password: "wrong password", Device: dev(protocol.KindComputer)}); err != ErrBadLogin {
			t.Fatalf("empty login name: %v", err)
		}
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)}); err != nil {
		t.Fatalf("empty names locked out the admin: %v", err)
	}
	var n int
	_ = r.s.db.QueryRow(`SELECT count(*) FROM login_failures`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d failures recorded for empty login names", n)
	}
}
