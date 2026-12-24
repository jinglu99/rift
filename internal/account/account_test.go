package account

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/servertest"
	"rift/internal/tailnet"
)

type memNet struct {
	id   string
	fail bool
	// hang makes Up wait for its context, as tsnet does when it cannot reach the control server.
	hang bool
	keys *[]string
	// state is where the node ID is kept between starts, as tsnet keeps it.
	state  string
	closed bool
}

func (n *memNet) Up(ctx context.Context, key, _ string) error {
	*n.keys = append(*n.keys, key)
	if n.hang {
		<-ctx.Done()
		return ctx.Err()
	}
	if n.fail {
		return errors.New("tailnet down")
	}
	// A network made without a state directory has no node ID to keep.
	if n.state == "" {
		return nil
	}
	if err := os.MkdirAll(n.state, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(n.state, "node-id"), []byte(n.id), 0o600)
}
func (n *memNet) Self() tailnet.Peer               { return tailnet.Peer{NodeID: n.id} }
func (n *memNet) Listen(int) (net.Listener, error) { return nil, errors.New("unused") }
func (n *memNet) Dial(context.Context, string, int) (net.Conn, error) {
	return nil, errors.New("unused")
}
func (n *memNet) WhoIs(context.Context, string) (tailnet.Peer, error) {
	return tailnet.Peer{}, errors.New("unused")
}
func (n *memNet) Peers(context.Context) ([]tailnet.Peer, error) { return nil, nil }
func (n *memNet) Changes() <-chan struct{}                      { return nil }
func (n *memNet) Close() error                                  { n.closed = true; return nil }

type rig struct {
	srv  *servertest.Rig
	dir  string
	opt  Options
	keys []string
	fail bool
	hang bool
	nets int
	node string

	mu       sync.Mutex
	now      time.Time
	started  int
	stopped  []bool
	switched int
	trusts   []protocol.Trust
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{srv: servertest.New(t), dir: t.TempDir(), now: time.Unix(1_800_000_000, 0), node: "node"}
	r.opt = Options{DataDir: r.dir, Name: "mac", Platform: "darwin/arm64", Home: "/home/me",
		// As with tsnet, a node keeps its ID while its state directory exists and gets a new one after a
		// fresh join.
		NewNetwork: func(state string) tailnet.Network {
			id, err := os.ReadFile(filepath.Join(state, "node-id"))
			if err != nil {
				r.nets++
				id = []byte(r.node + string(rune('A'+r.nets-1)))
			}
			return &memNet{id: string(id), fail: r.fail, hang: r.hang, keys: &r.keys, state: state}
		},
		Now:     func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		Refresh: time.Hour,
		Start:   func(*Session) error { r.mu.Lock(); r.started++; r.mu.Unlock(); return nil },
		Stopped: func(removed bool) { r.mu.Lock(); r.stopped = append(r.stopped, removed); r.mu.Unlock() },
		Switch:  func(context.Context) error { r.switched++; return nil },
		TrustChanged: func(_, n protocol.Trust) {
			r.mu.Lock()
			r.trusts = append(r.trusts, n)
			r.mu.Unlock()
		},
	}
	return r
}

func (r *rig) open(t *testing.T) *Manager {
	t.Helper()
	m, err := Open(context.Background(), r.opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func (r *rig) login(login, password string) protocol.LocalLoginRequest {
	return protocol.LocalLoginRequest{ServerURL: r.srv.URL, Login: login, Password: password}
}

// trustChanges is how many times TrustChanged has run.
func (r *rig) trustChanges() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.trusts)
}

func adminDevices(t *testing.T, r *rig) []protocol.AccountDevice {
	t.Helper()
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	list, err := r.srv.Server.Devices(context.Background(), admin.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	var out []protocol.AccountDevice
	for _, d := range list {
		if d.Name == "mac" {
			out = append(out, d)
		}
	}
	return out
}

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error", err)
	}
	return e
}

func filesContain(t *testing.T, dir, secret string) bool {
	t.Helper()
	found := false
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
				found = true
			}
		}
		return nil
	})
	return found
}

func TestLoginAndLogout(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	ctx := context.Background()
	if st := m.Status(); st.LoggedIn {
		t.Fatalf("fresh status = %+v", st)
	}
	if _, ok := m.Trust(); ok {
		t.Fatal("trust before login")
	}

	e := asError(t, m.Login(ctx, r.login("admin", "wrong password")))
	if e.Status != http.StatusUnauthorized || e.Msg != "登录名或密码不对" {
		t.Fatalf("wrong password = %+v", e)
	}
	e = asError(t, m.Login(ctx, protocol.LocalLoginRequest{ServerURL: "http://rift.example.com", Login: "admin", Password: "x"}))
	if e.Status != http.StatusBadRequest {
		t.Fatalf("http server = %+v", e)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed login left account.json")
	}

	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	st := m.Status()
	if !st.LoggedIn || st.Account == nil || st.Account.Login != "admin" || st.ServerURL != r.srv.URL || st.DeviceID == "" || !st.ServerOnline {
		t.Fatalf("status = %+v", st)
	}
	if len(r.keys) != 1 || r.keys[0] == "" || r.started != 1 {
		t.Fatalf("keys = %v started = %d", r.keys, r.started)
	}
	if fi, err := os.Stat(filepath.Join(r.dir, "account.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("account.json = %v %v", fi, err)
	}
	if filesContain(t, r.dir, servertest.AdminPassword) {
		t.Fatal("password written to disk")
	}
	trust, ok := m.Trust()
	if !ok || trust.Owner != st.Account.UserID || len(trust.Pubkey) == 0 {
		t.Fatalf("trust = %+v %v", trust, ok)
	}
	if devs := adminDevices(t, r); len(devs) != 1 || devs[0].NodeID != "nodeA" || devs[0].Kind != protocol.KindComputer {
		t.Fatalf("server devices = %+v", devs)
	}
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != ErrLoggedIn {
		t.Fatalf("second login = %v", err)
	}

	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.LoggedIn {
		t.Fatalf("status after logout = %+v", st)
	}
	if len(r.stopped) != 1 || r.stopped[0] {
		t.Fatalf("stopped = %v", r.stopped)
	}
	for _, f := range []string{"account.json", "trust.json", "peers.json", "tailnet"} {
		if _, err := os.Stat(filepath.Join(r.dir, f)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s kept after logout", f)
		}
	}
	if _, err := os.Stat(filepath.Join(r.dir, "last_account.json")); err != nil {
		t.Fatal("last account not kept")
	}
	if devs := adminDevices(t, r); len(devs) != 0 {
		t.Fatalf("device still on server after logout: %+v", devs)
	}
	if err := m.Logout(ctx); err != ErrNotLoggedIn {
		t.Fatalf("logout twice = %v", err)
	}
	// Same account again: no switch needed and history kept.
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil || r.switched != 0 {
		t.Fatalf("relogin = %v switched = %d", err, r.switched)
	}
}

func TestLoginFailureRevokesCredential(t *testing.T) {
	r := newRig(t)
	r.srv = servertest.NewTailnetOnly(t)
	m := r.open(t)
	r.fail = true
	e := asError(t, m.Login(context.Background(), r.login("admin", servertest.AdminPassword)))
	if e.Status != http.StatusBadGateway || m.Status().LoggedIn {
		t.Fatalf("tailnet failure = %+v", e)
	}
	if devs := adminDevices(t, r); len(devs) != 0 {
		t.Fatalf("abandoned device kept on server: %+v", devs)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed login left account.json")
	}
	r.fail = false
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatalf("retry = %v", err)
	}
}

func TestTailnetFailureFallsBackToRelay(t *testing.T) {
	r := newRig(t)
	r.fail = true
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatalf("login should fall back to relay: %v", err)
	}
	st := m.Status()
	if !st.LoggedIn || st.Tailnet || !st.ServerRelay || !st.ServerTailnet {
		t.Fatalf("status = %+v", st)
	}
	if m.Session().Network() != nil {
		t.Fatal("network should be nil after tailnet failure")
	}
}

func TestReopenDoesNotWaitForUnreachableTailnet(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	m.Close()

	r.hang = true
	r.opt.TailnetTimeout = 50 * time.Millisecond
	done := make(chan *Manager, 1)
	go func() {
		m2, err := Open(context.Background(), r.opt)
		if err != nil {
			t.Error(err)
		}
		done <- m2
	}()
	select {
	case m2 := <-done:
		if m2 == nil {
			return
		}
		t.Cleanup(m2.Close)
		if st := m2.Status(); !st.LoggedIn || st.Tailnet || !st.ServerRelay {
			t.Fatalf("status = %+v, want logged in over relay", st)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Open is still waiting for tailnet")
	}
}

func TestRelayOnlyServerLoginAndReopen(t *testing.T) {
	srv := servertest.NewRelayOnly(t)
	dir := t.TempDir()
	opt := Options{DataDir: dir, Name: "mac", Platform: "darwin/arm64", Refresh: time.Hour}
	m, err := Open(context.Background(), opt)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Login(context.Background(), protocol.LocalLoginRequest{ServerURL: srv.URL, Login: "admin", Password: servertest.AdminPassword}); err != nil {
		t.Fatalf("relay-only login: %v", err)
	}
	st := m.Status()
	if !st.LoggedIn || st.Tailnet || st.ServerTailnet || !st.ServerRelay {
		t.Fatalf("status = %+v", st)
	}
	if fi, err := os.Stat(filepath.Join(dir, "device.key")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("device.key = %v %v", fi, err)
	}
	// Wait for relay listener to come online.
	deadline := time.Now().Add(3 * time.Second)
	for !m.Status().RelayOnline && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if !m.Status().RelayOnline {
		t.Fatal("relay listener never came online")
	}
	id := st.DeviceID
	m.Close()

	m2, err := Open(context.Background(), opt)
	if err != nil {
		t.Fatalf("relay-only reopen: %v", err)
	}
	defer m2.Close()
	if st2 := m2.Status(); !st2.LoggedIn || st2.DeviceID != id || st2.Tailnet || !st2.ServerRelay {
		t.Fatalf("reopened status = %+v", st2)
	}
}

func TestOldLoginWithoutDeviceKeyCleared(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if err := os.Remove(filepath.Join(r.dir, "device.key")); err != nil {
		t.Fatal(err)
	}
	m2 := r.open(t)
	if m2.Status().LoggedIn {
		t.Fatal("old login without device.key should be cleared")
	}
	if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("account.json should have been removed")
	}
}

func TestSetTryDirectAndNoTailnet(t *testing.T) {
	r := newRig(t)
	var attached int
	r.opt.OnTailnetUp = func(tailnet.Network) { attached++ }
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); !st.Tailnet || !st.TryDirect {
		t.Fatalf("initial status = %+v", st)
	}
	if err := m.SetTryDirect(ctx, false); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.Tailnet || st.TryDirect {
		t.Fatalf("after direct off = %+v", st)
	}
	if err := m.SetTryDirect(ctx, true); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); !st.Tailnet || !st.TryDirect || attached != 1 {
		t.Fatalf("after direct on = %+v attached=%d", st, attached)
	}

	r2 := newRig(t)
	r2.opt.NoTailnet = true
	m2 := r2.open(t)
	if err := m2.Login(ctx, r2.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if st := m2.Status(); st.Tailnet || st.TryDirect {
		t.Fatalf("no-tailnet status = %+v", st)
	}
	if e := asError(t, m2.SetTryDirect(ctx, true)); e.Status != http.StatusConflict {
		t.Fatalf("no-tailnet enable = %+v", e)
	}
}

// A build without a tailnet (decision 0157) must not ask for join keys or offer direct connections, even when an older
// server still has Tailscale, and it must come back up over the relay after a restart.
func TestBuildWithoutTailnetUsesOnlyTheRelay(t *testing.T) {
	r := newRig(t)
	r.opt.NewNetwork = nil
	m := r.open(t)
	ctx := context.Background()
	check := func(when string, m *Manager) {
		t.Helper()
		m.RefreshNow(m.Session())
		if st := m.Status(); !st.LoggedIn || st.Tailnet || st.TryDirect || st.ServerTailnet || !st.ServerRelay {
			t.Fatalf("%s: status = %+v", when, st)
		}
		if e := asError(t, m.SetTryDirect(ctx, true)); e.Status != http.StatusConflict || strings.Contains(e.Msg, "--no-tailnet") {
			t.Fatalf("%s: turning direct on = %+v", when, e)
		}
	}
	if m.TryDirect() {
		t.Fatal("logged out: direct is on")
	}
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	check("after login", m)
	m.Close()
	check("after restart", r.open(t))
}

func TestRelayTrustChangedTriggersImmediateRefresh(t *testing.T) {
	r := newRig(t)
	r.srv = servertest.NewRelayOnly(t)
	r.opt.NewNetwork = nil
	r.opt.Refresh = time.Hour
	bob := r.srv.User(t, "bob", "bob password")
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !m.Status().RelayOnline && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if !m.Status().RelayOnline {
		t.Fatal("relay not online")
	}
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	if _, err := r.srv.Server.PutShare(ctx, admin.DeviceCredential, m.Status().DeviceID, protocol.PutShareRequest{UserID: bob.Account.UserID}); err != nil {
		t.Fatal(err)
	}
	m.RefreshNow(m.Session())
	if tr, _ := m.Trust(); len(tr.Shares) != 1 {
		t.Fatalf("shares before revoke = %+v", tr.Shares)
	}
	// DeleteShare pushes trust_changed over the relay control channel; manager refreshes immediately.
	if err := r.srv.Server.DeleteShare(ctx, admin.DeviceCredential, m.Status().DeviceID, bob.Account.UserID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if tr, _ := m.Trust(); len(tr.Shares) == 0 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("trust did not refresh promptly after relay trust_changed push")
}

func TestReopen(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	id := m.Status().DeviceID
	m.Close()
	m2 := r.open(t)
	if st := m2.Status(); !st.LoggedIn || st.DeviceID != id {
		t.Fatalf("reopened = %+v", st)
	}
	if len(r.keys) != 2 || r.keys[1] != "" {
		t.Fatalf("reopen used an auth key: %v", r.keys)
	}
	if _, ok := m2.Trust(); !ok {
		t.Fatal("no trust after reopen")
	}
	// The same node comes back, so rift-server accepts it under the same device instead of answering
	// that the device belongs to another login.
	if !isRegistered(m2) {
		t.Fatal("device not registered after reopen")
	}
}

func TestRemovedDeviceLogsOut(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	if err := r.srv.Server.RemoveDevice(ctx, admin.DeviceCredential, m.Status().DeviceID); err != nil {
		t.Fatal(err)
	}
	// The background refresh may already have noticed the removal.
	if sess := m.Session(); sess != nil {
		m.RefreshNow(sess)
	}
	// The status turns logged out before the files are cleared, so wait for both.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !m.Status().LoggedIn && errors.Is(err, os.ErrNotExist) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if m.Status().LoggedIn || len(r.stopped) != 1 || !r.stopped[0] {
		t.Fatalf("removed: logged in = %v stopped = %v", m.Status().LoggedIn, r.stopped)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("removed device kept account.json")
	}
	if _, err := os.Stat(filepath.Join(r.dir, "device.key")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("removed device kept its key")
	}
}

// Logging in again on the same device keeps the record rift-server has of it, so its name and shares stay (decision 0159).
func TestLoginAgainIsTheSameDevice(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	ctx := context.Background()
	in := func() string {
		t.Helper()
		if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
			t.Fatal(err)
		}
		return m.Status().DeviceID
	}
	first := in()
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(r.dir, "device.key")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("device.key after logout = %v %v", fi, err)
	}
	// A login that fails in between costs nothing.
	if err := m.Login(ctx, r.login("admin", "wrong password")); err == nil {
		t.Fatal("wrong password accepted")
	}
	if got := in(); got != first {
		t.Fatalf("login again = %s, want %s", got, first)
	}

	// Another account is another device, for either account.
	r.srv.User(t, "bob", "bob password")
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(r.dir, "device.key"))
	if err != nil {
		t.Fatal(err)
	}
	req := r.login("bob", "bob password")
	req.ConfirmSwitch = true
	if err := m.Login(ctx, req); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(r.dir, "device.key")); string(after) == string(before) || m.Status().DeviceID == first {
		t.Fatal("another account got the first account's device key")
	}
}

// A login that breaks off after the server accepted it leaves the device able to come back as itself.
func TestFailedLoginKeepsTheDeviceKey(t *testing.T) {
	r := newRig(t)
	fail := false
	r.opt.Start = func(*Session) error {
		if fail {
			return errors.New("boom")
		}
		return nil
	}
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	first := m.Status().DeviceID
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	fail = true
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err == nil {
		t.Fatal("login succeeded")
	}
	fail = false
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if got := m.Status().DeviceID; got != first {
		t.Fatalf("device = %s, want %s", got, first)
	}
}

func TestSwitchAccount(t *testing.T) {
	r := newRig(t)
	r.srv.User(t, "bob", "bob password")
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	e := asError(t, m.Login(ctx, r.login("bob", "bob password")))
	if e.Status != http.StatusConflict || e.SwitchFrom != "admin" || r.switched != 0 || m.Status().LoggedIn {
		t.Fatalf("unconfirmed switch = %+v switched = %d", e, r.switched)
	}
	bob := r.srv.Device(t, "bob", "bob password", protocol.KindServer)
	list, _ := r.srv.Server.Devices(ctx, bob.DeviceCredential)
	for _, d := range list {
		if d.Name == "mac" {
			t.Fatalf("unconfirmed switch left a device on the server: %+v", list)
		}
	}
	req := r.login("bob", "bob password")
	req.ConfirmSwitch = true
	if err := m.Login(ctx, req); err != nil || r.switched != 1 || m.Status().Account.Login != "bob" {
		t.Fatalf("confirmed switch = %v switched = %d", err, r.switched)
	}
}

func TestInviteAndCodeLinks(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindComputer)
	inv, err := r.srv.Server.CreateInvite(ctx, admin.DeviceCredential, protocol.CreateInviteRequest{DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}
	m := r.open(t)
	if err := m.Login(ctx, protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "carol", Password: "carol password"}); err != nil {
		t.Fatal(err)
	}
	if a := m.Status().Account; a.Login != "carol" || a.DisplayName != "Carol" {
		t.Fatalf("invited account = %+v", a)
	}

	code, err := r.srv.Server.LoginCode(ctx, admin.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	r2 := newRig(t)
	r2.srv = r.srv
	r2.node = "srv"
	m2 := r2.open(t)
	if err := m2.Login(ctx, protocol.LocalLoginRequest{CodeLink: code.Link}); err != nil {
		t.Fatal(err)
	}
	var kind string
	for _, d := range adminDevices(t, r2) {
		if d.NodeID == "srvA" {
			kind = d.Kind
		}
	}
	if kind != protocol.KindServer {
		t.Fatalf("code login kind = %q", kind)
	}
}

func TestRefreshTrustAndOffline(t *testing.T) {
	r := newRig(t)
	bob := r.srv.User(t, "bob", "bob password")
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	if _, err := r.srv.Server.PutShare(ctx, admin.DeviceCredential, m.Status().DeviceID, protocol.PutShareRequest{UserID: bob.Account.UserID}); err != nil {
		t.Fatal(err)
	}
	m.RefreshNow(m.Session())
	trust, _ := m.Trust()
	sh, ok := trust.Shares[bob.Account.UserID]
	if !ok || sh.Name != "bob" || len(sh.Workdirs) != 1 || sh.Workdirs[0] != "/home/me/Rift/bob" {
		t.Fatalf("share = %+v %v", trust.Shares, ok)
	}
	r.mu.Lock()
	n := len(r.trusts)
	r.mu.Unlock()
	if n == 0 {
		t.Fatal("TrustChanged not called")
	}
	if b, err := os.ReadFile(filepath.Join(r.dir, "trust.json")); err != nil || !strings.Contains(string(b), bob.Account.UserID) {
		t.Fatalf("trust.json = %s %v", b, err)
	}
	if st := m.Status(); st.TokenExpiresAt == "" {
		t.Fatalf("no token expiry: %+v", st)
	}

	r.srv.HTTP.Close()
	m.RefreshNow(m.Session())
	if st := m.Status(); !st.ServerOnline {
		t.Fatalf("offline reported at once: %+v", st)
	}
	r.mu.Lock()
	r.now = r.now.Add(time.Minute)
	r.mu.Unlock()
	st := m.Status()
	if st.ServerOnline || st.ServerOfflineSince == "" || st.TokenExpiresAt == "" || !st.LoggedIn {
		t.Fatalf("offline status = %+v", st)
	}
	if _, ok := m.Trust(); !ok {
		t.Fatal("trust dropped while offline")
	}
	// Logging out while the server is down still clears this device.
	if err := m.Logout(ctx); err != nil || m.Status().LoggedIn {
		t.Fatalf("offline logout = %v", err)
	}
}

// leavingServer stands in for rift-server going away in the middle of a refresh: on Hold the next account read is
// answered only on Release, and from Gone on every trust read fails. The refresh waiting at the account read has
// its snapshot already, so it applies it after a later refresh has failed.
type leavingServer struct {
	inner   http.Handler
	hold    atomic.Bool
	gone    atomic.Bool
	held    chan struct{}
	release chan struct{}
	holdOne sync.Once
	letGo   sync.Once
}

func (s *leavingServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/account":
		if s.hold.Load() {
			s.holdOne.Do(func() {
				close(s.held)
				<-s.release
			})
		}
	case "/v1/trust":
		if s.gone.Load() {
			http.Error(w, "rift-server is away", http.StatusServiceUnavailable)
			return
		}
	}
	s.inner.ServeHTTP(w, r)
}

func (s *leavingServer) Release() { s.letGo.Do(func() { close(s.release) }) }

func TestOlderReadDoesNotMarkServerBackOnline(t *testing.T) {
	r := newRig(t)
	// Without the relay control channel, the refresh right after login is the only one this test does not start.
	r.opt.NoRelayListen = true
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for r.trustChanges() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if n := r.trustChanges(); n != 1 {
		t.Fatalf("trust changes after login = %d, want 1", n)
	}
	s := &leavingServer{inner: r.srv.HTTP.Config.Handler, held: make(chan struct{}), release: make(chan struct{})}
	r.srv.HTTP.Config.Handler = s
	defer s.Release()
	// The next refresh gets its snapshot and is kept from applying it.
	s.hold.Store(true)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		m.RefreshNow(m.Session())
	}()
	select {
	case <-s.held:
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh did not ask for the account")
	}
	// The server goes away before the next refresh reads the snapshot.
	s.gone.Store(true)
	m.RefreshNow(m.Session())
	r.mu.Lock()
	r.now = r.now.Add(time.Minute)
	r.mu.Unlock()
	if st := m.Status(); st.ServerOnline || st.ServerOfflineSince == "" {
		t.Fatalf("offline status = %+v", st)
	}
	// The older snapshot is kept, but its refresh ending last must not say the server is back.
	s.Release()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the held refresh did not finish")
	}
	if st := m.Status(); st.ServerOnline || st.ServerOfflineSince == "" {
		t.Fatalf("older read marked the server online: %+v", st)
	}
	// A read that comes back after the failure does.
	s.gone.Store(false)
	m.RefreshNow(m.Session())
	if st := m.Status(); !st.ServerOnline || st.ServerOfflineSince != "" {
		t.Fatalf("status once the server is back = %+v", st)
	}
}

func TestExpandHome(t *testing.T) {
	for in, want := range map[string]string{"~/Rift/bob": "/home/me/Rift/bob", "/srv/x": "/srv/x", "~x": "~x"} {
		if got := ExpandHome(in, "/home/me"); got != want {
			t.Errorf("ExpandHome(%q) = %q", in, got)
		}
	}
}

// Asking to confirm a switch must not spend the one-time code or invite, so the confirmed retry still works.
func TestSwitchKeepsCodeAndInvite(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	bob := r.srv.User(t, "bob", "bob password")
	m := r.open(t)
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindComputer)

	code, err := r.srv.Server.LoginCode(ctx, bob.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	if e := asError(t, m.Login(ctx, protocol.LocalLoginRequest{CodeLink: code.Link})); e.Status != http.StatusConflict || e.SwitchFrom != "admin" {
		t.Fatalf("unconfirmed code switch = %+v", e)
	}
	if err := m.Login(ctx, protocol.LocalLoginRequest{CodeLink: code.Link, ConfirmSwitch: true}); err != nil || m.Status().Account.Login != "bob" {
		t.Fatalf("confirmed code switch = %v", err)
	}
	if err := m.Logout(ctx); err != nil {
		t.Fatal(err)
	}

	inv, err := r.srv.Server.CreateInvite(ctx, admin.DeviceCredential, protocol.CreateInviteRequest{DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}
	join := protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "carol", Password: "carol password"}
	if e := asError(t, m.Login(ctx, join)); e.Status != http.StatusConflict || e.SwitchFrom != "bob" {
		t.Fatalf("unconfirmed invite switch = %+v", e)
	}
	join.ConfirmSwitch = true
	if err := m.Login(ctx, join); err != nil || m.Status().Account.Login != "carol" {
		t.Fatalf("confirmed invite switch = %v", err)
	}
}

func TestConcurrentTailnetAttachJoinsOnce(t *testing.T) {
	r := newRig(t)
	var mu sync.Mutex
	var nets []*memNet
	attached := 0
	r.opt.NewNetwork = func(string) tailnet.Network {
		mu.Lock()
		defer mu.Unlock()
		n := &memNet{id: fmt.Sprintf("node%d", len(nets)), keys: new([]string)}
		nets = append(nets, n)
		return n
	}
	r.opt.OnTailnetUp = func(tailnet.Network) { mu.Lock(); attached++; mu.Unlock() }
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if err := m.SetTryDirect(ctx, false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	before := len(nets)
	mu.Unlock()

	// Turning direct back on races the background refresh; both see no tailnet and must not both join.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); _ = m.SetTryDirect(ctx, true) }()
		go func() { defer wg.Done(); m.RefreshNow(m.Session()) }()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if created := len(nets) - before; created != 1 || attached != 1 {
		t.Fatalf("created %d networks, attached %d times; want 1 and 1", created, attached)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A device record from before device keys still has a working credential, but rift-server refuses it tokens.
func TestRecordWithoutKeyLogsOut(t *testing.T) {
	r := newRig(t)
	var refuse atomic.Bool
	r.opt.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if refuse.Load() && req.URL.Path == "/v1/token" {
			return &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"error":"这台设备的登录已失效"}`)), Request: req}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})}
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	if len(adminDevices(t, r)) != 1 {
		t.Fatal("device not listed after login")
	}
	m.Close()

	refuse.Store(true)
	m2 := r.open(t)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !m2.Status().LoggedIn && errors.Is(err, os.ErrNotExist) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if m2.Status().LoggedIn {
		t.Fatal("a login the server refuses tokens to still looks logged in")
	}
	if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("account.json kept")
	}
	if d := adminDevices(t, r); len(d) != 0 {
		t.Fatalf("old record not removed on the server: %+v", d)
	}
}

// A token refused for a moment of server trouble is not a reason to log out.
func TestTokenServerErrorKeepsLogin(t *testing.T) {
	r := newRig(t)
	var fail atomic.Bool
	r.opt.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if fail.Load() && req.URL.Path == "/v1/token" {
			return &http.Response{StatusCode: http.StatusInternalServerError, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}, nil
		}
		return http.DefaultTransport.RoundTrip(req)
	})}
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	m.Close()
	fail.Store(true)
	m2 := r.open(t)
	m2.RefreshNow(m2.Session())
	if !m2.Status().LoggedIn {
		t.Fatal("a server error logged the device out")
	}
}
