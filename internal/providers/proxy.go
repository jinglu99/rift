package providers

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rift/internal/netproxy"
	"rift/internal/protocol"
)

const loopbackHost = "127.0.0.1"

// Proxies is what the user set per provider on this device (decision 0202).
type Proxies interface {
	// Proxy is how to reach provider id, password included.
	Proxy(id string) protocol.ProxySetting
	// DraftProxy is p as it would be saved for provider id, with the password kept for that address.
	DraftProxy(id string, p protocol.ProxySetting) (protocol.ProxySetting, error)
	// MoveProxy names a provider's setting anew, or drops it when to is "".
	MoveProxy(from, to string) error
}

// proxied makes base send through the proxies env names, as Claude Code itself would. bypass is what the agent's
// environment needs besides, so that its requests to the entry do not go to the proxy; nil when env names none.
func proxied(base *http.Client, env []string) (client *http.Client, bypass []string) {
	named, no := false, ""
	for _, kv := range env {
		switch k, v, _ := strings.Cut(kv, "="); strings.ToUpper(k) {
		case "HTTP_PROXY", "HTTPS_PROXY":
			named = named || v != ""
		case "NO_PROXY":
			if v != "" {
				no = v
			}
		}
	}
	if !named {
		return base, nil
	}
	if no != "" {
		no += ","
	}
	no += loopbackHost
	return netproxy.Client(base, netproxy.FromEnv(env)), []string{"NO_PROXY=" + no, "no_proxy=" + no}
}

// kept is the client for one provider's setting, made once so its connections are used again.
type kept struct {
	set    protocol.ProxySetting
	client *http.Client
}

// clientFor is what requests to provider id go out with: the proxy set for it here, else follow.
func (s *Service) clientFor(id string, follow func() *http.Client) *http.Client {
	if s.Proxies == nil || id == "" {
		return follow()
	}
	set := s.Proxies.Proxy(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	was, ok := s.clients[id]
	if ok && was.set == set {
		return was.client
	}
	if ok {
		was.client.CloseIdleConnections()
		delete(s.clients, id)
	}
	if set.Mode == "" || set.Mode == protocol.ProxyFollow {
		return follow()
	}
	c := chosen(s.prober().client, set)
	if s.clients == nil {
		s.clients = map[string]kept{}
	}
	s.clients[id] = kept{set, c}
	return c
}

func chosen(base *http.Client, set protocol.ProxySetting) *http.Client {
	return netproxy.Client(base, netproxy.Chosen(set, func(*url.URL) (*url.URL, error) { return nil, nil }))
}

// envFresh is how long the startup environment is used before its script runs again.
const envFresh = time.Minute

// outside is the client for requests made for no task here, a probe or another device's: through the proxies tasks
// here start with, so that a test says how a task would fare.
func (s *Service) outside(ctx context.Context) *http.Client {
	base := s.prober().client
	if s.StartEnv == nil {
		return base
	}
	s.envMu.Lock()
	defer s.envMu.Unlock()
	if s.envClient == nil || time.Since(s.envAt) > envFresh {
		c, _ := proxied(base, s.StartEnv(ctx))
		s.envClient, s.envAt = c, time.Now()
	}
	return s.envClient
}

// probing is the prober for req: with the form's own proxy, or the one saved for its provider.
func (s *Service) probing(ctx context.Context, req protocol.ProbeProviderRequest) (*Prober, error) {
	p := *s.prober()
	if req.Proxy == nil {
		p.client = s.clientFor(req.ProviderID, func() *http.Client { return s.outside(ctx) })
		return &p, nil
	}
	switch req.Proxy.Mode {
	case protocol.ProxyFollow:
		p.client = s.outside(ctx)
	case protocol.ProxyNone, protocol.ProxyCustom:
		set := *req.Proxy
		if set.Mode == protocol.ProxyCustom {
			if _, err := netproxy.Parse(set.URL); err != nil {
				return nil, invalid(err.Error())
			}
		}
		if s.Proxies != nil && req.ProviderID != "" {
			var err error
			if set, err = s.Proxies.DraftProxy(req.ProviderID, set); err != nil {
				return nil, invalid(err.Error())
			}
		}
		p.client = chosen(p.client, set)
	default:
		return nil, invalid("不认识的代理设置")
	}
	return &p, nil
}
