package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
	"rift/internal/token"
)

const adminPass = "correct horse"

type rig struct {
	s   *Server
	ts  *tsapitest.Server
	dir string
	now time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	if _, err := EnsurePolicy(context.Background(), tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)); err != nil {
		t.Fatal(err)
	}
	r := &rig{ts: ts, dir: t.TempDir(), now: time.Unix(1_800_000_000, 0)}
	r.open(t)
	if err := r.s.Init(context.Background(), "admin", adminPass); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) open(t *testing.T) {
	t.Helper()
	s, err := Open(context.Background(), Options{
		DataDir: r.dir, PublicURL: "https://srv.test/", DownloadURL: "https://dl.test/v1/",
		Tailnet:            tsapi.New(r.ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil),
		Now:                func() time.Time { return r.now },
		PasswordIterations: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r.s = s
}

func dev(kind string) protocol.LoginDevice {
	k, _ := peerlink.GenerateKey()
	return protocol.LoginDevice{Name: "my " + kind, Kind: kind, Platform: "darwin/arm64", Pubkey: peerlink.EncodePubkey(k.Public().(ed25519.PublicKey))}
}

// device logs in and registers a tailnet node, returning the login response.
func (r *rig) device(t *testing.T, login, pass, kind, node string) protocol.LoginResponse {
	t.Helper()
	ctx := context.Background()
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Login: login, Password: pass, Device: dev(kind)})
	if err != nil {
		t.Fatalf("login %s: %v", login, err)
	}
	if err := r.s.Register(ctx, resp.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: node}); err != nil {
		t.Fatalf("register %s: %v", node, err)
	}
	return resp
}

// invite creates a second account through an admin invite.
func (r *rig) invite(t *testing.T, admin, login, pass string) protocol.Account {
	t.Helper()
	ctx := context.Background()
	inv, err := r.s.CreateInvite(ctx, admin, protocol.CreateInviteRequest{DisplayName: "Mom"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := r.s.AcceptInvite(ctx, inviteCode(t, inv.Link), protocol.AcceptInviteRequest{Login: login, Password: pass})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Account
}

func inviteCode(t *testing.T, link string) string {
	t.Helper()
	c, ok := strings.CutPrefix(link, "https://srv.test/invite/")
	if !ok || c == "" || strings.Contains(c, "/") {
		t.Fatalf("invite link = %q", link)
	}
	return c
}

func TestInitAndSigningKey(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if err := r.s.Init(ctx, "other", adminPass); err == nil || !strings.Contains(err.Error(), "已经初始化过") {
		t.Fatalf("second init: %v", err)
	}
	st, err := os.Stat(filepath.Join(r.dir, "signing.key"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("signing key: %v %v", st, err)
	}
	pub := r.s.Pubkey()
	r.s.Close()
	r.open(t)
	if r.s.Pubkey() != pub {
		t.Fatal("signing key changed across restarts")
	}
}

func TestInitValidates(t *testing.T) {
	cases := []struct{ name, login, pass string }{
		{"short login", "ab", adminPass},
		{"bad characters", "jing lu", adminPass},
		{"long login", strings.Repeat("a", 33), adminPass},
		{"short password", "jinglu", "1234567"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := Open(context.Background(), Options{DataDir: t.TempDir(), PasswordIterations: 1000})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var e *Error
			if err := s.Init(context.Background(), c.login, c.pass); !errors.As(err, &e) || e.Status != 400 {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestPasswordHash(t *testing.T) {
	h, err := hashPassword("hunter22", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "pbkdf2-sha256$1000$") || !checkPassword(h, "hunter22") || checkPassword(h, "hunter23") {
		t.Fatalf("hash = %q", h)
	}
	other, _ := hashPassword("hunter22", 1000)
	if other == h {
		t.Fatal("two hashes share a salt")
	}
	parts := strings.Split(h, "$")
	for _, bad := range []string{
		strings.Join([]string{"md5", parts[1], parts[2], parts[3]}, "$"),
		strings.Join([]string{parts[0], "999", parts[2], parts[3]}, "$"),
		strings.Join([]string{parts[0], "x", parts[2], parts[3]}, "$"),
		strings.Join([]string{parts[0], parts[1], "not base64!", parts[3]}, "$"),
		strings.Join([]string{parts[0], parts[1], parts[2], "not base64!"}, "$"),
		parts[0] + "$" + parts[1] + "$" + parts[2] + "$",
		parts[0] + "$" + parts[1] + "$" + parts[2],
		"garbage",
	} {
		if checkPassword(bad, "hunter22") {
			t.Fatalf("tampered hash %q accepted", bad)
		}
	}
	if PasswordIterations != 600_000 {
		t.Fatalf("production iterations = %d", PasswordIterations)
	}
	s, err := Open(context.Background(), Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.iter != PasswordIterations {
		t.Fatalf("default iterations = %d", s.iter)
	}
}

func TestLogin(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Login: "ADMIN", Password: adminPass, Device: dev(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Account.Login != "admin" || !resp.Account.IsAdmin || resp.DeviceID == "" || resp.DeviceCredential == "" || resp.ServerPubkey != r.s.Pubkey() {
		t.Fatalf("resp = %+v", resp)
	}
	phone, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindPhone)})
	if err != nil {
		t.Fatal(err)
	}
	keys := r.ts.Keys()
	if len(keys) != 2 || keys[0].Key != resp.AuthKey || !slices.Equal(keys[0].Tags, []string{protocol.TagDevice}) ||
		keys[1].Key != phone.AuthKey || !slices.Equal(keys[1].Tags, []string{protocol.TagClient}) {
		t.Fatalf("keys = %+v", keys)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: protocol.LoginDevice{Name: "x", Kind: "printer"}}); err == nil {
		t.Fatal("unknown device kind accepted")
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: protocol.LoginDevice{Kind: protocol.KindServer}}); err == nil {
		t.Fatal("device without a name accepted")
	}
}

func TestLoginFailuresLookTheSame(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	derived := 0
	r.s.checkPass = func(h, p string) bool {
		if strings.HasPrefix(h, "pbkdf2-sha256$1000$") {
			derived++
		}
		return checkPassword(h, p)
	}
	_, wrong := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: "wrong password", Device: dev(protocol.KindComputer)})
	_, missing := r.s.Login(ctx, protocol.LoginRequest{Login: "nobody", Password: "wrong password", Device: dev(protocol.KindComputer)})
	if wrong != ErrBadLogin || missing != ErrBadLogin {
		t.Fatalf("wrong = %v, missing = %v", wrong, missing)
	}
	if derived != 2 {
		t.Fatalf("derived %d keys for 2 attempts", derived)
	}
	if len(r.ts.Keys()) != 0 {
		t.Fatal("failed login issued a tailnet key")
	}
}

func TestLoginLockout(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	try := func(pass string) error {
		_, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: pass, Device: dev(protocol.KindComputer)})
		return err
	}
	for i := range MaxFailures - 1 {
		if err := try("bad"); err != ErrBadLogin {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := try(adminPass); err != nil {
		t.Fatalf("right password before the 5th failure: %v", err)
	}
	for range MaxFailures {
		_ = try("bad")
	}
	if err := try(adminPass); err != ErrBadLogin {
		t.Fatalf("locked account with right password: %v", err)
	}
	r.now = r.now.Add(LockDuration - time.Second)
	if err := try(adminPass); err != ErrBadLogin {
		t.Fatalf("just before unlock: %v", err)
	}
	r.now = r.now.Add(2 * time.Second)
	if err := try(adminPass); err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	// A lock on one login name does not lock out a name that does not exist (and vice versa it reveals nothing).
	for range MaxFailures {
		_, _ = r.s.Login(ctx, protocol.LoginRequest{Login: "ghost", Password: "bad", Device: dev(protocol.KindComputer)})
	}
	if err := try(adminPass); err != nil {
		t.Fatalf("other login locked: %v", err)
	}
}

func TestLoginTailnetFailureStoresNothing(t *testing.T) {
	r := newRig(t)
	r.ts.FailKeys(true)
	if _, err := r.s.Login(context.Background(), protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)}); err == nil {
		t.Fatal("login without a tailnet key succeeded")
	}
	var n int
	_ = r.s.db.QueryRow(`SELECT count(*) FROM devices`).Scan(&n)
	if n != 0 {
		t.Fatalf("devices = %d", n)
	}
}

func TestInvites(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA").DeviceCredential
	inv, err := r.s.CreateInvite(ctx, admin, protocol.CreateInviteRequest{DisplayName: "Mom"})
	if err != nil {
		t.Fatal(err)
	}
	code := inviteCode(t, inv.Link)
	if name, err := r.s.InviteName(ctx, code); err != nil || name != "Mom" {
		t.Fatalf("invite name = %q %v", name, err)
	}
	if _, err := r.s.AcceptInvite(ctx, code, protocol.AcceptInviteRequest{Login: "ADMIN", Password: "longenough"}); err != ErrLoginTaken {
		t.Fatalf("taken login: %v", err)
	}
	d := dev(protocol.KindComputer)
	resp, err := r.s.AcceptInvite(ctx, code, protocol.AcceptInviteRequest{Login: "mom", Password: "longenough", Device: &d})
	if err != nil {
		t.Fatalf("accept after a failed attempt: %v", err)
	}
	if resp.Account.DisplayName != "Mom" || resp.Account.IsAdmin || resp.Login == nil || resp.Login.DeviceCredential == "" {
		t.Fatalf("accept = %+v", resp)
	}
	if _, err := r.s.AcceptInvite(ctx, code, protocol.AcceptInviteRequest{Login: "mom2", Password: "longenough"}); err != ErrBadInvite {
		t.Fatalf("reused invite: %v", err)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: "longenough", Device: dev(protocol.KindPhone)}); err != nil {
		t.Fatalf("invited user login: %v", err)
	}

	inv2, _ := r.s.CreateInvite(ctx, admin, protocol.CreateInviteRequest{DisplayName: "Dad"})
	r.now = r.now.Add(InviteTTL + time.Second)
	if _, err := r.s.AcceptInvite(ctx, inviteCode(t, inv2.Link), protocol.AcceptInviteRequest{Login: "dad", Password: "longenough"}); err != ErrBadInvite {
		t.Fatalf("expired invite: %v", err)
	}
	if _, err := r.s.CreateInvite(ctx, resp.Login.DeviceCredential, protocol.CreateInviteRequest{DisplayName: "x"}); err != ErrForbidden {
		t.Fatalf("non-admin invite: %v", err)
	}
	if _, err := r.s.CreateInvite(ctx, admin, protocol.CreateInviteRequest{}); err == nil {
		t.Fatal("invite without a name accepted")
	}
}

func TestLoginCodes(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA")
	lc, err := r.s.LoginCode(ctx, admin.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	link, ok := strings.CutPrefix(lc.Command, "curl -fsSL https://dl.test/v1/install.sh | sh -s -- --login '")
	link, quoted := strings.CutSuffix(link, "'")
	if !ok || !quoted || link != lc.Link {
		t.Fatalf("command = %q link = %q", lc.Command, lc.Link)
	}
	code, ok := strings.CutPrefix(lc.Link, "https://srv.test#")
	if !ok || code == "" {
		t.Fatalf("link = %q", lc.Link)
	}
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Code: code, Device: dev(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Account.UserID != admin.Account.UserID {
		t.Fatalf("code logged in as %+v", resp.Account)
	}
	devs, _ := r.s.Devices(ctx, admin.DeviceCredential)
	if len(devs) != 2 || devs[1].Kind != protocol.KindServer {
		t.Fatalf("devices = %+v", devs)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Code: code, Device: dev(protocol.KindServer)}); err != ErrBadCode {
		t.Fatalf("reused code: %v", err)
	}
	lc2, _ := r.s.LoginCode(ctx, admin.DeviceCredential)
	r.now = r.now.Add(LoginCodeTTL + time.Second)
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Code: strings.TrimPrefix(lc2.Link, "https://srv.test#"), Device: dev(protocol.KindServer)}); err != ErrBadCode {
		t.Fatalf("expired code: %v", err)
	}
	if _, err := r.s.LoginCode(ctx, "forged"); err != ErrUnauthorized {
		t.Fatalf("code without credential: %v", err)
	}
}

func TestLoginCodeKeptWhenTailnetFails(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA")
	lc, _ := r.s.LoginCode(ctx, admin.DeviceCredential)
	code := strings.TrimPrefix(lc.Link, "https://srv.test#")
	r.ts.FailKeys(true)
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Code: code, Device: dev(protocol.KindServer)}); err == nil {
		t.Fatal("login without tailnet key succeeded")
	}
	r.ts.FailKeys(false)
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Code: code, Device: dev(protocol.KindServer)}); err != nil {
		t.Fatalf("retry after tailnet failure: %v", err)
	}
}

func TestTokenAndRegister(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d := dev(protocol.KindComputer)
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: d})
	if err != nil {
		t.Fatal(err)
	}
	cred := resp.DeviceCredential
	// Token is available immediately after login (bound to device pubkey, optional tailnet node, decision 0049).
	trBefore, err := r.s.Token(ctx, cred)
	if err != nil {
		t.Fatalf("token before register: %v", err)
	}
	srvPub, _ := base64.StdEncoding.DecodeString(r.s.Pubkey())
	devPub, _ := peerlink.DecodePubkey(d.Pubkey)
	cBefore, err := token.Verify(ed25519.PublicKey(srvPub), trBefore.Token, r.now)
	if err != nil || cBefore.Key != token.KeyHash(devPub) || cBefore.Node != "" {
		t.Fatalf("claims before register = %+v err=%v", cBefore, err)
	}
	if err := r.s.Register(ctx, cred, protocol.RegisterDeviceRequest{NodeID: "nA"}); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Register(ctx, cred, protocol.RegisterDeviceRequest{NodeID: "nZ"}); err != ErrNodeTaken {
		t.Fatalf("rebind to another node: %v", err)
	}
	other, _ := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindServer)})
	if err := r.s.Register(ctx, other.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nA"}); err != ErrNodeTaken {
		t.Fatalf("second device claims the same node: %v", err)
	}
	tr, err := r.s.Token(ctx, cred)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := base64.StdEncoding.DecodeString(r.s.Pubkey())
	c, err := token.Verify(ed25519.PublicKey(pub), tr.Token, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if c.User != resp.Account.UserID || c.Device != resp.DeviceID || c.Key != token.KeyHash(devPub) || c.Node != "nA" || c.Expires-c.IssuedAt != int64(TokenTTL/time.Second) {
		t.Fatalf("claims = %+v", c)
	}
	if _, err := r.s.Token(ctx, "forged"); err != ErrUnauthorized {
		t.Fatalf("forged credential: %v", err)
	}
}

func TestRemoveDevice(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	mac := r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	srv := r.device(t, "admin", adminPass, protocol.KindServer, "nSrv")
	adminCred := mac.DeviceCredential
	mom := r.invite(t, adminCred, "mom", "longenough")
	momMac := r.device(t, "mom", "longenough", protocol.KindComputer, "nMom")
	if _, err := r.s.PutShare(ctx, srv.DeviceCredential, srv.DeviceID, protocol.PutShareRequest{UserID: mom.UserID}); err != nil {
		t.Fatal(err)
	}

	devs, _ := r.s.Devices(ctx, adminCred)
	if len(devs) != 2 || !devs[0].Current || devs[1].Current || devs[0].NodeID != "nMac" {
		t.Fatalf("devices = %+v", devs)
	}
	if err := r.s.RemoveDevice(ctx, adminCred, momMac.DeviceID); err != ErrNotFound {
		t.Fatalf("remove another account's device: %v", err)
	}
	if err := r.s.RemoveDevice(ctx, adminCred, srv.DeviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Token(ctx, srv.DeviceCredential); err != ErrUnauthorized {
		t.Fatalf("token of removed device: %v", err)
	}
	if got := r.ts.Deleted(); !slices.Equal(got, []string{"nSrv"}) {
		t.Fatalf("tailnet deletions = %v", got)
	}
	tr, _ := r.s.Trust(ctx, adminCred)
	if !slices.Contains(tr.RemovedDevices, srv.DeviceID) {
		t.Fatalf("trust = %+v", tr)
	}
	if acc, _ := r.s.AccessibleDevices(ctx, momMac.DeviceCredential); len(acc) != 1 {
		t.Fatalf("mom still sees the removed shared device: %+v", acc)
	}
	if err := r.s.RemoveDevice(ctx, adminCred, srv.DeviceID); err != ErrNotFound {
		t.Fatalf("remove twice: %v", err)
	}
	r.now = r.now.Add(TokenTTL + 2*time.Hour)
	tr, _ = r.s.Trust(ctx, adminCred)
	if slices.Contains(tr.RemovedDevices, srv.DeviceID) {
		t.Fatal("removed devices list keeps growing after its tokens expired")
	}

	if err := r.s.Logout(ctx, adminCred); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Devices(ctx, adminCred); err != ErrUnauthorized {
		t.Fatalf("after logout: %v", err)
	}
}

func TestNodeDeletionRetries(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	mac := r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	srv := r.device(t, "admin", adminPass, protocol.KindServer, "nSrv")
	r.ts.FailDeletes(true)
	if err := r.s.RemoveDevice(ctx, mac.DeviceCredential, srv.DeviceID); err != nil {
		t.Fatalf("remove while the Tailscale API fails: %v", err)
	}
	if _, err := r.s.Token(ctx, srv.DeviceCredential); err != ErrUnauthorized {
		t.Fatalf("credential still works: %v", err)
	}
	r.s.DeleteNodes(ctx)
	if len(r.ts.Deleted()) != 0 {
		t.Fatal("deleted while failing")
	}
	r.ts.FailDeletes(false)
	r.s.DeleteNodes(ctx)
	r.s.DeleteNodes(ctx)
	if got := r.ts.Deleted(); !slices.Equal(got, []string{"nSrv"}) {
		t.Fatalf("deleted = %v", got)
	}
}

func TestPasswordChangeAndAdmin(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA").DeviceCredential
	mom := r.invite(t, admin, "mom", "longenough")
	momDev := r.device(t, "mom", "longenough", protocol.KindComputer, "nMom")

	if err := r.s.ChangePassword(ctx, momDev.DeviceCredential, protocol.ChangePasswordRequest{OldPassword: "wrong", NewPassword: "newpassword"}); err != ErrWrongPass {
		t.Fatalf("wrong old password: %v", err)
	}
	if err := r.s.ChangePassword(ctx, momDev.DeviceCredential, protocol.ChangePasswordRequest{OldPassword: "longenough", NewPassword: "short"}); err == nil {
		t.Fatal("short new password accepted")
	}
	if err := r.s.ChangePassword(ctx, momDev.DeviceCredential, protocol.ChangePasswordRequest{OldPassword: "longenough", NewPassword: "newpassword"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Token(ctx, momDev.DeviceCredential); err != nil {
		t.Fatalf("logged-in device after a password change: %v", err)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: "newpassword", Device: dev(protocol.KindPhone)}); err != nil {
		t.Fatal(err)
	}

	if _, err := r.s.AdminUsers(ctx, momDev.DeviceCredential); err != ErrForbidden {
		t.Fatalf("non-admin lists users: %v", err)
	}
	if _, err := r.s.ResetPassword(ctx, momDev.DeviceCredential, mom.UserID); err != ErrForbidden {
		t.Fatalf("non-admin resets: %v", err)
	}
	for range MaxFailures {
		_, _ = r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: "bad", Device: dev(protocol.KindPhone)})
	}
	reset, err := r.s.ResetPassword(ctx, admin, mom.UserID)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: reset.TemporaryPassword, Device: dev(protocol.KindPhone)})
	if err != nil {
		t.Fatalf("login with the temporary password (also lifts the lock): %v", err)
	}
	if !resp.Account.MustChangePassword {
		t.Fatal("temporary password does not have to be changed")
	}
	if err := r.s.ChangePassword(ctx, resp.DeviceCredential, protocol.ChangePasswordRequest{OldPassword: reset.TemporaryPassword, NewPassword: "mynewpassword"}); err != nil {
		t.Fatal(err)
	}
	if acc, _ := r.s.Account(ctx, resp.DeviceCredential); acc.MustChangePassword {
		t.Fatal("must change password after changing it")
	}

	users, err := r.s.AdminUsers(ctx, admin)
	if err != nil || len(users) != 2 || users[1].Login != "mom" || users[1].Devices != 3 {
		t.Fatalf("users = %+v %v", users, err)
	}
	adminID := users[0].UserID
	if err := r.s.SetDisabled(ctx, admin, adminID, true); err == nil {
		t.Fatal("admin disabled themselves")
	}
	if err := r.s.SetDisabled(ctx, admin, mom.UserID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Token(ctx, momDev.DeviceCredential); err != ErrUnauthorized {
		t.Fatalf("disabled account's token: %v", err)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: "mynewpassword", Device: dev(protocol.KindPhone)}); err != ErrDisabled {
		t.Fatalf("disabled login: %v", err)
	}
	tr, _ := r.s.Trust(ctx, admin)
	if !slices.Contains(tr.DisabledUsers, mom.UserID) || !slices.Contains(tr.RemovedDevices, momDev.DeviceID) {
		t.Fatalf("trust = %+v", tr)
	}
	if got := r.ts.Deleted(); !slices.Contains(got, "nMom") {
		t.Fatalf("disabled account's nodes not deleted: %v", got)
	}
	if err := r.s.SetDisabled(ctx, admin, mom.UserID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: "mynewpassword", Device: dev(protocol.KindPhone)}); err != nil {
		t.Fatalf("restored login: %v", err)
	}
}

func TestShares(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	mac := r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	phone := r.device(t, "admin", adminPass, protocol.KindPhone, "nPhone")
	admin := mac.DeviceCredential
	mom := r.invite(t, admin, "mom", "longenough")
	momMac := r.device(t, "mom", "longenough", protocol.KindComputer, "nMom")
	dad := r.invite(t, admin, "dad", "longenough")

	sh, err := r.s.PutShare(ctx, admin, mac.DeviceID, protocol.PutShareRequest{UserID: mom.UserID})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sh.Workdirs, []string{"~/Rift/mom"}) || sh.Login != "mom" {
		t.Fatalf("share = %+v", sh)
	}
	if _, err := r.s.PutShare(ctx, admin, mac.DeviceID, protocol.PutShareRequest{UserID: mom.UserID, Workdirs: []string{"/srv/mom/../mom", "~/proj/"}}); err != nil {
		t.Fatal(err)
	}
	list, _ := r.s.Shares(ctx, admin, mac.DeviceID)
	if len(list) != 1 || !slices.Equal(list[0].Workdirs, []string{"/srv/mom", "~/proj"}) {
		t.Fatalf("shares = %+v", list)
	}
	for name, req := range map[string]protocol.PutShareRequest{
		"relative dir":  {UserID: mom.UserID, Workdirs: []string{"proj"}},
		"whole home":    {UserID: mom.UserID, Workdirs: []string{"~/"}},
		"root":          {UserID: mom.UserID, Workdirs: []string{"/"}},
		"unknown user":  {UserID: "u_nope"},
		"share to self": {UserID: mac.Account.UserID},
	} {
		if _, err := r.s.PutShare(ctx, admin, mac.DeviceID, req); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if _, err := r.s.PutShare(ctx, admin, phone.DeviceID, protocol.PutShareRequest{UserID: mom.UserID}); err == nil {
		t.Fatal("phone shared")
	}
	if _, err := r.s.PutShare(ctx, momMac.DeviceCredential, mac.DeviceID, protocol.PutShareRequest{UserID: dad.UserID}); err != ErrNotFound {
		t.Fatalf("someone else shares my device: %v", err)
	}
	if err := r.s.DeleteShare(ctx, momMac.DeviceCredential, mac.DeviceID, mom.UserID); err != ErrNotFound {
		t.Fatalf("someone else unshares my device: %v", err)
	}

	acc, err := r.s.AccessibleDevices(ctx, momMac.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	if len(acc) != 2 || !acc[0].Mine || acc[0].DeviceID != momMac.DeviceID || acc[1].Mine || acc[1].DeviceID != mac.DeviceID ||
		acc[1].OwnerName != "admin" || !slices.Equal(acc[1].Workdirs, []string{"/srv/mom", "~/proj"}) {
		t.Fatalf("accessible = %+v", acc)
	}
	own, _ := r.s.AccessibleDevices(ctx, admin)
	if len(own) != 1 || own[0].DeviceID != mac.DeviceID {
		t.Fatalf("admin's accessible devices (no phone) = %+v", own)
	}
	tr, _ := r.s.Trust(ctx, admin)
	if tr.OwnerID != mac.Account.UserID || len(tr.Shares) != 1 || tr.Shares[0].UserID != mom.UserID {
		t.Fatalf("trust = %+v", tr)
	}
	users, _ := r.s.Users(ctx, momMac.DeviceCredential)
	if len(users) != 2 || users[0].Login != "admin" || users[1].Login != "dad" {
		t.Fatalf("users = %+v", users)
	}

	if err := r.s.DeleteShare(ctx, admin, mac.DeviceID, mom.UserID); err != nil {
		t.Fatal(err)
	}
	if acc, _ := r.s.AccessibleDevices(ctx, momMac.DeviceCredential); len(acc) != 1 {
		t.Fatalf("after unshare = %+v", acc)
	}

	// A disabled owner's devices are no longer usable by those they were shared with.
	momShared, _ := r.s.PutShare(ctx, momMac.DeviceCredential, momMac.DeviceID, protocol.PutShareRequest{UserID: dad.UserID})
	_ = momShared
	dadDev := r.device(t, "dad", "longenough", protocol.KindComputer, "nDad")
	if acc, _ := r.s.AccessibleDevices(ctx, dadDev.DeviceCredential); len(acc) != 2 {
		t.Fatalf("dad before disable = %+v", acc)
	}
	if err := r.s.SetDisabled(ctx, admin, mom.UserID, true); err != nil {
		t.Fatal(err)
	}
	if acc, _ := r.s.AccessibleDevices(ctx, dadDev.DeviceCredential); len(acc) != 1 {
		t.Fatalf("dad after mom disabled = %+v", acc)
	}
}

func TestSecretsNeverStoredOrLogged(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	ctx := context.Background()
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	mac := r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	inv, _ := r.s.CreateInvite(ctx, mac.DeviceCredential, protocol.CreateInviteRequest{DisplayName: "Mom"})
	lc, _ := r.s.LoginCode(ctx, mac.DeviceCredential)
	// Unexpected errors are logged; none of them may carry a secret.
	r.ts.FailKeys(true)
	body, _ := json.Marshal(protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)})
	resp, err := http.Post(srv.URL+"/v1/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	_, _ = r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: "a typo of the password", Device: dev(protocol.KindComputer)})
	r.s.Close()
	secrets := []string{adminPass, "a typo of the password", mac.DeviceCredential, mac.AuthKey, inviteCode(t, inv.Link), strings.TrimPrefix(lc.Link, "https://srv.test#")}
	files, _ := filepath.Glob(filepath.Join(r.dir, "accounts.db*"))
	if len(files) == 0 {
		t.Fatal("no database files")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, s := range secrets {
			if bytes.Contains(b, []byte(s)) {
				t.Fatalf("%s contains a plaintext secret", f)
			}
		}
	}
	if logs.Len() == 0 {
		t.Fatal("the failing login logged nothing; the test does not exercise logging")
	}
	for _, s := range secrets {
		if strings.Contains(logs.String(), s) {
			t.Fatalf("log contains a secret: %s", logs.String())
		}
	}
}

func TestHTTP(t *testing.T) {
	r := newRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()

	do := func(method, path, cred string, body any) (int, string) {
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

	if st, body := do("POST", "/v1/login", "", protocol.LoginRequest{Login: "admin", Password: "nope", Device: dev(protocol.KindComputer)}); st != 401 || !strings.Contains(body, "登录名或密码不对") {
		t.Fatalf("bad login = %d %s", st, body)
	}
	st, body := do("POST", "/v1/login", "", protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)})
	var login protocol.LoginResponse
	if st != 200 || json.Unmarshal([]byte(body), &login) != nil {
		t.Fatalf("login = %d %s", st, body)
	}
	cred := login.DeviceCredential
	if st, _ := do("POST", "/v1/devices/register", cred, protocol.RegisterDeviceRequest{NodeID: "nA"}); st != 200 {
		t.Fatalf("register = %d", st)
	}
	for _, c := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"POST", "/v1/token", nil, 200},
		{"GET", "/v1/trust", nil, 200},
		{"GET", "/v1/account", nil, 200},
		{"GET", "/v1/devices", nil, 200},
		{"GET", "/v1/accessible-devices", nil, 200},
		{"GET", "/v1/users", nil, 200},
		{"POST", "/v1/login-codes", nil, 200},
		{"GET", "/v1/admin/users", nil, 200},
		{"POST", "/v1/admin/invites", protocol.CreateInviteRequest{DisplayName: "Mom"}, 200},
		{"GET", "/v1/devices/" + login.DeviceID + "/shares", nil, 200},
		{"PUT", "/v1/devices/" + login.DeviceID + "/shares", protocol.PutShareRequest{UserID: "u_nope"}, 400},
		{"DELETE", "/v1/devices/d_nope", nil, 404},
		{"PUT", "/v1/password", protocol.ChangePasswordRequest{OldPassword: "x", NewPassword: "newpassword"}, 403},
		{"POST", "/v1/admin/users/u_nope/reset-password", nil, 404},
	} {
		if st, body := do(c.method, c.path, cred, c.body); st != c.want {
			t.Errorf("%s %s = %d %s, want %d", c.method, c.path, st, body, c.want)
		}
		if st, _ := do(c.method, c.path, "", c.body); st != 401 {
			t.Errorf("%s %s without credential = %d", c.method, c.path, st)
		}
	}
	if st, _ := do("POST", "/v1/login", "", "not an object"); st != 400 {
		t.Fatalf("bad body = %d", st)
	}
	for _, gone := range []string{"/v1/join", "/v1/join-codes"} {
		if st, _ := do("POST", gone, cred, nil); st != 404 && st != 405 {
			t.Fatalf("%s still served: %d", gone, st)
		}
	}
	if st, _ := do("POST", "/v1/logout", cred, nil); st != 200 {
		t.Fatalf("logout = %d", st)
	}
	if st, _ := do("GET", "/v1/trust", cred, nil); st != 401 {
		t.Fatalf("trust after logout = %d", st)
	}
}

func TestInvitePage(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	admin := r.device(t, "admin", adminPass, protocol.KindComputer, "nA").DeviceCredential
	inv, _ := r.s.CreateInvite(ctx, admin, protocol.CreateInviteRequest{DisplayName: "<b>Mom</b>"})
	path := "/invite/" + inviteCode(t, inv.Link)

	get := func(p string) (int, string, http.Header) {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String(), resp.Header
	}
	post := func(form url.Values) (int, string) {
		resp, err := http.PostForm(srv.URL+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}
	st, body, h := get(path)
	if st != 200 || !strings.Contains(body, "&lt;b&gt;Mom&lt;/b&gt;") || strings.Contains(body, "<b>Mom</b>") || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("page = %d %s", st, body)
	}
	if st, body, _ := get("/invite/forged"); st != 404 || !strings.Contains(body, "邀请链接无效") {
		t.Fatalf("forged invite page = %d %s", st, body)
	}
	if st, body := post(url.Values{"login": {"mom"}, "password": {"longenough"}, "password2": {"different!"}}); st != 400 || !strings.Contains(body, "两次输入的密码不一样") {
		t.Fatalf("mismatch = %d %s", st, body)
	}
	if st, body := post(url.Values{"login": {"m"}, "password": {"longenough"}, "password2": {"longenough"}}); st != 400 || !strings.Contains(body, "登录名要") {
		t.Fatalf("bad login = %d %s", st, body)
	}
	if st, body := post(url.Values{"login": {"mom"}, "password": {"longenough"}, "password2": {"longenough"}}); st != 200 || !strings.Contains(body, "账号已创建") {
		t.Fatalf("accept = %d %s", st, body)
	}
	if _, err := r.s.Login(ctx, protocol.LoginRequest{Login: "mom", Password: "longenough", Device: dev(protocol.KindComputer)}); err != nil {
		t.Fatalf("login after accepting in the browser: %v", err)
	}
	if st, _, _ := get(path); st != 404 {
		t.Fatalf("used invite page = %d", st)
	}
}

// Attempts in flight count against the limit, so a burst of parallel guesses gets no more than MaxFailures tries.
func TestLoginLockoutConcurrent(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	const bad = 3 * MaxFailures
	var inside atomic.Int32
	release := make(chan struct{})
	r.s.checkPass = func(h, p string) bool {
		if p == "bad" {
			inside.Add(1)
			<-release
		}
		return checkPassword(h, p)
	}
	try := func(pass string) error {
		_, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: pass, Device: dev(protocol.KindComputer)})
		return err
	}
	var wg sync.WaitGroup
	for range bad {
		wg.Go(func() { _ = try("bad") })
	}
	deadline := time.Now().Add(5 * time.Second)
	for inside.Load() < bad {
		if time.Now().After(deadline) {
			t.Fatalf("only %d guesses in flight", inside.Load())
		}
		time.Sleep(time.Millisecond)
	}
	err := try(adminPass)
	close(release)
	wg.Wait()
	if err != ErrBadLogin {
		t.Fatalf("right password after %d parallel guesses: %v, want locked", bad, err)
	}
}

// Paths such as /v1/invites/{code}/accept carry secrets, so an unexpected error logs the route pattern instead.
func TestReplyLogOmitsPath(t *testing.T) {
	var buf strings.Builder
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/invites/{code}/accept", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, nil, errors.New("disk full"))
	})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/v1/invites/sekrit-code/accept", nil))
	if w.Code != http.StatusBadGateway || strings.Contains(buf.String(), "sekrit-code") || !strings.Contains(buf.String(), "disk full") {
		t.Fatalf("status %d, log %q", w.Code, buf.String())
	}
}

func TestRelayOnlyServerAndInfo(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	s, err := Open(ctx, Options{
		DataDir: t.TempDir(), PublicURL: "https://srv.test",
		Now: func() time.Time { return now }, PasswordIterations: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Init(ctx, "admin", adminPass); err != nil {
		t.Fatal(err)
	}

	// Server without Tailscale OAuth reports tailnet=false, relay=true.
	hs := httptest.NewServer(s.Handler())
	defer hs.Close()
	resp, err := http.Get(hs.URL + "/v1/server-info")
	if err != nil {
		t.Fatal(err)
	}
	var info protocol.ServerInfo
	_ = json.NewDecoder(resp.Body).Decode(&info)
	resp.Body.Close()
	if info.Protocol != protocol.Version || info.Tailnet || !info.Relay {
		t.Fatalf("server-info = %+v", info)
	}

	// Devices log in without needing Tailscale credentials; auth_key is empty.
	a, err := s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)})
	if err != nil || a.AuthKey != "" {
		t.Fatalf("relay-only login: %+v err=%v", a, err)
	}
	b, err := s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindServer)})
	if err != nil || b.AuthKey != "" {
		t.Fatalf("relay-only login b: %+v err=%v", b, err)
	}
	phone, err := s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindPhone)})
	if err != nil {
		t.Fatal(err)
	}

	// TailnetKey fails cleanly when server has no tailnet.
	if _, err := s.TailnetKey(ctx, a.DeviceCredential); err != ErrNoTailnet {
		t.Fatalf("TailnetKey without tailnet = %v", err)
	}

	// Relay authorization: owner can dial computer/server, cannot dial phone, cannot dial other user's unshared device.
	if _, ok, _ := s.authorizeRelayDial(ctx, relay.Caller{DeviceID: a.DeviceID, UserID: a.Account.UserID}, b.DeviceID); !ok {
		t.Fatal("owner should be allowed to dial own server")
	}
	if _, ok, _ := s.authorizeRelayDial(ctx, relay.Caller{DeviceID: a.DeviceID, UserID: a.Account.UserID}, phone.DeviceID); ok {
		t.Fatal("dialing a phone must be denied")
	}

	// Control connection reflects in AccessibleDevices.RelayOnline.
	ln := relay.Listen(ctx, relay.ListenerOptions{ServerURL: hs.URL, Credential: b.DeviceCredential, BackoffBase: 10 * time.Millisecond})
	defer ln.Close()
	for deadline := time.Now().Add(3 * time.Second); !s.RelayHub().IsOnline(b.DeviceID); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("b never came online on relay")
		}
	}
	list, err := s.AccessibleDevices(ctx, a.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	foundOnline := false
	for _, item := range list {
		if item.DeviceID == b.DeviceID && item.RelayOnline && item.Pubkey != "" {
			foundOnline = true
		}
	}
	if !foundOnline {
		t.Fatalf("expected b relay_online=true with pubkey in %+v", list)
	}

	// Daily relay usage accumulation.
	if err := s.recordRelayUsage(ctx, a.Account.UserID, 1200, 3400); err != nil {
		t.Fatal(err)
	}
	if err := s.recordRelayUsage(ctx, a.Account.UserID, 800, 600); err != nil {
		t.Fatal(err)
	}
	up, down, err := s.RelayUsage(ctx, now.UTC().Format("2006-01-02"), a.Account.UserID)
	if err != nil || up != 2000 || down != 4000 {
		t.Fatalf("usage = (%d, %d, %v), want (2000, 4000)", up, down, err)
	}

	// Disabling both relay and tailnet refuses login.
	sOff, err := Open(ctx, Options{DataDir: t.TempDir(), PublicURL: "https://srv.test", RelayDisabled: true, PasswordIterations: 1000})
	if err != nil {
		t.Fatal(err)
	}
	defer sOff.Close()
	_ = sOff.Init(ctx, "admin", adminPass)
	if _, err := sOff.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)}); err != ErrNoTransport {
		t.Fatalf("no-transport login = %v, want ErrNoTransport", err)
	}
}

// A record from before device keys keeps a working credential but is refused tokens (relay-and-connectivity.md 9.4).
func TestTokenRefusedWithoutPubkey(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	resp, err := r.s.Login(ctx, protocol.LoginRequest{Login: "admin", Password: adminPass, Device: dev(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.db.ExecContext(ctx, `UPDATE devices SET pubkey = '' WHERE id = ?`, resp.DeviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Trust(ctx, resp.DeviceCredential); err != nil {
		t.Fatalf("trust for an old record = %v, want it to still work", err)
	}
	if _, err := r.s.Token(ctx, resp.DeviceCredential); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("token for an old record = %v, want ErrUnauthorized", err)
	}
}
