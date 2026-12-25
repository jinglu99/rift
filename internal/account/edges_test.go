package account

import (
	"context"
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
	"rift/internal/server/servertest"
	"rift/internal/serverclient"
)

// A request that cannot be right is refused before rift-server is asked, so nothing there is spent.
func TestLoginRequestIsCheckedFirst(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	m := r.open(t)
	phoneRig := newRig(t)
	phoneRig.srv = r.srv
	phoneRig.opt.Kind = protocol.KindPhone
	phone := phoneRig.open(t)

	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindComputer)
	code, err := r.srv.Server.LoginCode(ctx, admin.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := r.srv.Server.CreateInvite(ctx, admin.DeviceCredential, protocol.CreateInviteRequest{DisplayName: "Mom"})
	if err != nil {
		t.Fatal(err)
	}
	good := r.login("admin", servertest.AdminPassword)
	for _, c := range []struct {
		name string
		m    *Manager
		mut  func(*protocol.LocalLoginRequest)
		want string
	}{
		{"login code on a phone", phone, func(q *protocol.LocalLoginRequest) { q.CodeLink = code.Link }, "登录码只能用来登录服务器"},
		{"unknown device kind", m, func(q *protocol.LocalLoginRequest) { q.Kind = "toaster" }, "不认识的设备类型"},
		{"invite link that is not one", m, func(q *protocol.LocalLoginRequest) { q.InviteLink = "https://srv.test/invite/" }, "邀请链接格式不对"},
		{"login link that is not one", m, func(q *protocol.LocalLoginRequest) { q.CodeLink = "nonsense" }, "登录码格式不对"},
		{"server address that is not one", m, func(q *protocol.LocalLoginRequest) { q.ServerURL = "rift.example.com" }, "服务端地址格式不对"},
		{"no login", m, func(q *protocol.LocalLoginRequest) { q.Login = "" }, "请填写登录名和密码"},
		{"no password", m, func(q *protocol.LocalLoginRequest) { q.Password = "" }, "请填写登录名和密码"},
	} {
		req := good
		c.mut(&req)
		if e := asError(t, c.m.Login(ctx, req)); e.Status != http.StatusBadRequest || !strings.Contains(e.Msg, c.want) {
			t.Errorf("%s: %+v", c.name, e)
		}
		if c.m.Status().LoggedIn {
			t.Errorf("%s: logged in", c.name)
		}
	}
	for _, dir := range []string{r.dir, phoneRig.dir} {
		if _, err := os.Stat(filepath.Join(dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a refused request left %s", filepath.Join(dir, "account.json"))
		}
	}
	if devs := adminDevices(t, r); len(devs) != 0 {
		t.Fatalf("a refused request left devices on the server: %+v", devs)
	}
	// The code and the invite were not spent by the refused requests.
	if err := m.Login(ctx, protocol.LocalLoginRequest{CodeLink: code.Link}); err != nil {
		t.Fatalf("login with the code afterwards: %v", err)
	}
	if _, err := r.srv.Server.AcceptInvite(ctx, strings.TrimPrefix(inv.Link, r.srv.URL+"/invite/"), protocol.AcceptInviteRequest{Login: "mom", Password: "longenough"}); err != nil {
		t.Fatalf("accept the invite afterwards: %v", err)
	}
}

// What rift-server said is passed on; where it runs and why it could not be reached are not.
func TestServerFailuresAreWordedForTheUser(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		status int
		want   string
	}{
		{"wrong password", &serverclient.StatusError{Status: http.StatusUnauthorized, Message: "登录名或密码不对"}, http.StatusUnauthorized, "登录名或密码不对"},
		{"server trouble", &serverclient.StatusError{Status: http.StatusServiceUnavailable, Message: "服务端暂时无法完成，请稍后再试"}, http.StatusBadGateway, "服务端暂时无法完成，请稍后再试"},
		{"status without a message", &serverclient.StatusError{Status: http.StatusBadGateway}, http.StatusBadGateway, "服务端返回了错误（502）"},
		{"no answer", serverclient.ErrUnreachable, http.StatusBadGateway, "连不上服务端，请检查地址和网络"},
		{"anything else", errors.New("dial tcp 10.0.0.5:443: connection refused"), http.StatusBadGateway, "登录失败，请稍后重试"},
	} {
		e := asError(t, serverError(c.err))
		if e.Status != c.status || e.Msg != c.want {
			t.Errorf("%s: %+v, want %d %q", c.name, e, c.status, c.want)
		}
	}
}

func TestForwardNeedsALogin(t *testing.T) {
	r := newRig(t)
	m := r.open(t)
	rec := httptest.NewRecorder()
	m.Forward(rec, httptest.NewRequest(http.MethodGet, "/v1/account/server/devices", nil), "devices")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "这台设备还没有登录") {
		t.Fatalf("forward without a login = %d %s", rec.Code, rec.Body.String())
	}
}

// When the session cannot start after a successful login, the device is taken off the server again.
func TestStartFailureLeavesNothingBehind(t *testing.T) {
	r := newRig(t)
	failing := true
	r.opt.Start = func(*Session) error {
		if failing {
			return errors.New("port in use")
		}
		return nil
	}
	m := r.open(t)
	ctx := context.Background()
	e := asError(t, m.Login(ctx, r.login("admin", servertest.AdminPassword)))
	if e.Status != http.StatusInternalServerError || e.Msg != "启动登录后的服务失败，请稍后重试" {
		t.Fatalf("login = %+v", e)
	}
	if m.Status().LoggedIn {
		t.Fatal("logged in although the session did not start")
	}
	if devs := adminDevices(t, r); len(devs) != 0 {
		t.Fatalf("device kept on the server: %+v", devs)
	}
	for _, f := range []string{"account.json", "trust.json", "tailnet"} {
		if _, err := os.Stat(filepath.Join(r.dir, f)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left behind", f)
		}
	}
	failing = false
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatalf("retry once the port is free: %v", err)
	}
}

// What is on disk decides whether the next start comes back online: a damaged trust cache is fetched again,
// a damaged login file is an error, and leftovers from older versions are ignored.
func TestReopenWithFilesItCannotRead(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	m := r.open(t)
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if err := os.WriteFile(filepath.Join(r.dir, "trust.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	again := r.open(t)
	if trust, ok := again.Trust(); !again.Status().LoggedIn || !ok || trust.Owner == "" || len(trust.Shares) != 0 {
		t.Fatalf("reopen with a damaged trust cache = %+v %v", trust, ok)
	}
	again.RefreshNow(again.Session())
	if trust, _ := again.Trust(); trust.Owner == "" || trust.Pubkey == nil {
		t.Fatalf("trust not fetched again: %+v", trust)
	}
	again.Close()

	if err := os.WriteFile(filepath.Join(r.dir, "account.json"), []byte(`{"device_credential":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(ctx, r.opt); err == nil {
		reopened.Close()
		t.Fatal("a login file without a usable key opened as if nothing was wrong")
	}
	if err := os.WriteFile(filepath.Join(r.dir, "account.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(ctx, r.opt); err == nil {
		reopened.Close()
		t.Fatal("a damaged login file opened as if nothing was wrong")
	}
	// With nothing saved the device simply starts logged out; what older versions left behind is ignored.
	for _, f := range []string{"account.json", "trust.json"} {
		if err := os.Remove(filepath.Join(r.dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.dir, "identity.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	last := r.open(t)
	if last.Status().LoggedIn {
		t.Fatal("logged in without a login file")
	}
}

// The trust snapshot follows the server: removed devices, stopped accounts and shares all come from it.
func TestTrustFollowsTheServer(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	bob := namedUser(t, r, "bob", "bob password", "Bob 叔")
	m := r.open(t)
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	m.RefreshNow(m.Session())
	if trust, ok := m.Trust(); !ok || trust.Owner != admin.Account.UserID || len(trust.Removed) != 0 || len(trust.Disabled) != 0 {
		t.Fatalf("fresh trust = %+v %v", trust, ok)
	}
	if _, err := r.srv.Server.PutShare(ctx, admin.DeviceCredential, m.Status().DeviceID, protocol.PutShareRequest{UserID: bob.Account.UserID}); err != nil {
		t.Fatal(err)
	}
	m.RefreshNow(m.Session())
	trust, _ := m.Trust()
	// A share is shown under the name the admin gave that account, not under its login.
	if sh, ok := trust.Shares[bob.Account.UserID]; !ok || sh.Name != "Bob 叔" || strings.Join(sh.Workdirs, ",") != "/home/me/Rift/bob" {
		t.Fatalf("trust with a share = %+v", trust.Shares)
	}
	if err := r.srv.Server.SetDisabled(ctx, admin.DeviceCredential, bob.Account.UserID, true); err != nil {
		t.Fatal(err)
	}
	if err := r.srv.Server.RemoveDevice(ctx, admin.DeviceCredential, admin.DeviceID); err != nil {
		t.Fatal(err)
	}
	m.RefreshNow(m.Session())
	if trust, ok := m.Trust(); !ok || !trust.Disabled[bob.Account.UserID] || !trust.Removed[admin.DeviceID] || trust.Removed[m.Status().DeviceID] {
		t.Fatalf("trust after changes on the server = %+v", trust)
	}
}

// editingClient stands between riftd and rift-server to make single requests fail or answer differently.
type editingClient struct {
	registerDown atomic.Bool
	rename       atomic.Bool
}

func (c *editingClient) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/v1/devices/register" && c.registerDown.Load() {
		return nil, errors.New("connection refused")
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || r.URL.Path != "/v1/account" || !c.rename.Load() {
		return resp, err
	}
	defer resp.Body.Close()
	var account map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&account); err != nil {
		return nil, err
	}
	account["display_name"] = "新名字"
	b, _ := json.Marshal(account)
	resp.Body = io.NopCloser(strings.NewReader(string(b)))
	resp.ContentLength = int64(len(b))
	return resp, nil
}

// After a restart the device registers as soon as rift-server answers, and a renamed account is saved.
func TestRefreshPicksUpWhatChangedWhileOffline(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	between := &editingClient{}
	r.opt.HTTP = &http.Client{Transport: between}
	m := r.open(t)
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	m.Close()
	// rift-server cannot be reached for the register call that the next start makes.
	between.registerDown.Store(true)
	again := r.open(t)
	if !again.Status().LoggedIn || isRegistered(again) {
		t.Fatalf("reopen = logged in %v, registered %v", again.Status().LoggedIn, isRegistered(again))
	}
	between.registerDown.Store(false)
	again.RefreshNow(again.Session())
	if !isRegistered(again) {
		t.Fatal("device not registered once rift-server answered")
	}
	between.rename.Store(true)
	again.RefreshNow(again.Session())
	if a := again.Status().Account; a == nil || a.DisplayName != "新名字" {
		t.Fatalf("account after a rename on the server = %+v", a)
	}
	saved, err := os.ReadFile(filepath.Join(r.dir, "account.json"))
	if err != nil || !strings.Contains(string(saved), "新名字") {
		t.Fatalf("account.json = %s %v", saved, err)
	}
}

// namedUser makes an account whose display name differs from its login.
func namedUser(t *testing.T, r *rig, login, password, name string) protocol.LoginResponse {
	t.Helper()
	ctx := context.Background()
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindComputer)
	inv, err := r.srv.Server.CreateInvite(ctx, admin.DeviceCredential, protocol.CreateInviteRequest{DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	code, _ := strings.CutPrefix(inv.Link, r.srv.URL+"/invite/")
	resp, err := r.srv.Server.AcceptInvite(ctx, code, protocol.AcceptInviteRequest{Login: login, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return protocol.LoginResponse{Account: resp.Account}
}

func isRegistered(m *Manager) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.registered
}

// A device removed on the server while riftd was not running is logged out as removed at the next start.
func TestRemovedWhileOfflineLogsOutAtStart(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	m := r.open(t)
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	device := m.Status().DeviceID
	m.Close()
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	if err := r.srv.Server.RemoveDevice(ctx, admin.DeviceCredential, device); err != nil {
		t.Fatal(err)
	}
	again := r.open(t)
	deadline := time.Now().Add(5 * time.Second)
	for again.Status().LoggedIn && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if again.Status().LoggedIn || len(r.stopped) == 0 || !r.stopped[len(r.stopped)-1] {
		t.Fatalf("removed while offline: logged in = %v stopped = %v", again.Status().LoggedIn, r.stopped)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "account.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a removed device kept account.json")
	}
}

// heldTransport holds the first request for path after it is armed until release is closed: before it goes out, or with
// answer set once the server has answered.
type heldTransport struct {
	rt      http.RoundTripper
	path    string
	answer  bool
	armed   atomic.Bool
	held    chan struct{}
	release chan struct{}
	holding atomic.Bool
}

func (h *heldTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !h.armed.Load() || r.URL.Path != h.path || !h.holding.CompareAndSwap(false, true) {
		return h.rt.RoundTrip(r)
	}
	var resp *http.Response
	var err error
	if h.answer {
		resp, err = h.rt.RoundTrip(r)
	}
	close(h.held)
	select {
	case <-h.release:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	if h.answer {
		return resp, err
	}
	return h.rt.RoundTrip(r)
}

// Refreshes overlap when the server pushes a change while one is running, and the one that started earlier can
// finish last. It must not put back, in memory or in the cached file, a share that a later refresh saw revoked.
func TestOlderRefreshDoesNotUndoANewerTrust(t *testing.T) {
	t.Run("stalls after reading", func(t *testing.T) { olderRefresh(t, "/v1/account", false) })
	t.Run("answer arrives late", func(t *testing.T) { olderRefresh(t, "/v1/trust", true) })
}

func olderRefresh(t *testing.T, path string, answer bool) {
	r := newRig(t)
	hold := &heldTransport{rt: http.DefaultTransport, path: path, answer: answer, held: make(chan struct{}), release: make(chan struct{})}
	r.opt.HTTP = &http.Client{Transport: hold, Timeout: 15 * time.Second}
	bob := r.srv.User(t, "bob", "bob password")
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	device := m.Status().DeviceID
	// shares tells whether the snapshot in memory and the cached one list bob.
	shares := func() (memory, cached bool) {
		t.Helper()
		trust, _ := m.Trust()
		_, memory = trust.Shares[bob.Account.UserID]
		b, err := os.ReadFile(filepath.Join(r.dir, "trust.json"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return memory, strings.Contains(string(b), bob.Account.UserID)
	}
	waitForShares := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for memory, cached := shares(); memory != want || cached != want; memory, cached = shares() {
			if time.Now().After(deadline) {
				t.Fatalf("bob shared: memory = %v, file = %v, want %v", memory, cached, want)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if _, err := r.srv.Server.PutShare(ctx, admin.DeviceCredential, device, protocol.PutShareRequest{UserID: bob.Account.UserID}); err != nil {
		t.Fatal(err)
	}
	// The server pushes the change, which starts a refresh of its own; that one is over once the share is in use.
	waitForShares(true)

	// A refresh reads the share and then stalls before it can write the snapshot.
	hold.armed.Store(true)
	done := make(chan struct{})
	go func() { defer close(done); m.RefreshNow(m.Session()) }()
	select {
	case <-hold.held:
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh was not held")
	}
	if err := r.srv.Server.DeleteShare(ctx, admin.DeviceCredential, device, bob.Account.UserID); err != nil {
		t.Fatal(err)
	}
	// A later refresh sees the share gone.
	m.RefreshNow(m.Session())
	waitForShares(false)

	// The earlier refresh finishes last and changes nothing.
	close(hold.release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the held refresh did not finish")
	}
	if memory, cached := shares(); memory || cached {
		t.Fatalf("the older refresh undid the newer one: bob shared: memory = %v, file = %v", memory, cached)
	}
}
