package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"

	"rift/internal/netproxy"
	"rift/internal/protocol"
)

// maxRelayBody bounds one forwarded model request, pictures included.
const maxRelayBody = 32 << 20

var (
	errRelayPath = &ServiceError{http.StatusNotFound, "不支持转发这个请求"}
	errTooBig    = &ServiceError{http.StatusRequestEntityTooLarge, "请求太大，最多 32 MB"}
)

// spokenAt keeps the relay from becoming an open proxy to the provider: only the two Messages routes and the Responses one
// go through, each to providers that speak its protocol. Codex asks for nothing else (decision 0212).
func spokenAt(path string) (protocol.ModelProtocol, bool) {
	switch path {
	case messagesPath, messagesPath + "/count_tokens":
		return protocol.ProtocolAnthropic, true
	case responsesPath:
		return protocol.ProtocolResponses, true
	}
	return "", false
}

// speaks refuses a request in a protocol p is not marked for.
func speaks(p protocol.ProviderConfig, how protocol.ModelProtocol) error {
	if protocol.Speaks(p.Protocols, how) {
		return nil
	}
	name := "Anthropic Messages"
	if how == protocol.ProtocolResponses {
		name = "OpenAI Responses"
	}
	return &ServiceError{http.StatusBadRequest, "模型供应商「" + p.Name + "」没有标明支持 " + name + " 协议"}
}

// relayKey is the provider and the key this device sends to it for a request relayed for device from.
func (s *Service) relayKey(ctx context.Context, from, id string) (protocol.ProviderConfig, string, error) {
	a, err := s.signedIn()
	if err != nil {
		return protocol.ProviderConfig{}, "", err
	}
	p, routes, err := s.find(ctx, a, id)
	if err != nil {
		return protocol.ProviderConfig{}, "", err
	}
	if s.Settings != nil && !s.Settings.RelayAllowed(p.ID) {
		return protocol.ProviderConfig{}, "", &ServiceError{http.StatusForbidden, s.selfName() + " 不替其他设备转发「" + p.Name + "」"}
	}
	if Resolve(p, routes, a.self).Mode == protocol.RouteOff {
		return protocol.ProviderConfig{}, "", ErrOff
	}
	// A riftd from before Sharing asks regardless of it.
	if p.Sharing != protocol.SharingUnset && Resolve(p, routes, from).Mode == protocol.RouteOff {
		return protocol.ProviderConfig{}, "", &ServiceError{http.StatusForbidden, "「" + p.Name + "」没有开放给你这台设备使用"}
	}
	k, _, err := a.keys.Get(p.ID)
	if err != nil {
		return protocol.ProviderConfig{}, "", err
	}
	key := k.Value
	if p.Kind == protocol.ProviderAnthropic && !current(k, p) {
		// Only the account's key goes out: one the account moved on from would keep a stale key in use.
		return protocol.ProviderConfig{}, "", &ServiceError{http.StatusConflict, "这台设备没有这个供应商的密钥"}
	}
	if key == "" {
		key = localPlaceholderKey
	}
	return p, key, nil
}

func (s *Service) selfName() string {
	if s.SelfName != nil {
		if n := s.SelfName(); n != "" {
			return n
		}
	}
	return "这台设备"
}

// relayRequestHeader tells which of the caller's headers go on to the provider. Its credentials are replaced by this
// device's key; Accept-Encoding is left to the transport, which would hand back compressed bytes with nothing saying so.
func relayRequestHeader(k string) bool {
	switch strings.ToLower(k) {
	case "authorization", "x-api-key", "proxy-authorization", "cookie", "accept-encoding",
		"connection", "proxy-connection", "keep-alive", "te", "trailer", "transfer-encoding", "upgrade":
		return false
	}
	return true
}

// relayResponseHeader tells which of the provider's headers go back to the agent. Codex sends x-codex-turn-state back with the
// next request of a turn, and reads the other OpenAI ones.
func relayResponseHeader(k string) bool {
	k = strings.ToLower(k)
	return k == "content-type" || k == "request-id" || k == "retry-after" || k == "x-should-retry" ||
		k == "x-request-id" || k == "x-reasoning-included" || k == "x-codex-turn-state" || strings.HasPrefix(k, "openai-") ||
		strings.HasPrefix(k, "anthropic-") || strings.HasPrefix(k, "x-ratelimit-")
}

// Relay answers a model request from, another of the account's devices, sent for provider id: it goes to the provider with
// this device's key and the answer streams back as it comes (decision 0107).
func (s *Service) Relay(w http.ResponseWriter, r *http.Request, from, id, path string) {
	how, ok := spokenAt(path)
	if !ok {
		relayError(w, errRelayPath)
		return
	}
	s.relaying.Add(1)
	defer s.relaying.Add(-1)
	p, key, err := s.relayKey(r.Context(), from, id)
	if err == nil {
		err = speaks(p, how)
	}
	if err != nil {
		relayError(w, err)
		return
	}
	client := s.clientFor(p.ID, func() *http.Client { return s.outside(r.Context()) })
	resp, err := toProvider(r, client, p, key, path, http.MaxBytesReader(w, r.Body, maxRelayBody), r.ContentLength)
	if err != nil {
		// Go hands back the body's own read error, and only the request's size limit can make it fail here.
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			relayError(w, errTooBig)
			return
		}
		why := "这台设备连不上模型供应商"
		if p := netproxy.Explain(err); p != "" {
			why = s.selfName() + " " + p
		}
		relayError(w, &ServiceError{http.StatusBadGateway, why})
		return
	}
	defer resp.Body.Close()
	answer(w, resp)
}

// Relaying is how many model requests are being forwarded for other devices right now.
func (s *Service) Relaying() int { return int(s.relaying.Load()) }

// toProvider sends r's model request to p as Claude Code made it, but with key as its credentials.
func toProvider(r *http.Request, client *http.Client, p protocol.ProviderConfig, key, path string, body io.Reader, size int64) (*http.Response, error) {
	target := endpoint(p.BaseURL, path)
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	for k, v := range r.Header {
		if relayRequestHeader(k) {
			req.Header[k] = v
		}
	}
	carryKey(req.Header, p.KeyHeader, key)
	resp, err := client.Do(req)
	if err == nil && resp.StatusCode >= 300 {
		hideKey(resp, key)
	}
	return resp, err
}

// minHidden is the shortest key worth hiding: a shorter one, as local gateways take, turns up in ordinary words.
const minHidden = 8

// KeyNames maps every key kept on this device to what the user calls it, for keeping them out of conversations. A provider
// not heard of since the start goes without its name.
func (s *Service) KeyNames(ctx context.Context) (map[string]string, error) {
	s.mu.Lock()
	known := slices.Clone(s.cache.Providers)
	s.mu.Unlock()
	out := map[string]string{}
	var failed error
	add := func(keys *Secrets, of func() []protocol.ProviderConfig) {
		if keys == nil {
			return
		}
		all, err := keys.All()
		failed = errors.Join(failed, err)
		if len(all) == 0 {
			return
		}
		named := of()
		for id, k := range all {
			if k.Value == "" || k.Value == localPlaceholderKey {
				continue
			}
			out[k.Value] = "一个模型供应商的密钥"
			if i := slices.IndexFunc(named, func(p protocol.ProviderConfig) bool { return p.ID == id }); i >= 0 {
				out[k.Value] = "供应商「" + named[i].Name + "」的密钥"
			}
		}
	}
	add(s.LocalSecrets, func() []protocol.ProviderConfig {
		if s.Local == nil {
			return nil
		}
		kept, err := s.Local.Providers(ctx)
		if err != nil {
			return nil
		}
		return kept.Providers
	})
	add(s.Secrets, func() []protocol.ProviderConfig { return known })
	return out, failed
}

// hideKey takes key out of what the provider says about a request it turned down. The agent shows those words in the
// conversation, and some providers quote the key they were sent (decision 0220).
func hideKey(resp *http.Response, key string) {
	if len(key) < minHidden || key == localPlaceholderKey {
		return
	}
	said := bytes.ReplaceAll(trouble(resp), []byte(key), []byte("***"))
	resp.Body = io.NopCloser(bytes.NewReader(said))
	resp.ContentLength = int64(len(said))
}

// answer passes a model's answer on as it comes, with only the headers the agent needs.
func answer(w http.ResponseWriter, resp *http.Response) {
	for k, v := range resp.Header {
		if relayResponseHeader(k) {
			w.Header()[k] = v
		}
	}
	w.WriteHeader(resp.StatusCode)
	stream(w, resp.Body)
}

// stream copies body to w a chunk at a time, so an SSE answer goes out as it arrives. A body that breaks off midway
// leaves nothing more to say: the status and headers have gone out already.
func stream(w http.ResponseWriter, body io.Reader) {
	rc := http.NewResponseController(w)
	_, err := io.Copy(writerFunc(func(b []byte) (int, error) {
		n, err := w.Write(b)
		if err == nil {
			_ = rc.Flush()
		}
		return n, err
	}), body)
	if err != nil {
		log.Printf("providers: relay stream to the caller broke: %v", err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

func relayError(w http.ResponseWriter, err error) {
	var se *ServiceError
	status, msg := http.StatusBadGateway, "暂时连不上服务端，请稍后再试"
	if errors.As(err, &se) {
		status, msg = se.Status, se.Msg
	} else {
		log.Printf("providers: relay refused: %v", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: msg})
}
