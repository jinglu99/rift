// Package account keeps a device's login to rift-server: login, logout, removal, account switch, device key, relay listener and trust snapshot.
package account

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"rift/internal/auth"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/serverclient"
	"rift/internal/tailnet"
)

// Session is what exists while the device is logged in.
type Session struct {
	// Ctx ends when the session does (logout, removal, shutdown).
	Ctx    context.Context
	Key    ed25519.PrivateKey
	Pins   *peerlink.PinStore
	Client *serverclient.Client
	// Relay accepts incoming relayed connections on computer/server devices when the server supports relay.
	Relay *relay.Listener

	// attachMu serializes tailnet attach so a direct-on and a background refresh cannot both join.
	attachMu  sync.Mutex
	mu        sync.RWMutex
	net       tailnet.Network
	info      protocol.ServerInfo
	tryDirect bool
	changes   chan struct{}
}

// TryDirect reports whether direct tailnet connections are currently preferred.
func (s *Session) TryDirect() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tryDirect
}

func (s *Session) setTryDirect(on bool) {
	s.mu.Lock()
	changed := s.tryDirect != on
	s.tryDirect = on
	s.mu.Unlock()
	if changed {
		s.notifyChange()
	}
}

// Network returns the active tailnet network, or nil when running relay-only.
func (s *Session) Network() tailnet.Network {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.net
}

func (s *Session) setNetwork(nw tailnet.Network) {
	s.mu.Lock()
	s.net = nw
	s.mu.Unlock()
	s.notifyChange()
}

// ServerInfo returns the latest connectivity capabilities advertised by rift-server.
func (s *Session) ServerInfo() protocol.ServerInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.info
}

func (s *Session) setServerInfo(si protocol.ServerInfo) {
	s.mu.Lock()
	changed := s.info != si
	s.info = si
	s.mu.Unlock()
	if changed {
		s.notifyChange()
	}
}

// RelayOnline reports whether the incoming relay control connection is up.
func (s *Session) RelayOnline() bool {
	return s.Relay != nil && s.Relay.Online()
}

// Changes signals when the session's connectivity (tailnet attachment, server capabilities, relay state) changes.
func (s *Session) Changes() <-chan struct{} { return s.changes }

func (s *Session) notifyChange() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

type Options struct {
	DataDir  string
	Name     string
	Platform string
	// Kind is the device kind sent to rift-server when the login request does not choose one.
	Kind string
	// Home expands "~/" in shared workdirs.
	Home string
	// NewNetwork returns a fresh tailnet whose state lives in stateDir; nil in builds that have none (decision 0157).
	NewNetwork func(stateDir string) tailnet.Network
	// NoTailnet disables tailnet for this run (--no-tailnet).
	NoTailnet bool
	// NoRelayListen skips opening the incoming relay control channel (used by short-lived CLI login).
	NoRelayListen bool
	HTTP          *http.Client
	Now           func() time.Time
	// Refresh is how often the trust snapshot is fetched; default one minute.
	Refresh time.Duration
	// OfflineAfter is how long rift-server may be unreachable before the status says offline; default one minute.
	OfflineAfter time.Duration
	// TailnetTimeout bounds joining tailnet at start and when direct comes back on; default 30 seconds.
	TailnetTimeout time.Duration

	// Start runs once the session is up (listeners, discovery); an error aborts the login.
	Start func(s *Session) error
	// OnTailnetUp runs when tailnet attaches dynamically after the session has already started.
	OnTailnetUp func(nw tailnet.Network)
	// Stopped runs after the session ends; removed is true when rift-server revoked this device.
	Stopped func(removed bool)
	// TrustChanged runs after a new trust snapshot replaces the old one.
	TrustChanged func(old, new protocol.Trust)
	// Renamed runs when a device rename this device forwarded was accepted by rift-server.
	Renamed func(deviceID, name string)
	// Switch clears the previous account's data before another account logs in on this device.
	Switch func(ctx context.Context) error
}

// Error is a login or account failure with the HTTP status the local API should answer with.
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

type directPref struct {
	TryDirect bool `json:"try_direct"`
}

type Manager struct {
	opt Options

	// op serialises login, logout and direct-mode switches.
	op sync.Mutex

	mu           sync.Mutex
	sess         *Session
	cancel       context.CancelFunc
	done         chan struct{}
	trust        protocol.Trust
	registered   bool
	offlineSince time.Time
	tryDirect    bool

	// Refreshes overlap, and the one that started earlier can finish last. trustMu, trustReads, trustApplied and
	// trustFailedRead keep them in order: a refresh replaces the snapshot only if no later read has been applied, so
	// an older one cannot bring back a share that was revoked in between, and it leaves the offline marker alone once
	// a later read found rift-server away.
	trustMu         sync.Mutex
	trustReads      atomic.Uint64
	trustApplied    uint64
	trustFailedRead uint64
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
	if opt.TailnetTimeout == 0 {
		opt.TailnetTimeout = 30 * time.Second
	}
	if opt.Kind == "" {
		opt.Kind = protocol.KindComputer
	}
	tryDirect := !opt.NoTailnet && opt.NewNetwork != nil
	if tryDirect {
		var pref directPref
		if err := serverclient.LoadJSON(filepath.Join(opt.DataDir, "direct.json"), &pref); err == nil {
			tryDirect = pref.TryDirect
		}
	}
	m := &Manager{opt: opt, tryDirect: tryDirect}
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
	key, err := peerlink.LoadKey(m.path("device.key"))
	if errors.Is(err, os.ErrNotExist) {
		log.Printf("发现旧版本的登录信息（缺少设备密钥），已清除登录，请重新登录")
		m.clearFiles()
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	pins, err := peerlink.OpenPins(m.path("peers.json"))
	if err != nil {
		return nil, err
	}
	var trust protocol.Trust
	if err := serverclient.LoadJSON(m.path("trust.json"), &trust); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("读取信任缓存失败，等待服务端：%v", err)
	}
	if trust.OwnerID == "" {
		trust.OwnerID = s.Account.UserID
	}
	client := m.client(s)
	sctx, scancel := context.WithTimeout(ctx, 5*time.Second)
	si, siErr := client.ServerInfo(sctx)
	scancel()
	if siErr != nil {
		_, statErr := os.Stat(m.path("tailnet"))
		si = protocol.ServerInfo{Tailnet: statErr == nil, Relay: true}
	}
	si = m.usable(si)

	var nw tailnet.Network
	registered := false
	if si.Tailnet && m.wantTailnet() {
		nw = m.network()
	}
	if nw != nil {
		// tsnet waits until it reaches the control server, so an unreachable one must not hold up the relay.
		tctx, tcancel := context.WithTimeout(ctx, m.opt.TailnetTimeout)
		defer tcancel()
		err := nw.Up(tctx, "", m.opt.Name)
		if err != nil {
			_ = nw.Close()
			nw = nil
			// If this device logged in while tailnet was off, fetch a one-time key to join now.
			if k, kerr := client.TailnetKey(tctx); kerr == nil && k != "" {
				if nw2 := m.network(); nw2 != nil {
					err = nw2.Up(tctx, k, m.opt.Name)
					if err != nil {
						_ = nw2.Close()
					} else {
						nw = nw2
					}
				}
			}
		}
		if err != nil {
			if !si.Relay {
				return nil, fmt.Errorf("接入 tailnet 失败：%w", err)
			}
			log.Printf("接入 tailnet 失败，将先通过服务端中转：%v", err)
		} else {
			registered = client.Register(ctx, nw.Self().NodeID) == nil
			if !registered {
				log.Printf("向服务端登记设备失败，稍后重试")
			}
		}
	}
	if err := m.start(key, pins, nw, client, trust, si, registered); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) wantTailnet() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.opt.NoTailnet && m.tryDirect
}

// usable leaves out what this build cannot use of what the server offers.
func (m *Manager) usable(si protocol.ServerInfo) protocol.ServerInfo {
	si.Tailnet = si.Tailnet && m.opt.NewNetwork != nil
	return si
}

func (m *Manager) network() tailnet.Network {
	if m.opt.NewNetwork == nil {
		return nil
	}
	return m.opt.NewNetwork(m.path("tailnet"))
}

func (m *Manager) client(s serverclient.Saved) *serverclient.Client {
	return serverclient.New(s, m.opt.HTTP)
}

func (m *Manager) start(key ed25519.PrivateKey, pins *peerlink.PinStore, nw tailnet.Network, client *serverclient.Client, trust protocol.Trust, si protocol.ServerInfo, registered bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &Session{
		Ctx:       ctx,
		Key:       key,
		Pins:      pins,
		Client:    client,
		net:       nw,
		info:      si,
		tryDirect: m.wantTailnet(),
		changes:   make(chan struct{}, 1),
	}
	if m.opt.Kind != protocol.KindPhone && !m.opt.NoRelayListen && si.Relay {
		saved := client.Saved()
		sess.Relay = relay.Listen(ctx, relay.ListenerOptions{
			ServerURL:      saved.ServerURL,
			Credential:     saved.DeviceCredential,
			HTTP:           client.HTTP(),
			OnOnline:       func(bool) { sess.notifyChange() },
			OnTrustChanged: func() { go m.RefreshNow(sess) },
			OnUnauthorized: func() bool {
				if !refused(sess) {
					return false
				}
				go m.removed(sess)
				return true
			},
		})
	}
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
			if sess.Relay != nil {
				_ = sess.Relay.Close()
			}
			if nw != nil {
				_ = nw.Close()
			}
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

// TryDirect reports whether direct tailnet connections are currently preferred.
func (m *Manager) TryDirect() bool {
	return m.wantTailnet()
}

// SetTryDirect updates whether this device tries direct tailnet connections and applies the change to any active session.
func (m *Manager) SetTryDirect(ctx context.Context, on bool) error {
	m.op.Lock()
	defer m.op.Unlock()
	if m.opt.NewNetwork == nil && on {
		return &Error{Status: http.StatusConflict, Msg: "这个版本不支持直连，设备之间经服务端中转"}
	}
	if m.opt.NoTailnet && on {
		return &Error{Status: http.StatusConflict, Msg: "当前启动参数已关闭直连（--no-tailnet）"}
	}
	if err := serverclient.SaveJSON(m.path("direct.json"), directPref{TryDirect: on}); err != nil {
		return &Error{Status: http.StatusInternalServerError, Msg: "保存直连设置失败"}
	}
	m.mu.Lock()
	m.tryDirect = on
	sess := m.sess
	m.mu.Unlock()
	if sess == nil {
		return nil
	}
	sess.setTryDirect(on)
	if !on {
		if nw := sess.Network(); nw != nil {
			sess.setNetwork(nil)
			if err := nw.Close(); err != nil {
				log.Printf("断开 tailnet 失败：%v", err)
			}
		} else {
			sess.notifyChange()
		}
		return nil
	}
	if sess.Network() == nil && sess.ServerInfo().Tailnet && m.opt.NewNetwork != nil {
		if err := m.attachTailnet(ctx, sess); err != nil {
			log.Printf("开启直连后接入 tailnet 失败，稍后重试：%v", err)
		}
	} else {
		sess.notifyChange()
	}
	return nil
}

func (m *Manager) attachTailnet(ctx context.Context, sess *Session) error {
	sess.attachMu.Lock()
	defer sess.attachMu.Unlock()
	if sess.Network() != nil {
		return nil
	}
	nw := m.network()
	if nw == nil {
		return nil
	}
	tctx, cancel := context.WithTimeout(ctx, m.opt.TailnetTimeout)
	defer cancel()
	var authKey string
	if _, err := os.Stat(m.path("tailnet")); errors.Is(err, os.ErrNotExist) {
		k, err := sess.Client.TailnetKey(tctx)
		if err != nil {
			_ = nw.Close()
			return err
		}
		authKey = k
	}
	if err := nw.Up(tctx, authKey, m.opt.Name); err != nil {
		_ = nw.Close()
		if authKey == "" {
			_ = os.RemoveAll(m.path("tailnet"))
			k, kerr := sess.Client.TailnetKey(tctx)
			if kerr != nil {
				return err
			}
			nw = m.network()
			if nw == nil {
				return err
			}
			if err2 := nw.Up(tctx, k, m.opt.Name); err2 != nil {
				_ = nw.Close()
				return err2
			}
		} else {
			return err
		}
	}
	if err := sess.Client.Register(tctx, nw.Self().NodeID); err == nil {
		m.mu.Lock()
		if m.sess == sess {
			m.registered = true
		}
		m.mu.Unlock()
	}
	sess.setNetwork(nw)
	if m.opt.OnTailnetUp != nil {
		m.opt.OnTailnetUp(nw)
	}
	return nil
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
		Removed: map[string]bool{}, Disabled: map[string]bool{}, Self: s.DeviceID, Delegations: map[string]bool{}, IssuedAtMS: t.IssuedAtMS}
	for _, g := range t.Delegations {
		out.Delegations[auth.DelegationKey(g.UserID, g.ExecDeviceID)] = true
	}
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
	sess, since, tryDirect := m.sess, m.offlineSince, !m.opt.NoTailnet && m.tryDirect
	m.mu.Unlock()
	if sess == nil {
		return protocol.LocalAccount{ServerOnline: true, TryDirect: tryDirect}
	}
	s := sess.Client.Saved()
	a := s.Account
	si := sess.ServerInfo()
	out := protocol.LocalAccount{
		LoggedIn:      true,
		ServerURL:     s.ServerURL,
		Account:       &a,
		DeviceID:      s.DeviceID,
		ServerOnline:  true,
		Tailnet:       sess.Network() != nil,
		RelayOnline:   sess.RelayOnline(),
		ServerTailnet: si.Tailnet,
		ServerRelay:   si.Relay,
		TryDirect:     tryDirect,
	}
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

// RefreshNow fetches server capabilities and the trust snapshot once; a rejected credential ends the session as removed.
func (m *Manager) RefreshNow(sess *Session) {
	ctx, cancel := context.WithTimeout(sess.Ctx, 30*time.Second)
	defer cancel()
	m.mu.Lock()
	registered := m.registered
	m.mu.Unlock()
	if nw := sess.Network(); nw != nil && !registered {
		if err := sess.Client.Register(ctx, nw.Self().NodeID); err == nil {
			m.mu.Lock()
			if m.sess == sess {
				m.registered = true
			}
			m.mu.Unlock()
		} else if serverclient.IsUnauthorized(err) {
			if refused(sess) {
				go m.removed(sess)
			}
			return
		}
	}
	if si, err := sess.Client.ServerInfo(ctx); err == nil {
		si = m.usable(si)
		sess.setServerInfo(si)
		if !si.Tailnet {
			if nw := sess.Network(); nw != nil {
				sess.setNetwork(nil)
				_ = nw.Close()
			}
		} else if sess.Network() == nil && m.wantTailnet() && m.opt.NewNetwork != nil {
			if err := m.attachTailnet(ctx, sess); err != nil {
				log.Printf("服务端已开启直连，尝试接入 tailnet 失败，稍后重试：%v", err)
			}
		}
	}
	// The ticket is taken before asking: an answer can be long on its way, and one asked for earlier may be from before
	// a change the later one has.
	read := m.trustReads.Add(1)
	trust, err := sess.Client.Trust(ctx)
	if serverclient.IsUnauthorized(err) {
		if refused(sess) {
			go m.removed(sess)
		}
		return
	}
	if err != nil {
		if sess.Ctx.Err() != nil {
			return
		}
		m.mu.Lock()
		if m.sess == sess {
			if m.offlineSince.IsZero() {
				m.offlineSince = m.opt.Now()
			}
			m.trustFailedRead = read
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
	// The credential still works for a record from before device keys, but no token ever will (relay-and-connectivity.md 9.4).
	if _, err := sess.Client.Token(ctx); serverclient.IsUnauthorized(err) {
		if _, err := sess.Client.Token(ctx); serverclient.IsUnauthorized(err) {
			go m.keyless(sess)
			return
		}
	}
	m.trustMu.Lock()
	if read < m.trustApplied {
		m.trustMu.Unlock()
		return
	}
	saved := serverclient.SaveJSON(m.path("trust.json"), trust)
	var old protocol.Trust
	m.mu.Lock()
	moved := m.sess != sess
	if !moved {
		old, m.trust, m.trustApplied = m.trust, trust, read
		if read > m.trustFailedRead {
			m.offlineSince = time.Time{}
		}
	}
	m.mu.Unlock()
	m.trustMu.Unlock()
	if saved != nil {
		log.Printf("保存信任缓存失败：%v", saved)
	}
	if moved || m.opt.TrustChanged == nil {
		return
	}
	m.opt.TrustChanged(old, trust)
}

// refused asks rift-server once more whether it takes this login, after it said that it does not. Logging out clears keys
// and values that may be nowhere else, and versions before 0.1.7 say so as well when they could not look (decision 0253).
// Without an answer the login stays, and whoever was refused asks again.
func refused(sess *Session) bool {
	ctx, cancel := context.WithTimeout(sess.Ctx, 15*time.Second)
	defer cancel()
	_, err := sess.Client.Account(ctx)
	return serverclient.IsUnauthorized(err)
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

// keyless logs out a login rift-server refuses tokens to, removing its record on the server so it does not linger as an offline device.
func (m *Manager) keyless(sess *Session) {
	m.op.Lock()
	defer m.op.Unlock()
	if m.Session() != sess {
		return
	}
	log.Printf("服务端不给这台设备签发身份令牌（旧版本登录的设备记录，没有设备公钥），已退出登录，请重新登录")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := sess.Client.Logout(ctx); err != nil && !serverclient.IsUnauthorized(err) {
		log.Printf("通知服务端移除旧的设备记录失败，本机照常退出：%v", err)
	}
	m.stop(true)
}

// stop ends the session and clears everything that belonged to it except the task history, direct preference and last account.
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
	if sess.Relay != nil {
		_ = sess.Relay.Close()
	}
	if nw := sess.Network(); nw != nil {
		if err := nw.Close(); err != nil {
			log.Printf("断开 tailnet 失败：%v", err)
		}
	}
	// The refresh loop may itself be calling stop through removed; it never waits on itself.
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	// First, so that a login that is gone never leaves the key of a removed device behind.
	if removed {
		m.remove("device.key")
	}
	m.clearFiles()
}

func (m *Manager) remove(f string) {
	if err := os.Remove(m.path(f)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("删除 %s 失败：%v", f, err)
	}
}

// clearFiles removes the login but not device.key, by which rift-server knows the device when it logs in again (decision 0159).
func (m *Manager) clearFiles() {
	for _, f := range []string{"account.json", "trust.json", "peers.json"} {
		m.remove(f)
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
	if sess.Relay != nil {
		_ = sess.Relay.Close()
	}
	<-done
	if nw := sess.Network(); nw != nil {
		_ = nw.Close()
	}
}

// Login signs in with a password, an invite link or a login link, generates the device key and starts the session.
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
	var last lastAccount
	_ = serverclient.LoadJSON(m.path("last_account.json"), &last)
	// The key that logged out from this account makes it the same device again (decision 0159); for another account the
	// device is a new one.
	kept, err := peerlink.LoadKey(m.path("device.key"))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("不能沿用原来的设备密钥，这台设备会登记成新设备：%v", err)
		}
		kept = nil
	}
	key := kept
	if key == nil || last.UserID == "" || req.ConfirmSwitch {
		if key, err = peerlink.GenerateKey(); err != nil {
			return &Error{Status: http.StatusInternalServerError, Msg: "生成设备密钥失败"}
		}
	}
	pub := peerlink.EncodePubkey(key.Public().(ed25519.PublicKey))
	dev := protocol.LoginDevice{Name: m.opt.Name, Kind: kind, Platform: m.opt.Platform, Pubkey: pub}
	// The server spends the password attempt, invite or code once it answers, so a client hanging up must not abort the rest.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()

	switchErr := &Error{Status: http.StatusConflict, Msg: "这台设备上次登录的是另一个账号，换账号会清空本机的任务记录和记忆，包括没登录时建的", SwitchFrom: last.Login}
	// Without confirmation the server is told which account to expect, so a code or password for another one is refused before anything is spent.
	var requireUser string
	if last.UserID != "" && !req.ConfirmSwitch {
		requireUser = last.UserID
	}

	var (
		saved   serverclient.Saved
		authKey string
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

	si, siErr := client.ServerInfo(ctx)
	if siErr != nil {
		si = protocol.ServerInfo{Tailnet: authKey != "", Relay: authKey == "" || m.opt.NewNetwork == nil}
	}
	si = m.usable(si)

	// undo puts back what was there before a login that breaks off from here on.
	undo := func() {
		m.clearFiles()
		m.remove("device.key")
		if kept != nil {
			if err := peerlink.SaveKey(m.path("device.key"), kept); err != nil {
				log.Printf("恢复原来的设备密钥失败：%v", err)
			}
		}
		abandon()
	}
	m.clearFiles()
	if err := peerlink.SaveKey(m.path("device.key"), key); err != nil {
		abandon()
		return &Error{Status: http.StatusInternalServerError, Msg: "保存设备密钥失败"}
	}
	pins, err := peerlink.OpenPins(m.path("peers.json"))
	if err != nil {
		undo()
		return &Error{Status: http.StatusInternalServerError, Msg: "初始化设备密钥记录失败"}
	}

	var nw tailnet.Network
	fail := func(msg string, err error) error {
		if nw != nil {
			_ = nw.Close()
		}
		undo()
		log.Printf("%s：%v", msg, err)
		return &Error{Status: http.StatusBadGateway, Msg: msg}
	}

	if authKey != "" && m.wantTailnet() {
		nw = m.network()
	}
	if nw == nil && !si.Relay {
		return fail("服务端未开启中转，且这台设备无法使用直连", errors.New("no transport available"))
	}
	registered := false
	if nw != nil {
		if err := nw.Up(ctx, authKey, m.opt.Name); err != nil {
			_ = nw.Close()
			nw = nil
			if !si.Relay {
				return fail("接入 tailnet 失败，请稍后重试", err)
			}
			log.Printf("接入 tailnet 失败，将先通过服务端中转：%v", err)
		} else {
			if err := client.Register(ctx, nw.Self().NodeID); err != nil {
				if !si.Relay {
					return fail("向服务端登记设备失败，请稍后重试", err)
				}
				log.Printf("向服务端登记 tailnet 节点失败，稍后重试：%v", err)
			} else {
				registered = true
			}
		}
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
	if err := m.start(key, pins, nw, client, trust, si, registered); err != nil {
		undo()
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
	if id, ok := renamedDevice(r, rest); ok {
		tap := &renameTap{ResponseWriter: w}
		sess.Client.Forward(tap, r, rest)
		dev, ok := tap.device()
		if !ok {
			return
		}
		// The directory shows the new name now; the refresh that follows reads it back from rift-server (decision 0109).
		if m.opt.Renamed != nil {
			m.opt.Renamed(id, dev.Name)
		}
		sess.notifyChange()
		return
	}
	sess.Client.Forward(w, r, rest)
}

// renamedDevice tells which device a forwarded request renames, when it does.
func renamedDevice(r *http.Request, rest string) (string, bool) {
	if r.Method != http.MethodPatch {
		return "", false
	}
	id, ok := strings.CutPrefix(rest, "devices/")
	if !ok || id == "" || strings.ContainsAny(id, "/") {
		return "", false
	}
	return id, true
}

// maxRenamedReply bounds the reply a rename keeps to learn the new name.
const maxRenamedReply = 64 << 10

// renameTap passes a forwarded reply straight through and keeps enough of a 200 to read the device it renamed.
type renameTap struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (t *renameTap) WriteHeader(status int) {
	t.status = status
	t.ResponseWriter.WriteHeader(status)
}

func (t *renameTap) Write(b []byte) (int, error) {
	if t.status == http.StatusOK && len(t.body) < maxRenamedReply {
		t.body = append(t.body, b[:min(len(b), maxRenamedReply-len(t.body))]...)
	}
	return t.ResponseWriter.Write(b)
}

func (t *renameTap) device() (protocol.AccountDevice, bool) {
	var dev protocol.AccountDevice
	if err := json.Unmarshal(t.body, &dev); err != nil || dev.DeviceID == "" || dev.Name == "" {
		return protocol.AccountDevice{}, false
	}
	return dev, true
}
