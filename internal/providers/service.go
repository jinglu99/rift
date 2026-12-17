package providers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"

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
)

// Service keeps the account's providers in sync with rift-server and this device's keys in Secrets.
type Service struct {
	Secrets *Secrets
	Account Account
	// Prober lists models and tests providers; nil uses NewProber.
	Prober *Prober
	// Dial reaches the other devices' riftd over mutual TLS 1.3; nil while this device is logged out.
	Dial func() http.RoundTripper
	// EndTask stops the agent process of a task, showing why, when its model requests can no longer go the way they started.
	EndTask func(taskID, why string)
	// DeviceName names a device in what the entry tells the user; nil or unknown shows the device ID.
	DeviceName func(deviceID string) string

	mu     sync.Mutex
	cache  protocol.ProvidersResponse
	cached bool
	// entry is the loopback listener for via tasks, once OpenEntry has run.
	entry *Entry
	// creating holds IDs whose key is saved before the server has the provider, so a sync in between keeps the key.
	creating map[string]bool
}

// Launch is how a task on this device reaches a provider.
type Launch struct {
	Provider protocol.ProviderConfig
	Mode     protocol.RouteMode
	// ViaDeviceID forwards the model requests when Mode is via.
	ViaDeviceID string
	// Env is the environment for the task's Claude Code: set when Mode is direct, and for via once a task is named.
	Env []string
	// Release gives back what Env borrowed for one task, its relay token; nil when there is none.
	Release func()
}

func (s *Service) account() (Backend, string, []string, error) {
	if s.Account == nil {
		return nil, "", nil, ErrNotLoggedIn
	}
	b, self, own, ok := s.Account()
	if !ok {
		return nil, "", nil, ErrNotLoggedIn
	}
	return b, self, own, nil
}

// fetch reads the server's copy, falling back to the last one when it is unreachable; synced says which.
func (s *Service) fetch(ctx context.Context, b Backend) (protocol.ProvidersResponse, bool, error) {
	resp, err := b.Providers(ctx)
	if err == nil {
		resp = s.adopt(ctx, b, resp)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.cache, s.cached = resp, true
		if err := s.dropDeletedKeys(resp); err != nil {
			return protocol.ProvidersResponse{}, false, err
		}
		return resp, true, nil
	}
	if !s.cached || serverRefused(err) {
		return protocol.ProvidersResponse{}, false, err
	}
	return s.cache, false, nil
}

// adopt makes this device the home of providers whose home left the account while it holds their key, so the other devices
// borrow from a device that can serve them again. It is a repair on the side of a read: a write that fails (another device
// adopted first) leaves resp as read, and the next read sees the winner.
func (s *Service) adopt(ctx context.Context, b Backend, resp protocol.ProvidersResponse) protocol.ProvidersResponse {
	_, self, own, ok := s.Account()
	// Without the account's devices read yet every home looks gone.
	if !ok || self == "" || len(own) == 0 {
		return resp
	}
	has, err := s.Secrets.Has()
	if err != nil {
		return resp
	}
	for i, p := range resp.Providers {
		if !has[p.ID] || p.HomeDeviceID == self || slices.Contains(own, p.HomeDeviceID) {
			continue
		}
		p.HomeDeviceID = self
		stored, err := b.PutProvider(ctx, p)
		if err != nil {
			continue
		}
		resp.Providers[i] = stored
		// The home goes direct by default; an explicit route left from before would read as a manual choice.
		at := slices.IndexFunc(resp.Routes, func(r protocol.ProviderDeviceRoute) bool {
			return r.ProviderID == p.ID && r.DeviceID == self && r.Mode == protocol.RouteDirect
		})
		if at >= 0 && b.PutProviderRoute(ctx, protocol.ProviderDeviceRoute{ProviderID: p.ID, DeviceID: self}) == nil {
			resp.Routes = slices.Delete(resp.Routes, at, at+1)
		}
	}
	return resp
}

// dropDeletedKeys removes keys of providers the account no longer has; deleted IDs are never reused. Caller holds s.mu.
func (s *Service) dropDeletedKeys(resp protocol.ProvidersResponse) error {
	has, err := s.Secrets.Has()
	if err != nil {
		return err
	}
	for id := range has {
		if !s.creating[id] && !slices.ContainsFunc(resp.Providers, func(p protocol.ProviderConfig) bool { return p.ID == id }) {
			if err := s.Secrets.Delete(id); err != nil {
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

// Forget drops the cached copy and every key, for logout or another account signing in.
func (s *Service) Forget() error {
	s.mu.Lock()
	s.cache, s.cached = protocol.ProvidersResponse{}, false
	s.mu.Unlock()
	return s.Secrets.Clear()
}

// List is every provider of the account as this device sees it.
func (s *Service) List(ctx context.Context) (protocol.ProvidersView, error) {
	b, self, own, err := s.account()
	if err != nil {
		return protocol.ProvidersView{}, err
	}
	resp, synced, err := s.fetch(ctx, b)
	if err != nil {
		return protocol.ProvidersView{}, err
	}
	has, err := s.Secrets.Has()
	if err != nil {
		return protocol.ProvidersView{}, err
	}
	out := protocol.ProvidersView{Providers: []protocol.ProviderView{}, Synced: synced, SelfDeviceID: self}
	for _, p := range resp.Providers {
		out.Providers = append(out.Providers, view(p, resp.Routes, self, own, has[p.ID]))
	}
	return out, nil
}

// view resolves p for every own device; readiness is only known for this device, which alone knows its keys.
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
		return false, "这台设备已关闭这个供应商"
	case protocol.RouteDirect:
		if p.Kind == protocol.ProviderAnthropic && !hasKey {
			return false, "这台设备还没有填写密钥"
		}
		return true, ""
	}
	if st.ViaDeviceID == "" || st.ViaDeviceID == self || !slices.Contains(own, st.ViaDeviceID) {
		return false, "借用的设备已不在你的设备里"
	}
	return true, ""
}

func (s *Service) find(ctx context.Context, b Backend, id string) (protocol.ProviderConfig, []protocol.ProviderDeviceRoute, error) {
	resp, _, err := s.fetch(ctx, b)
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

func configOf(id, home string, req protocol.SaveProviderRequest) protocol.ProviderConfig {
	return protocol.ProviderConfig{ID: id, Kind: req.Kind, Name: strings.TrimSpace(req.Name), BaseURL: strings.TrimSpace(req.BaseURL),
		Models: req.Models, HomeDeviceID: home, Revision: req.Revision}
}

// Create sets up a provider with this device as its home; an API provider needs its key here.
func (s *Service) Create(ctx context.Context, req protocol.SaveProviderRequest) (protocol.ProviderView, error) {
	b, self, own, err := s.account()
	if err != nil {
		return protocol.ProviderView{}, err
	}
	p := configOf("p_"+randHex(8), self, req)
	p.Revision = 0
	if err := Validate(p); err != nil {
		return protocol.ProviderView{}, err
	}
	key := strings.TrimSpace(req.APIKey)
	if p.Kind == protocol.ProviderAnthropic && key == "" {
		return protocol.ProviderView{}, &ValidationError{"请填写密钥"}
	}
	// Key first: a provider whose home has no key would be unusable everywhere.
	if key != "" {
		s.mu.Lock()
		if s.creating == nil {
			s.creating = map[string]bool{}
		}
		s.creating[p.ID] = true
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.creating, p.ID)
			s.mu.Unlock()
		}()
		if err := s.Secrets.Set(p.ID, key); err != nil {
			return protocol.ProviderView{}, err
		}
	}
	stored, err := b.PutProvider(ctx, p)
	if err != nil {
		_ = s.Secrets.Delete(p.ID)
		return protocol.ProviderView{}, err
	}
	return view(stored, nil, self, own, key != ""), nil
}

// Update edits the shared config at the revision read; a key given here makes this device reach the provider directly.
func (s *Service) Update(ctx context.Context, id string, req protocol.SaveProviderRequest) (protocol.ProviderView, error) {
	b, self, own, err := s.account()
	if err != nil {
		return protocol.ProviderView{}, err
	}
	cur, routes, err := s.find(ctx, b, id)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	p := configOf(id, cur.HomeDeviceID, req)
	if err := Validate(p); err != nil {
		return protocol.ProviderView{}, err
	}
	stored, err := b.PutProvider(ctx, p)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	key := strings.TrimSpace(req.APIKey)
	switch {
	case key != "":
		if err := s.Secrets.Set(id, key); err != nil {
			return protocol.ProviderView{}, err
		}
		if self != stored.HomeDeviceID {
			if err := s.setRoute(ctx, b, protocol.ProviderDeviceRoute{ProviderID: id, DeviceID: self, Mode: protocol.RouteDirect}); err != nil {
				return protocol.ProviderView{}, err
			}
		}
	case req.ClearKey:
		if err := s.Secrets.Delete(id); err != nil {
			return protocol.ProviderView{}, err
		}
		if st := Resolve(stored, routes, self); st.Explicit && st.Mode == protocol.RouteDirect && self != stored.HomeDeviceID {
			if err := s.setRoute(ctx, b, protocol.ProviderDeviceRoute{ProviderID: id, DeviceID: self}); err != nil {
				return protocol.ProviderView{}, err
			}
		}
	}
	return s.viewOf(ctx, b, id, self, own)
}

func (s *Service) viewOf(ctx context.Context, b Backend, id, self string, own []string) (protocol.ProviderView, error) {
	p, routes, err := s.find(ctx, b, id)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	_, hasKey, err := s.Secrets.Get(id)
	if err != nil {
		return protocol.ProviderView{}, err
	}
	return view(p, routes, self, own, hasKey), nil
}

// Delete removes the provider for the whole account and this device's key for it.
func (s *Service) Delete(ctx context.Context, id string, revision int64) error {
	b, _, _, err := s.account()
	if err != nil {
		return err
	}
	if err := b.DeleteProvider(ctx, id, revision); err != nil {
		return err
	}
	return s.Secrets.Delete(id)
}

// SetRoute chooses how one of the account's devices reaches a provider; an empty mode returns to the default.
func (s *Service) SetRoute(ctx context.Context, id string, r protocol.ProviderDeviceRoute) (protocol.ProviderView, error) {
	b, self, own, err := s.account()
	if err != nil {
		return protocol.ProviderView{}, err
	}
	r.ProviderID = id
	if err := s.setRoute(ctx, b, r); err != nil {
		return protocol.ProviderView{}, err
	}
	return s.viewOf(ctx, b, id, self, own)
}

func (s *Service) setRoute(ctx context.Context, b Backend, r protocol.ProviderDeviceRoute) error {
	return b.PutProviderRoute(ctx, r)
}

// Launch resolves how a task on this device reaches provider id right now. Given a task, a via route also carries what
// that task's process needs: the loopback entry's address and a token standing in for the key, ours until Release.
func (s *Service) Launch(ctx context.Context, taskID, id string) (Launch, error) {
	b, self, own, err := s.account()
	if err != nil {
		return Launch{}, err
	}
	p, routes, err := s.find(ctx, b, id)
	if err != nil {
		return Launch{}, err
	}
	// The mode goes back with a failure too: a process started on one route has to end once the route is another.
	st := Resolve(p, routes, self)
	l := Launch{Provider: p, Mode: st.Mode, ViaDeviceID: st.ViaDeviceID}
	switch st.Mode {
	case protocol.RouteOff:
		return l, ErrOff
	case protocol.RouteVia:
		if ok, reason := ready(p, st, self, own, false); !ok {
			return l, &ServiceError{409, reason}
		}
		if taskID == "" {
			return Launch{Provider: p, Mode: st.Mode, ViaDeviceID: st.ViaDeviceID}, nil
		}
		s.mu.Lock()
		entry := s.entry
		s.mu.Unlock()
		if entry == nil {
			return Launch{}, errNoEntry
		}
		env, release := entry.forTask(taskID, p.ID)
		return Launch{Provider: p, Mode: st.Mode, ViaDeviceID: st.ViaDeviceID, Env: env, Release: release}, nil
	}
	env, err := s.directEnv(p)
	if err != nil {
		return l, err
	}
	l.Env = env
	return l, nil
}

func (s *Service) directEnv(p protocol.ProviderConfig) ([]string, error) {
	key, _, err := s.Secrets.Get(p.ID)
	if err != nil {
		return nil, err
	}
	env, err := Env(p, key)
	if errors.Is(err, ErrNoKey) {
		return nil, &ServiceError{409, ErrNoKey.Error()}
	}
	return env, err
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
	if err := validateURL(req.Kind, req.BaseURL); err != nil {
		return "", err
	}
	if key := strings.TrimSpace(req.APIKey); key != "" {
		return key, nil
	}
	if req.ProviderID != "" {
		b, self, _, err := s.account()
		if err != nil {
			return "", err
		}
		p, routes, err := s.find(ctx, b, req.ProviderID)
		if err != nil {
			return "", err
		}
		// A saved key only goes where it was saved for, never to an address typed since.
		if p.Kind != req.Kind || strings.TrimSpace(p.BaseURL) != strings.TrimSpace(req.BaseURL) {
			return "", invalid("改了服务地址，请重新填写密钥再获取或测试")
		}
		if !probesHere(p, routes, self) {
			return "", &ServiceError{409, "这台电脑不直接连接这个供应商，请在填了密钥的设备上获取或测试"}
		}
		key, _, err := s.Secrets.Get(p.ID)
		if err != nil {
			return "", err
		}
		if key != "" {
			return key, nil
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
	return s.prober().ListModels(ctx, req.Kind, req.BaseURL, key)
}

// TestProvider sends one tiny message to req's model; a failed test is a result, an error means it was not sent.
func (s *Service) TestProvider(ctx context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderTestResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return protocol.ProviderTestResult{}, invalid("请选择要测试的模型")
	}
	key, err := s.probeKey(ctx, req)
	if err != nil {
		return protocol.ProviderTestResult{}, err
	}
	return s.prober().Test(ctx, req.BaseURL, key, model), nil
}
