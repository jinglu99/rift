package providers

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"rift/internal/protocol"
)

// Backend is rift-server as the provider service needs it (serverclient.Client in production).
type Backend interface {
	Providers(ctx context.Context) (protocol.ProvidersResponse, error)
	PutProvider(ctx context.Context, p protocol.ProviderConfig) (protocol.ProviderConfig, error)
	DeleteProvider(ctx context.Context, id string, revision int64) error
	PutProviderRoute(ctx context.Context, r protocol.ProviderDeviceRoute) error
}

// Account is what the service needs from the current login; ok is false while logged out.
type Account func() (b Backend, selfDeviceID string, ownDevices []string, ok bool)

// ServiceError is a user-facing failure with the HTTP status the local API should answer with.
type ServiceError struct {
	Status int
	Msg    string
}

func (e *ServiceError) Error() string { return e.Msg }

var (
	ErrNotLoggedIn = &ServiceError{409, "这台设备还没有登录，不能配置模型供应商"}
	ErrNotFound    = &ServiceError{404, "找不到这个模型供应商"}
	ErrOff         = &ServiceError{409, "这台设备已关闭这个模型供应商"}
	errPrivate     = &ServiceError{409, "这个供应商设成了私有，只有添加它的设备能用"}
)

// Service keeps the account's providers in sync with rift-server and this device's keys in Secrets.
type Service struct {
	Secrets *Secrets
	Account Account
	// Local and LocalSecrets stand in for the account and its keys while this device is logged out (decision 0187).
	Local        Backend
	LocalSecrets *Secrets
	// Prober lists models and tests providers; nil uses NewProber.
	Prober *Prober
	// Dial reaches the other devices' riftd over mutual TLS 1.3; nil while this device is logged out.
	Dial func() http.RoundTripper
	// EndTask stops the agent process of a task, showing why, when its model requests can no longer go the way they started.
	EndTask func(taskID, why string)
	// MayRelay says why the model requests of a task may not go through a device; nil lets them all.
	MayRelay func(taskID, deviceID string) error
	// MayAsk says why a model request of a task may not go to a provider at host; nil lets them all.
	MayAsk func(taskID, providerID, host string) error
	// DeviceName names a device in what the entry tells the user; nil or unknown shows the device ID.
	DeviceName func(deviceID string) string
	// KeySync records which device confirmed which key revision; nil keeps the record in memory only.
	KeySync *KeySync
	// Devices is this device's directory, for the computers and servers a key goes to; nil pushes nothing.
	Devices func() []protocol.Device
	// KeyRetryEvery is how long a device that could not take a key waits before the next try; 0 is a minute.
	KeyRetryEvery time.Duration
	// Settings says per provider whether this device forwards for the other devices; nil forwards always.
	Settings interface{ RelayAllowed(providerID string) bool }
	// Proxies are the proxies set per provider on this device; nil has none.
	Proxies Proxies
	// StartEnv is the environment Claude Code starts with here outside any project; nil has no proxies in it.
	StartEnv func(ctx context.Context) []string
	// SelfName is this device's name for what it says when it does not forward; nil or empty says "这台设备".
	SelfName func() string

	mu     sync.Mutex
	cache  protocol.ProvidersResponse
	cached bool
	// cacheOf is whose providers cache holds; another account's are never shown.
	cacheOf Backend
	// readAt is when cache was last asked for; refreshing is set while reach asks in the background.
	readAt     time.Time
	refreshing bool
	// keyOnce makes the in-memory record for a service that was given none.
	keyOnce sync.Once
	// lastTry is when a push last failed, per provider and device.
	lastTry map[string]try
	// syncMu holds the pushes of one run together, so two runs do not push the same key twice.
	syncMu sync.Mutex
	// entry is the loopback listener for via tasks, once OpenEntry has run.
	entry *Entry
	// creating holds IDs whose key is saved before the server has the provider, so a sync in between keeps the key.
	creating map[string]bool
	// importMu lets one import run at a time.
	importMu sync.Mutex
	// relaying counts the model requests being forwarded for other devices.
	relaying atomic.Int32
	// clients are those of the providers with a proxy of their own.
	clients map[string]kept
	// envClient goes through the proxies of StartEnv, as they were at envAt.
	envMu     sync.Mutex
	envClient *http.Client
	envAt     time.Time
}

// Launch is how a task on this device reaches a provider.
type Launch struct {
	Provider protocol.ProviderConfig
	Mode     protocol.RouteMode
	// ViaDeviceID forwards the model requests when Mode is via.
	ViaDeviceID string
	// Env is the environment for the task's Claude Code, once a task is named.
	Env []string
	// Switch makes a model of a provider, this one or another, the task's from its next model request on.
	Switch func(providerID, model string)
	// Release gives back what Env borrowed for one task, its token; nil when there is none.
	Release func()
	// key is what this device sends the provider when Mode is direct.
	key string
}

// LocalDeviceID is this device's ID among the providers it keeps while logged out.
const LocalDeviceID = "local"

// scope is the account one operation works on, from start to end: a login or logout in between never mixes two.
type scope struct {
	b    Backend
	self string
	own  []string
	keys *Secrets
	// local is set while logged out: nothing in it is known to any other device.
	local bool
}

func (s *Service) account() (scope, error) {
	if s.Account != nil {
		if b, self, own, ok := s.Account(); ok {
			return scope{b: b, self: self, own: own, keys: s.Secrets}, nil
		}
	}
	if s.Local == nil {
		return scope{}, ErrNotLoggedIn
	}
	return scope{b: s.Local, self: LocalDeviceID, keys: s.LocalSecrets, local: true}, nil
}

// holder is the account a task's provider belongs to. One kept here while logged out goes on serving its tasks after a
// login, whether or not it is ever added to the account (decision 0187).
func (s *Service) holder(ctx context.Context, id string) (scope, error) {
	a, err := s.account()
	if err != nil || a.local || s.Local == nil {
		return a, err
	}
	kept, err := s.Local.Providers(ctx)
	if err != nil {
		log.Printf("providers: what was kept while logged out could not be read: %v", err)
		return a, nil
	}
	if slices.ContainsFunc(kept.Providers, func(p protocol.ProviderConfig) bool { return p.ID == id }) {
		return scope{b: s.Local, self: LocalDeviceID, keys: s.LocalSecrets, local: true}, nil
	}
	return a, nil
}

// signedIn is account for what only makes sense between the account's devices.
func (s *Service) signedIn() (scope, error) {
	a, err := s.account()
	if err == nil && a.local {
		return scope{}, ErrNotLoggedIn
	}
	return a, err
}

// fetch reads the server's copy, falling back to the last one when it is unreachable; synced says which.
func (s *Service) fetch(ctx context.Context, a scope) (protocol.ProvidersResponse, bool, error) {
	if a.local {
		// Its own file, so there is nothing to fall back on, and the account's copy stays as it is.
		resp, err := a.b.Providers(ctx)
		return resp, err == nil, err
	}
	known := s.settledKeys(a)
	resp, err := a.b.Providers(ctx)
	if err == nil {
		resp = adopt(ctx, a, resp)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readAt = time.Now()
	if err == nil {
		s.cache, s.cached, s.cacheOf = resp, true, a.b
		if err := s.reconcileKeys(a, resp, known); err != nil {
			return protocol.ProvidersResponse{}, false, err
		}
		return resp, true, nil
	}
	if !s.cached || s.cacheOf != a.b || serverRefused(err) {
		return protocol.ProvidersResponse{}, false, err
	}
	return s.cache, false, nil
}

// adopt makes this device the home of providers whose home left the account while it holds the account's key, so the
// other devices go through a device that can serve them again. It is a repair on the side of a read: a write that fails
// (another device adopted first) leaves resp as read, and the next read sees the winner.
func adopt(ctx context.Context, a scope, resp protocol.ProvidersResponse) protocol.ProvidersResponse {
	self, own := a.self, a.own
	// Without the account's devices read yet every home looks gone.
	if self == "" || len(own) == 0 {
		return resp
	}
	keys, err := a.keys.All()
	if err != nil {
		return resp
	}
	for i, p := range resp.Providers {
		if !current(keys[p.ID], p) || p.HomeDeviceID == self || slices.Contains(own, p.HomeDeviceID) {
			continue
		}
		p.HomeDeviceID = self
		stored, err := a.b.PutProvider(ctx, p)
		if err != nil {
			continue
		}
		resp.Providers[i] = stored
		// The home goes direct by default; an explicit route left from before would read as a manual choice.
		at := slices.IndexFunc(resp.Routes, func(r protocol.ProviderDeviceRoute) bool {
			return r.ProviderID == p.ID && r.DeviceID == self && r.Mode == protocol.RouteDirect
		})
		if at >= 0 && a.b.PutProviderRoute(ctx, protocol.ProviderDeviceRoute{ProviderID: p.ID, DeviceID: self}) == nil {
			resp.Routes = slices.Delete(resp.Routes, at, at+1)
		}
	}
	return resp
}

// settledKeys are the providers whose key was here, and that the server had, before a list is read.
func (s *Service) settledKeys(a scope) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Unreadable keys are none to delete; reconcileKeys reports the error.
	keys, _ := a.keys.All()
	known := map[string]bool{}
	for id := range keys {
		known[id] = !s.creating[id]
	}
	return known
}

// reconcileKeys lines this device's keys up with the server's list (decision 0108): a deleted provider's key goes, so
// does one the account cleared, and a key from before addresses were recorded takes the address in use. A provider not
// known before the list was read may be newer than it, so its key stays. Caller holds s.mu.
func (s *Service) reconcileKeys(a scope, resp protocol.ProvidersResponse, known map[string]bool) error {
	keys, err := a.keys.All()
	if err != nil {
		return err
	}
	for id, k := range keys {
		at := slices.IndexFunc(resp.Providers, func(p protocol.ProviderConfig) bool { return p.ID == id })
		if at < 0 {
			if known[id] {
				if err := errors.Join(a.keys.Delete(id), s.moveProxy(id, "")); err != nil {
					return err
				}
				s.keySync().drop(id)
			}
			continue
		}
		p := resp.Providers[at]
		switch {
		case p.KeyCleared && k.Revision <= p.KeyRevision:
			if err := a.keys.Delete(id); err != nil {
				return err
			}
			s.keySync().drop(id)
		case k.BaseURL == "":
			if err := a.keys.Bind(id, p.BaseURL); err != nil {
				return err
			}
		}
	}
	return nil
}

// serverRefused tells a server answer (stale login, bad request) from an outage, so only an outage uses the cache.
func serverRefused(err error) bool {
	var st interface{ HTTPStatus() int }
	return errors.As(err, &st) && st.HTTPStatus() > 0
}

// Forget drops the cached copy and every key of the account, for logout or another account signing in.
func (s *Service) Forget() error {
	s.mu.Lock()
	s.cache, s.cached, s.cacheOf = protocol.ProvidersResponse{}, false, nil
	s.mu.Unlock()
	s.keySync().clear()
	return s.Secrets.Clear()
}

// keySync is the record of confirmed pushes; without a file it lives in memory only. It takes none of the service's own
// lock: the list is reconciled under that lock.
func (s *Service) keySync() *KeySync {
	s.keyOnce.Do(func() {
		if s.KeySync == nil {
			s.KeySync = &KeySync{m: map[string]map[string]int64{}}
		}
	})
	return s.KeySync
}

// List is every provider of the account as this device sees it.
func (s *Service) List(ctx context.Context) (protocol.ProvidersView, error) {
	a, err := s.account()
	if err != nil {
		return protocol.ProvidersView{}, err
	}
	resp, synced, err := s.fetch(ctx, a)
	if err != nil {
		return protocol.ProvidersView{}, err
	}
	keys, err := a.keys.All()
	if err != nil {
		return protocol.ProvidersView{}, err
	}
	out := protocol.ProvidersView{Providers: []protocol.ProviderView{}, Synced: synced, SelfDeviceID: a.self}
	for _, p := range resp.Providers {
		out.Providers = append(out.Providers, view(p, resp.Routes, a.self, a.own, current(keys[p.ID], p)))
	}
	return out, nil
}

// view resolves p for every own device; readiness is only known for this device, which alone knows its keys. hasKey is
// whether this device holds the account's current key.
func view(p protocol.ProviderConfig, routes []protocol.ProviderDeviceRoute, self string, own []string, hasKey bool) protocol.ProviderView {
	v := protocol.ProviderView{Provider: p, HasKey: hasKey, Devices: []protocol.ProviderDeviceState{}}
	v.Self = Resolve(p, routes, self)
	v.Self.Ready, v.Self.Reason = ready(p, v.Self, self, own, hasKey)
	ids := append([]string{self}, own...)
	for i, id := range ids {
		if id == "" || slices.Contains(ids[:i], id) {
			continue
		}
		if id == self {
			v.Devices = append(v.Devices, v.Self)
			continue
		}
		v.Devices = append(v.Devices, Resolve(p, routes, id))
	}
	return v
}

func ready(p protocol.ProviderConfig, st protocol.ProviderDeviceState, self string, own []string, hasKey bool) (bool, string) {
	switch st.Mode {
	case protocol.RouteOff:
		if p.Sharing == protocol.SharingPrivate {
			return false, errPrivate.Msg
		}
		return false, "这台设备已关闭这个供应商"
	case protocol.RouteDirect:
		if p.Kind == protocol.ProviderAnthropic && !hasKey {
			return false, missingKey(p)
		}
		return true, ""
	}
	if st.ViaDeviceID == "" || st.ViaDeviceID == self || !slices.Contains(own, st.ViaDeviceID) {
		return false, "借用的设备已不在你的设备里"
	}
	return true, ""
}

func (s *Service) find(ctx context.Context, a scope, id string) (protocol.ProviderConfig, []protocol.ProviderDeviceRoute, error) {
	resp, _, err := s.fetch(ctx, a)
	if err != nil {
		return protocol.ProviderConfig{}, nil, err
	}
	for _, p := range resp.Providers {
		if p.ID == id {
			return p, resp.Routes, nil
		}
	}
	return protocol.ProviderConfig{}, nil, ErrNotFound
}

// configOf is the provider the form at req describes, starting from cur: its ID and home stay, and so do who can use it,
// the protocols it speaks and the count of its key unless the form changes them.
func configOf(cur protocol.ProviderConfig, req protocol.SaveProviderRequest) protocol.ProviderConfig {
	protocols := req.Protocols
	if len(protocols) == 0 {
		protocols = cur.Protocols
	}
	return protocol.ProviderConfig{ID: cur.ID, Kind: req.Kind, Name: strings.TrimSpace(req.Name), BaseURL: strings.TrimSpace(req.BaseURL),
		Models: req.Models, KeyHeader: req.KeyHeader, Sharing: cmp.Or(req.Sharing, cur.Sharing), Protocols: protocols, HomeDeviceID: cur.HomeDeviceID, Revision: req.Revision, KeyRevision: cur.KeyRevision, KeyCleared: cur.KeyCleared}
}

// setKey stores k for provider id; an empty one removes the entry.
func setKey(a scope, id string, k Key) error {
	if k.Value == "" {
		return a.keys.Delete(id)
	}
	return a.keys.Set(id, k)
}

// Create sets up a provider with this device as its home, for this device only unless the form says otherwise
// (decision 0200); an API provider needs its key here.
func (s *Service) Create(ctx context.Context, req protocol.SaveProviderRequest) (protocol.ProviderView, error) {
	a, err := s.account()
	if err != nil {
		return protocol.ProviderView{}, err
	}
	req.Sharing = cmp.Or(req.Sharing, protocol.SharingPrivate)
	if a.local {
		// One device has nobody to share with; what joining the account makes of it is up to Import.
		req.Sharing = protocol.SharingUnset
	}
	key := strings.TrimSpace(req.APIKey)
	p := configOf(protocol.ProviderConfig{ID: "p_" + randHex(8), HomeDeviceID: a.self}, req)
	if key != "" {
		p.KeyRevision = 1
	}
	p.Revision = 0
	if err := Validate(p); err != nil {
		return protocol.ProviderView{}, err
	}
	if p.Kind == protocol.ProviderAnthropic && key == "" {
		return protocol.ProviderView{}, &ValidationError{"请填写密钥"}
	}
	stored, err := s.create(ctx, a, p, Key{Value: key, Revision: p.KeyRevision, BaseURL: p.BaseURL})
	if err != nil {
		return protocol.ProviderView{}, err
	}
	return view(stored, nil, a.self, a.own, key != ""), nil
}

// Update edits the shared config at the revision read. A key typed here or a clear is the whole account's (decision 0108):
// every device that is to have the key gets it, a clear reaches them all, and how any device reaches the provider is not touched.
func (s *Service) Update(ctx context.Context, id string, req protocol.SaveProviderRequest) (protocol.ProviderView, error) {
	a, err := s.account()
	if err != nil {
		return protocol.ProviderView{}, err
	}
	cur, _, err := s.find(ctx, a, id)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	if a.local {
		req.Sharing = protocol.SharingUnset
	}
	if err := Validate(configOf(cur, req)); err != nil {
		return protocol.ProviderView{}, err
	}
	if req.Sharing != "" && req.Sharing != cur.Sharing {
		if err := s.homeFollows(a, cur); err != nil {
			return protocol.ProviderView{}, err
		}
	}
	key, clearing := strings.TrimSpace(req.APIKey), req.ClearKey
	if key == "" && !clearing {
		if _, err := a.b.PutProvider(ctx, configOf(cur, req)); err != nil {
			return protocol.ProviderView{}, err
		}
		return s.viewOf(ctx, a, id)
	}
	next := Key{Value: key, Revision: cur.KeyRevision + 1, BaseURL: strings.TrimSpace(req.BaseURL)}
	if err := s.changeKey(ctx, a, id, cur, req, next); err != nil {
		return protocol.ProviderView{}, err
	}
	if clearing {
		s.keySync().drop(id)
	}
	return s.viewOf(ctx, a, id)
}

// homeFollows refuses a choice of who can use p while its home is known to run a riftd from before there was one: that
// home would go on handing the key to every device.
func (s *Service) homeFollows(a scope, p protocol.ProviderConfig) error {
	if s.Devices == nil || p.HomeDeviceID == a.self {
		return nil
	}
	for _, d := range s.Devices() {
		// A home not heard from since this riftd started has no version to go by.
		if d.Info.DeviceID == p.HomeDeviceID && d.Info.RiftdVersion != "" && !d.Info.ProviderSharing {
			return &ServiceError{http.StatusConflict, d.Info.Name + " 上的 Rift 版本太旧，升级后才能选择谁能用这个供应商"}
		}
	}
	return nil
}

// changeKey writes a key change through: the key lands here first, the server then counts the next revision with the rest
// of the form, and SyncKeys carries it on. A server that refuses leaves this device as it was.
func (s *Service) changeKey(ctx context.Context, a scope, id string, cur protocol.ProviderConfig, req protocol.SaveProviderRequest, k Key) error {
	before, _, err := a.keys.Get(id)
	if err != nil {
		return err
	}
	if err := setKey(a, id, k); err != nil {
		return err
	}
	stored, err := s.writeKeyChange(ctx, a, id, cur, req, k.Value == "")
	if err != nil {
		return errors.Join(err, setKey(a, id, before))
	}
	// Another device's write made the retry land on a later revision.
	if k.Value != "" && (k.Revision != stored.KeyRevision || k.BaseURL != stored.BaseURL) {
		return setKey(a, id, Key{Value: k.Value, Revision: stored.KeyRevision, BaseURL: stored.BaseURL})
	}
	return nil
}

// writeKeyChange stores the form with the key change on top of cur. A write another device got in first makes the server
// refuse; it is made once more on top of that device's write, so the later key wins and the revision counts both.
func (s *Service) writeKeyChange(ctx context.Context, a scope, id string, cur protocol.ProviderConfig, req protocol.SaveProviderRequest, cleared bool) (protocol.ProviderConfig, error) {
	write := func(revision int64) (protocol.ProviderConfig, error) {
		p := configOf(cur, req)
		p.Revision, p.KeyRevision, p.KeyCleared = revision, cur.KeyRevision+1, cleared
		return a.b.PutProvider(ctx, p)
	}
	stored, err := write(req.Revision)
	var refused interface{ HTTPStatus() int }
	if err == nil || !errors.As(err, &refused) || refused.HTTPStatus() != http.StatusConflict {
		return stored, err
	}
	if cur, _, err = s.find(ctx, a, id); err != nil {
		return protocol.ProviderConfig{}, err
	}
	return write(cur.Revision)
}

func (s *Service) viewOf(ctx context.Context, a scope, id string) (protocol.ProviderView, error) {
	p, routes, err := s.find(ctx, a, id)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	k, _, err := a.keys.Get(id)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	return view(p, routes, a.self, a.own, current(k, p)), nil
}

// Delete removes the provider for the whole account and this device's key for it.
func (s *Service) Delete(ctx context.Context, id string, revision int64) error {
	a, err := s.account()
	if err != nil {
		return err
	}
	if err := a.b.DeleteProvider(ctx, id, revision); err != nil {
		return err
	}
	s.keySync().drop(id)
	return errors.Join(s.moveProxy(id, ""), a.keys.Delete(id))
}

func (s *Service) moveProxy(from, to string) error {
	if s.Proxies == nil {
		return nil
	}
	return s.Proxies.MoveProxy(from, to)
}

// SetRoute chooses how one of the account's devices reaches a provider; an empty mode returns to the default.
func (s *Service) SetRoute(ctx context.Context, id string, r protocol.ProviderDeviceRoute) (protocol.ProviderView, error) {
	a, err := s.account()
	if err != nil {
		return protocol.ProviderView{}, err
	}
	r.ProviderID = id
	if err := s.setRoute(ctx, a, r); err != nil {
		return protocol.ProviderView{}, err
	}
	return s.viewOf(ctx, a, id)
}

func (s *Service) setRoute(ctx context.Context, a scope, r protocol.ProviderDeviceRoute) error {
	return a.b.PutProviderRoute(ctx, r)
}

// Launch resolves how this device reaches provider id right now. Given a task it also carries what that task's process
// needs: the loopback entry's address and a token standing in for the key, good until Release. base is the environment
// the process starts with, for the proxies in it.
func (s *Service) Launch(ctx context.Context, taskID, id string, base []string) (Launch, error) {
	a, err := s.holder(ctx, id)
	if err != nil {
		return Launch{}, err
	}
	p, routes, err := s.find(ctx, a, id)
	if err != nil {
		return Launch{}, err
	}
	l, err := route(a, p, routes)
	if err != nil || taskID == "" {
		return l, err
	}
	s.mu.Lock()
	entry := s.entry
	s.mu.Unlock()
	if entry == nil {
		return Launch{}, errNoEntry
	}
	env, t, release := entry.forTask(taskID, p.ID, base)
	l.Env, l.Switch, l.Release = env, t.Switch, release
	return l, nil
}

// route is how this device reaches p now. The mode goes back with a failure too.
func route(a scope, p protocol.ProviderConfig, routes []protocol.ProviderDeviceRoute) (Launch, error) {
	st := Resolve(p, routes, a.self)
	l := Launch{Provider: p, Mode: st.Mode, ViaDeviceID: st.ViaDeviceID}
	switch st.Mode {
	case protocol.RouteOff:
		if p.Sharing == protocol.SharingPrivate {
			return l, errPrivate
		}
		return l, ErrOff
	case protocol.RouteVia:
		if ok, reason := ready(p, st, a.self, a.own, false); !ok {
			return l, &ServiceError{409, reason}
		}
		return l, nil
	}
	var err error
	l.key, err = directKey(a, p)
	return l, err
}

// routeFresh is how long a direct route is used as last read before it is read again.
const routeFresh = 30 * time.Second

// reach is route for one model request. A provider this device reaches itself does not wait for rift-server: the last
// copy serves, and is read again in the background.
func (s *Service) reach(ctx context.Context, id string) (Launch, error) {
	a, err := s.holder(ctx, id)
	if err != nil {
		return Launch{}, err
	}
	s.mu.Lock()
	resp, cached := s.cache, s.cached && s.cacheOf == a.b
	refresh := cached && !s.refreshing && time.Since(s.readAt) > routeFresh
	if refresh {
		s.refreshing = true
	}
	s.mu.Unlock()
	if refresh {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), routeFresh)
			defer cancel()
			_, _, _ = s.fetch(ctx, a)
			s.mu.Lock()
			s.refreshing = false
			s.mu.Unlock()
		}()
	}
	if at := slices.IndexFunc(resp.Providers, func(p protocol.ProviderConfig) bool { return p.ID == id }); cached && at >= 0 {
		if l, err := route(a, resp.Providers[at], resp.Routes); err == nil && l.Mode == protocol.RouteDirect {
			return l, nil
		}
	}
	return s.Launch(ctx, "", id, nil)
}

func directKey(a scope, p protocol.ProviderConfig) (string, error) {
	k, _, err := a.keys.Get(p.ID)
	if err != nil {
		return "", err
	}
	if p.Kind == protocol.ProviderAnthropic && !current(k, p) {
		return "", &ServiceError{http.StatusConflict, missingKey(p)}
	}
	if k.Value == "" {
		if p.Kind != protocol.ProviderLocal {
			return "", ErrNoKey
		}
		return localPlaceholderKey, nil
	}
	return k.Value, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) prober() *Prober {
	if s.Prober != nil {
		return s.Prober
	}
	return NewProber()
}

// probesHere says whether this device reaches p itself, so its key (or loopback address) is the right one to try.
func probesHere(p protocol.ProviderConfig, routes []protocol.ProviderDeviceRoute, self string) bool {
	return self == p.HomeDeviceID || Resolve(p, routes, self).Mode == protocol.RouteDirect
}

// probeKey picks the key for a probe: the typed one, else the saved one if the address is unchanged, else a local model's placeholder.
func (s *Service) probeKey(ctx context.Context, req protocol.ProbeProviderRequest) (string, error) {
	if !req.Kind.Valid() {
		return "", invalid("不认识的供应商类型")
	}
	if !req.KeyHeader.Valid() {
		return "", errKeyHeader
	}
	if err := validateURL(req.Kind, req.BaseURL); err != nil {
		return "", err
	}
	if key := strings.TrimSpace(req.APIKey); key != "" {
		return key, nil
	}
	if req.ProviderID != "" {
		a, err := s.account()
		if err != nil {
			return "", err
		}
		p, routes, err := s.find(ctx, a, req.ProviderID)
		if err != nil {
			return "", err
		}
		// A saved key only goes where it was saved for, never to an address typed since.
		if p.Kind != req.Kind || strings.TrimSpace(p.BaseURL) != strings.TrimSpace(req.BaseURL) {
			return "", invalid("改了服务地址，请重新填写密钥再获取或测试")
		}
		if !probesHere(p, routes, a.self) {
			return "", &ServiceError{409, "这台电脑不直接连接这个供应商，请在填了密钥的设备上获取或测试"}
		}
		k, _, err := a.keys.Get(p.ID)
		if err != nil {
			return "", err
		}
		if p.Kind == protocol.ProviderAnthropic && !current(k, p) {
			return "", &ServiceError{409, missingKey(p)}
		}
		if k.Value != "" {
			return k.Value, nil
		}
	}
	if req.Kind == protocol.ProviderLocal {
		return localPlaceholderKey, nil
	}
	if req.ProviderID != "" {
		return "", invalid("这台电脑没有这个供应商的密钥，请先填写密钥")
	}
	return "", invalid("请先填写密钥")
}

// ListModels asks the provider in req which models it serves.
func (s *Service) ListModels(ctx context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderModelsResponse, error) {
	key, err := s.probeKey(ctx, req)
	if err != nil {
		return protocol.ProviderModelsResponse{}, err
	}
	p, err := s.probing(ctx, req)
	if err != nil {
		return protocol.ProviderModelsResponse{}, err
	}
	return p.ListModels(ctx, req.Kind, req.BaseURL, key, req.KeyHeader)
}

// TestProvider sends one tiny message to req's model; a failed test is a result, an error means it was not sent.
func (s *Service) TestProvider(ctx context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderTestResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return protocol.ProviderTestResult{}, invalid("请选择要测试的模型")
	}
	how := cmp.Or(req.Protocol, protocol.ProtocolAnthropic)
	if !how.Valid() {
		return protocol.ProviderTestResult{}, errProtocol
	}
	key, err := s.probeKey(ctx, req)
	if err != nil {
		return protocol.ProviderTestResult{}, err
	}
	p, err := s.probing(ctx, req)
	if err != nil {
		return protocol.ProviderTestResult{}, err
	}
	return p.Test(ctx, req.BaseURL, key, req.KeyHeader, how, model), nil
}
