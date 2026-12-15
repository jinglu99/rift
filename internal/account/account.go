// Package account keeps a device's login to rift-server: login, logout, removal, account switch and the trust snapshot.
package account

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/serverclient"
	"rift/internal/tailnet"
)

// Session is what exists while the device is logged in.
type Session struct {
	// Ctx ends when the session does (logout, removal, shutdown).
	Ctx    context.Context
	Net    tailnet.Network
	Client *serverclient.Client
}

type Options struct {
	DataDir  string
	Name     string
	Platform string
	// Kind is the device kind sent to rift-server when the login request does not choose one.
	Kind string
	// Home expands "~/" in shared workdirs.
	Home string
	// NewNetwork returns a fresh tailnet whose state lives in stateDir.
	NewNetwork func(stateDir string) tailnet.Network
	HTTP       *http.Client
	Now        func() time.Time
	// Refresh is how often the trust snapshot is fetched; default one minute.
	Refresh time.Duration
	// OfflineAfter is how long rift-server may be unreachable before the status says offline; default one minute.
	OfflineAfter time.Duration

	// Start runs once the session is up (tailnet listener, discovery); an error aborts the login.
	Start func(s *Session) error
	// Stopped runs after the session ends; removed is true when rift-server revoked this device.
	Stopped func(removed bool)
	// TrustChanged runs after a new trust snapshot replaces the old one.
	TrustChanged func(old, new protocol.Trust)
	// Switch clears the previous account's data before another account logs in on this device.
	Switch func(ctx context.Context) error
}

// Error is a login failure with the HTTP status the local API should answer with.
type Error struct {
	Status int
	Msg    string
	// SwitchFrom is set when logging in as another account needs confirmation.
	SwitchFrom string
}

func (e *Error) Error() string { return e.Msg }

var (
	ErrLoggedIn    = &Error{Status: http.StatusConflict, Msg: "这台设备已经登录了，请先退出登录"}
	ErrNotLoggedIn = &Error{Status: http.StatusConflict, Msg: "这台设备还没有登录"}
)

// lastAccount survives logout so the next login can tell whether the account changes.
type lastAccount struct {
	UserID string `json:"user_id"`
	Login  string `json:"login"`
}

type Manager struct {
	opt Options

	// op serialises login and logout.
	op sync.Mutex

	mu           sync.Mutex
	sess         *Session
	cancel       context.CancelFunc
	done         chan struct{}
	trust        protocol.Trust
	registered   bool
	offlineSince time.Time
}

func (m *Manager) path(name string) string { return filepath.Join(m.opt.DataDir, name) }

// Open comes back online with a saved login, if there is one.
func Open(ctx context.Context, opt Options) (*Manager, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Refresh == 0 {
		opt.Refresh = time.Minute
	}
	if opt.OfflineAfter == 0 {
		opt.OfflineAfter = time.Minute
	}
	if opt.Kind == "" {
		opt.Kind = protocol.KindComputer
	}
	m := &Manager{opt: opt}
	if _, err := os.Stat(m.path("identity.json")); err == nil {
		log.Printf("发现旧版本的加入信息 identity.json，这个版本不再使用，请重新登录")
	}
	var s serverclient.Saved
	err := serverclient.LoadJSON(m.path("account.json"), &s)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := s.Pubkey(); err != nil {
		return nil, err
	}
	var trust protocol.Trust
	if err := serverclient.LoadJSON(m.path("trust.json"), &trust); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("读取信任缓存失败，等待服务端：%v", err)
	}
	if trust.OwnerID == "" {
		trust.OwnerID = s.Account.UserID
	}
	nw := m.network()
	if nw == nil {
		return nil, errors.New("这个版本的 riftd 还不能接入 tailnet")
	}
	if err := nw.Up(ctx, "", m.opt.Name); err != nil {
		nw.Close()
		return nil, fmt.Errorf("接入 tailnet 失败：%w", err)
	}
	client := m.client(s)
	registered := client.Register(ctx, nw.Self().NodeID) == nil
	if !registered {
		log.Printf("向服务端登记设备失败，稍后重试")
	}
	if err := m.start(nw, client, trust, registered); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) network() tailnet.Network {
	return m.opt.NewNetwork(m.path("tailnet"))
}

func (m *Manager) client(s serverclient.Saved) *serverclient.Client {
	c := serverclient.New(s, m.opt.HTTP)
	return c
}

func (m *Manager) start(nw tailnet.Network, client *serverclient.Client, trust protocol.Trust, registered bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &Session{Ctx: ctx, Net: nw, Client: client}
	m.mu.Lock()
	m.sess, m.cancel, m.trust, m.registered, m.offlineSince = sess, cancel, trust, registered, time.Time{}
	m.done = make(chan struct{})
	done := m.done
	m.mu.Unlock()
	if m.opt.Start != nil {
		if err := m.opt.Start(sess); err != nil {
			cancel()
			close(done)
			m.mu.Lock()
			m.sess = nil
			m.mu.Unlock()
			nw.Close()
			return err
		}
	}
	go m.loop(sess, done)
	return nil
}

// Session is the current login, or nil.
func (m *Manager) Session() *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sess
}

// Trust is the current trust snapshot for auth.Remote; ok is false while logged out.
func (m *Manager) Trust() (auth.Trust, bool) {
	m.mu.Lock()
	sess, t := m.sess, m.trust
	m.mu.Unlock()
	if sess == nil {
		return auth.Trust{}, false
	}
	s := sess.Client.Saved()
	pub, err := s.Pubkey()
	if err != nil {
		return auth.Trust{}, false
	}
	out := auth.Trust{Pubkey: pub, Owner: s.Account.UserID, Shares: map[string]auth.Share{},
		Removed: map[string]bool{}, Disabled: map[string]bool{}}
	for _, sh := range t.Shares {
		name := sh.DisplayName
		if name == "" {
			name = sh.Login
		}
		var dirs []string
		for _, d := range sh.Workdirs {
			dirs = append(dirs, ExpandHome(d, m.opt.Home))
		}
		out.Shares[sh.UserID] = auth.Share{Name: name, Workdirs: dirs}
	}
	for _, id := range t.RemovedDevices {
		out.Removed[id] = true
	}
	for _, id := range t.DisabledUsers {
		out.Disabled[id] = true
	}
	return out, true
}

// ExpandHome turns a shared "~/x" into an absolute path under home.
func ExpandHome(p, home string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok && home != "" {
		return filepath.Join(home, rest)
	}
	return p
}

// Status is the login state the desktop and app show.
func (m *Manager) Status() protocol.LocalAccount {
	m.mu.Lock()
	sess, since := m.sess, m.offlineSince
	m.mu.Unlock()
	if sess == nil {
		return protocol.LocalAccount{ServerOnline: true}
	}
	s := sess.Client.Saved()
	a := s.Account
	out := protocol.LocalAccount{LoggedIn: true, ServerURL: s.ServerURL, Account: &a, DeviceID: s.DeviceID, ServerOnline: true}
	if !since.IsZero() && m.opt.Now().Sub(since) >= m.opt.OfflineAfter {
		out.ServerOnline = false
		out.ServerOfflineSince = since.UTC().Format(time.RFC3339)
	}
	if exp := sess.Client.TokenExpiry(); !exp.IsZero() {
		out.TokenExpiresAt = exp.UTC().Format(time.RFC3339)
	}
	return out
}

func (m *Manager) loop(sess *Session, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(m.opt.Refresh)
	defer t.Stop()
	for {
		m.RefreshNow(sess)
		select {
		case <-sess.Ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RefreshNow fetches the trust snapshot once; a rejected credential ends the session as removed.
func (m *Manager) RefreshNow(sess *Session) {
	ctx, cancel := context.WithTimeout(sess.Ctx, 30*time.Second)
	defer cancel()
	m.mu.Lock()
	registered := m.registered
	m.mu.Unlock()
	if !registered {
		if err := sess.Client.Register(ctx, sess.Net.Self().NodeID); err == nil {
			m.mu.Lock()
			m.registered = true
			m.mu.Unlock()
		} else if serverclient.IsUnauthorized(err) {
			go m.removed(sess)
			return
		}
	}
	trust, err := sess.Client.Trust(ctx)
	if serverclient.IsUnauthorized(err) {
		go m.removed(sess)
		return
	}
	if err != nil {
		if sess.Ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		if m.sess == sess && m.offlineSince.IsZero() {
			m.offlineSince = m.opt.Now()
		}
		m.mu.Unlock()
		return
	}
	if a, err := sess.Client.Account(ctx); err == nil && a != sess.Client.Saved().Account {
		sess.Client.SetAccount(a)
		if err := serverclient.SaveJSON(m.path("account.json"), sess.Client.Saved()); err != nil {
			log.Printf("保存账号信息失败：%v", err)
		}
	}
	_, _ = sess.Client.Token(ctx)
	if err := serverclient.SaveJSON(m.path("trust.json"), trust); err != nil {
		log.Printf("保存信任缓存失败：%v", err)
	}
	m.mu.Lock()
	if m.sess != sess {
		m.mu.Unlock()
		return
	}
	old := m.trust
	m.trust, m.offlineSince = trust, time.Time{}
	m.mu.Unlock()
	if m.opt.TrustChanged != nil {
		m.opt.TrustChanged(old, trust)
	}
}

func (m *Manager) removed(sess *Session) {
	m.op.Lock()
	defer m.op.Unlock()
	if m.Session() != sess {
		return
	}
	log.Printf("服务端已移除这台设备，退出登录")
	m.stop(true)
}

// stop ends the session and clears everything that belonged to it except the task history and last account.
func (m *Manager) stop(removed bool) {
	m.mu.Lock()
	sess, cancel, done := m.sess, m.cancel, m.done
	m.sess, m.trust, m.registered, m.offlineSince = nil, protocol.Trust{}, false, time.Time{}
	m.mu.Unlock()
	if sess == nil {
		return
	}
	cancel()
	if m.opt.Stopped != nil {
		m.opt.Stopped(removed)
	}
	if err := sess.Net.Close(); err != nil {
		log.Printf("断开 tailnet 失败：%v", err)
	}
	// The refresh loop may itself be calling stop through removed; it never waits on itself.
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	m.clearFiles()
}

func (m *Manager) clearFiles() {
	for _, f := range []string{"account.json", "trust.json"} {
		if err := os.Remove(m.path(f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("删除 %s 失败：%v", f, err)
		}
	}
	if err := os.RemoveAll(m.path("tailnet")); err != nil {
		log.Printf("清除 tailnet 状态失败：%v", err)
	}
}

// Logout tells rift-server (best effort, so an offline server does not block it) and ends the session.
func (m *Manager) Logout(ctx context.Context) error {
	m.op.Lock()
	defer m.op.Unlock()
	sess := m.Session()
	if sess == nil {
		return ErrNotLoggedIn
	}
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := sess.Client.Logout(lctx); err != nil && !serverclient.IsUnauthorized(err) {
		log.Printf("通知服务端退出登录失败，本机照常退出：%v", err)
	}
	m.stop(false)
	return nil
}

// Close ends the session for shutdown, keeping the login for the next start.
func (m *Manager) Close() {
	m.op.Lock()
	defer m.op.Unlock()
	m.mu.Lock()
	sess, cancel, done := m.sess, m.cancel, m.done
	m.sess = nil
	m.mu.Unlock()
	if sess == nil {
		return
	}
	cancel()
	<-done
	sess.Net.Close()
}

// Login signs in with a password, an invite link or a login link, joins the tailnet and starts the session.
func (m *Manager) Login(ctx context.Context, req protocol.LocalLoginRequest) error {
	m.op.Lock()
	defer m.op.Unlock()
	if m.Session() != nil {
		return ErrLoggedIn
	}
	kind := m.opt.Kind
	switch {
	case m.opt.Kind == protocol.KindPhone && req.CodeLink != "":
		return &Error{Status: http.StatusBadRequest, Msg: "登录码只能用来登录服务器"}
	case m.opt.Kind == protocol.KindPhone, req.Kind == "":
	case req.Kind == protocol.KindComputer || req.Kind == protocol.KindServer:
		kind = req.Kind
	default:
		return &Error{Status: http.StatusBadRequest, Msg: "不认识的设备类型"}
	}
	dev := protocol.LoginDevice{Name: m.opt.Name, Kind: kind, Platform: m.opt.Platform}
	// The server spends the password attempt, invite or code once it answers, so a client hanging up must not abort the rest.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()

	var last lastAccount
	_ = serverclient.LoadJSON(m.path("last_account.json"), &last)
	switchErr := &Error{Status: http.StatusConflict, Msg: "这台设备上次登录的是另一个账号，换账号会清空本机的任务记录", SwitchFrom: last.Login}
	// Without confirmation the server is told which account to expect, so a code or password for another one is refused before anything is spent.
	var requireUser string
	if last.UserID != "" && !req.ConfirmSwitch {
		requireUser = last.UserID
	}

	var (
		saved   serverclient.Saved
		authKey string
		err     error
	)
	switch {
	case req.InviteLink != "" && requireUser != "":
		// An invite always creates a new account.
		return switchErr
	case req.InviteLink != "":
		var srv, code string
		if srv, code, err = serverclient.ParseInviteLink(req.InviteLink); err != nil {
			return &Error{Status: http.StatusBadRequest, Msg: err.Error()}
		}
		saved, authKey, err = serverclient.AcceptInvite(ctx, m.opt.HTTP, srv, code, protocol.AcceptInviteRequest{Login: req.Login, Password: req.Password, Device: &dev})
	case req.CodeLink != "":
		var srv, code string
		if srv, code, err = serverclient.ParseLoginLink(req.CodeLink); err != nil {
			return &Error{Status: http.StatusBadRequest, Msg: err.Error()}
		}
		dev.Kind = protocol.KindServer
		saved, authKey, err = serverclient.Login(ctx, m.opt.HTTP, srv, protocol.LoginRequest{Code: code, Device: dev, RequireUser: requireUser})
	default:
		var srv string
		if srv, err = serverclient.CheckServerURL(req.ServerURL); err != nil {
			return &Error{Status: http.StatusBadRequest, Msg: err.Error()}
		}
		if req.Login == "" || req.Password == "" {
			return &Error{Status: http.StatusBadRequest, Msg: "请填写登录名和密码"}
		}
		saved, authKey, err = serverclient.Login(ctx, m.opt.HTTP, srv, protocol.LoginRequest{Login: req.Login, Password: req.Password, Device: dev, RequireUser: requireUser})
	}
	var se *serverclient.StatusError
	if requireUser != "" && errors.As(err, &se) && se.Status == http.StatusConflict {
		return switchErr
	}
	if err != nil {
		return serverError(err)
	}
	client := m.client(saved)
	abandon := func() {
		if err := client.Logout(ctx); err != nil {
			log.Printf("作废刚拿到的设备凭证失败：%v", err)
		}
	}

	switching := last.UserID != "" && last.UserID != saved.Account.UserID
	if switching && !req.ConfirmSwitch {
		abandon()
		return switchErr
	}
	if _, err := saved.Pubkey(); err != nil {
		abandon()
		return &Error{Status: http.StatusBadGateway, Msg: err.Error()}
	}

	m.clearFiles()
	nw := m.network()
	if nw == nil {
		abandon()
		return &Error{Status: http.StatusInternalServerError, Msg: "这个版本的 riftd 还不能接入 tailnet"}
	}
	fail := func(msg string, err error) error {
		nw.Close()
		m.clearFiles()
		abandon()
		log.Printf("%s：%v", msg, err)
		return &Error{Status: http.StatusBadGateway, Msg: msg}
	}
	if err := nw.Up(ctx, authKey, m.opt.Name); err != nil {
		return fail("接入 tailnet 失败，请稍后重试", err)
	}
	if err := client.Register(ctx, nw.Self().NodeID); err != nil {
		return fail("向服务端登记设备失败，请稍后重试", err)
	}
	if switching && m.opt.Switch != nil {
		if err := m.opt.Switch(ctx); err != nil {
			return fail("清空原账号的任务记录失败", err)
		}
	}
	if err := serverclient.SaveJSON(m.path("account.json"), saved); err != nil {
		return fail("保存登录信息失败", err)
	}
	if err := serverclient.SaveJSON(m.path("last_account.json"), lastAccount{UserID: saved.Account.UserID, Login: saved.Account.Login}); err != nil {
		log.Printf("保存最近登录的账号失败：%v", err)
	}
	trust := protocol.Trust{OwnerID: saved.Account.UserID}
	if t, err := client.Trust(ctx); err == nil {
		trust = t
	}
	if err := m.start(nw, client, trust, true); err != nil {
		m.clearFiles()
		abandon()
		log.Printf("启动登录后的服务失败：%v", err)
		return &Error{Status: http.StatusInternalServerError, Msg: "启动登录后的服务失败，请稍后重试"}
	}
	log.Printf("已登录 %s，设备 %s", saved.Account.Login, saved.DeviceID)
	return nil
}

// serverError keeps rift-server's own message for the user; transport details never reach it.
func serverError(err error) error {
	var se *serverclient.StatusError
	switch {
	case errors.As(err, &se) && se.Message != "":
		status := se.Status
		if status >= 500 {
			status = http.StatusBadGateway
		}
		return &Error{Status: status, Msg: se.Message}
	case errors.As(err, &se):
		return &Error{Status: http.StatusBadGateway, Msg: fmt.Sprintf("服务端返回了错误（%d）", se.Status)}
	case errors.Is(err, serverclient.ErrUnreachable):
		return &Error{Status: http.StatusBadGateway, Msg: "连不上服务端，请检查地址和网络"}
	}
	return &Error{Status: http.StatusBadGateway, Msg: "登录失败，请稍后重试"}
}

// Forward relays a whitelisted account request to rift-server for the desktop or app.
func (m *Manager) Forward(w http.ResponseWriter, r *http.Request, rest string) {
	sess := m.Session()
	if sess == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"这台设备还没有登录"}` + "\n"))
		return
	}
	sess.Client.Forward(w, r, rest)
}
