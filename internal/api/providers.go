package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rift/internal/protocol"
	"rift/internal/providers"
)

// Providers is the account's model providers as this device manages them (decision 0071).
type Providers interface {
	List(ctx context.Context) (protocol.ProvidersView, error)
	Create(ctx context.Context, req protocol.SaveProviderRequest) (protocol.ProviderView, error)
	Update(ctx context.Context, id string, req protocol.SaveProviderRequest) (protocol.ProviderView, error)
	Delete(ctx context.Context, id string, revision int64) error
	SetRoute(ctx context.Context, id string, r protocol.ProviderDeviceRoute) (protocol.ProviderView, error)
	ListModels(ctx context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderModelsResponse, error)
	TestProvider(ctx context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderTestResult, error)
	// Relay sends a Messages request of device from to provider id with this device's key and streams the answer back (decision 0107).
	Relay(w http.ResponseWriter, r *http.Request, from, id, path string)
	// ReceiveKey stores a key another of the account's devices pushed for provider id (decision 0108).
	ReceiveKey(ctx context.Context, id string, push protocol.ProviderKeyPush) error
	// SyncKeys carries this device's keys to the account's other devices.
	SyncKeys(ctx context.Context)
}

const providersOwnerOnly = "只有设备主人能查看和修改模型供应商"

const relayOwnerOnly = "只有同账号的电脑和服务器能转发模型请求"

const setupOwnerOnly = "只有同账号的电脑和服务器能给这台设备添加模型供应商"

const keyOwnerOnly = "只有同账号的电脑和服务器能同步模型供应商的密钥"

const (
	// keyStaysOnDevice is what a request from another device or the web is told when its body names a key.
	keyStaysOnDevice = "密钥只能在设备上填写"
	// savedProviderOnly is what such a request is told when it probes a provider nothing is saved for: it would have no key.
	savedProviderOnly = "从其他设备或网页版只能获取或测试已添加的供应商"
)

// mountProviders serves the list to the owner everywhere (the phone reads it remotely). The account's own computers and
// servers add a provider here and probe one with a typed key as if at this device (decision 0199). What is saved about a
// provider can be edited, and a saved provider probed with the key kept here, from the phone and the web too; a request
// of theirs that carries a key is refused (decision 0110).
func (s Services) mountProviders(mux *http.ServeMux) {
	p := s.Providers
	add := func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SaveProviderRequest
		dec := decode
		if s.Remote {
			dec = decodeStrict
		}
		if dec(w, r, &req) {
			v, err := p.Create(r.Context(), req)
			s.carryKeys(r, req, err)
			providerReply(w, v, err)
		}
	}
	mux.Handle("GET /v1/providers", ownerGuard(providersOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		v, err := p.List(r.Context())
		providerReply(w, v, err)
	}))
	if s.Remote {
		// Another of the account's devices calls this directly, never through the forward whitelist (decision 0107).
		mux.Handle("POST /v1/provider-relay/{id}/{rest...}", s.ownComputer(relayOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
			who, _ := s.caller(r)
			p.Relay(w, r, who.Device, r.PathValue("id"), "/"+r.PathValue("rest"))
		}))
		mux.Handle("PUT /v1/provider-key/{id}", s.ownComputer(keyOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
			var push protocol.ProviderKeyPush
			if !decodeStrict(w, r, &push) {
				return
			}
			if err := p.ReceiveKey(r.Context(), r.PathValue("id"), push); err != nil {
				providerReply(w, nil, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		mux.Handle("POST /v1/providers", s.ownComputer(setupOwnerOnly, add))
	} else {
		mux.Handle("POST /v1/providers", ownerGuard(providersOwnerOnly, add))
	}
	// From elsewhere the body must leave keys out, and a field this riftd does not know means the sender means
	// something else by it.
	dec, guard := decode, func(h http.HandlerFunc) http.HandlerFunc { return h }
	if s.Remote {
		dec, guard = decodeStrict, withoutKey
	}
	probe := func(h func(context.Context, protocol.ProbeProviderRequest) (any, error)) http.HandlerFunc {
		run := func(w http.ResponseWriter, r *http.Request) {
			var req protocol.ProbeProviderRequest
			if !dec(w, r, &req) {
				return
			}
			if s.Remote && req.ProviderID == "" && !s.fromOwnComputer(r) {
				writeError(w, http.StatusBadRequest, savedProviderOnly)
				return
			}
			if req.Proxy != nil && s.typedOnWeb(w, r, *req.Proxy) {
				return
			}
			v, err := h(r.Context(), req)
			providerReply(w, v, err)
		}
		return func(w http.ResponseWriter, r *http.Request) {
			if s.Remote && s.fromOwnComputer(r) {
				run(w, r)
				return
			}
			guard(run)(w, r)
		}
	}
	mux.Handle("PUT /v1/providers/{id}", ownerGuard(providersOwnerOnly, guard(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SaveProviderRequest
		if !dec(w, r, &req) {
			return
		}
		v, err := p.Update(r.Context(), r.PathValue("id"), req)
		s.carryKeys(r, req, err)
		providerReply(w, v, err)
	})))
	mux.Handle("DELETE /v1/providers/{id}", ownerGuard(providersOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		rev, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "缺少 revision")
			return
		}
		providerReply(w, struct{}{}, p.Delete(r.Context(), r.PathValue("id"), rev))
	}))
	mux.Handle("POST /v1/providers/models", ownerGuard(providersOwnerOnly, probe(func(ctx context.Context, req protocol.ProbeProviderRequest) (any, error) {
		return p.ListModels(ctx, req)
	})))
	mux.Handle("POST /v1/providers/test", ownerGuard(providersOwnerOnly, probe(func(ctx context.Context, req protocol.ProbeProviderRequest) (any, error) {
		return p.TestProvider(ctx, req)
	})))
	mux.Handle("PUT /v1/providers/{id}/route", ownerGuard(providersOwnerOnly, guard(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ProviderDeviceRoute
		if !dec(w, r, &req) {
			return
		}
		v, err := p.SetRoute(r.Context(), r.PathValue("id"), req)
		if err == nil && req.Mode == protocol.RouteDirect {
			s.syncKeys(r)
		}
		providerReply(w, v, err)
	})))
}

// withoutKey refuses, before anything else reads it, a request from another device or the web whose body names a key
// under any spelling encoding/json would take (decision 0110): keys are typed in where they are kept.
func withoutKey(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) == nil {
			for name := range fields {
				if strings.EqualFold(name, "api_key") || strings.EqualFold(name, "clear_key") {
					writeError(w, http.StatusBadRequest, keyStaysOnDevice)
					return
				}
			}
		}
		h(w, r)
	}
}

// carryKeys has a key that was just saved or cleared here, or that more devices may now use, carried to the account's
// other devices (decisions 0108, 0200).
func (s Services) carryKeys(r *http.Request, req protocol.SaveProviderRequest, err error) {
	if err == nil && (req.APIKey != "" || req.ClearKey || req.Sharing != "") {
		s.syncKeys(r)
	}
}

// syncKeys starts carrying keys; the person saving does not wait for that.
func (s Services) syncKeys(r *http.Request) {
	ctx := context.WithoutCancel(r.Context())
	go s.Providers.SyncKeys(ctx)
}

// providerReply passes on user-facing reasons (ours and rift-server's) and hides everything else: a request may carry a key.
func providerReply(w http.ResponseWriter, v any, err error) {
	var (
		se  *providers.ServiceError
		ve  *providers.ValidationError
		srv interface {
			HTTPStatus() int
			UserMessage() string
		}
	)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.As(err, &se):
		writeError(w, se.Status, se.Msg)
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Msg)
	case errors.As(err, &srv) && srv.HTTPStatus() == http.StatusUnauthorized:
		writeError(w, http.StatusConflict, "这台设备的登录已失效，请重新登录")
	// An unknown route answers without our JSON message: the server predates model providers.
	case errors.As(err, &srv) && srv.HTTPStatus() == http.StatusNotFound && srv.UserMessage() == "":
		writeError(w, http.StatusBadGateway, "服务端版本太旧，还不支持模型供应商，请先升级服务端")
	// It checks fields, and one it does not know is of a newer version: who can use a provider, or its protocols.
	case errors.As(err, &srv) && srv.UserMessage() == protocol.ProviderStrictError:
		writeError(w, http.StatusBadGateway, "服务端版本太旧，不认识这个供应商的新设置（例如谁能用），请先升级服务端")
	case errors.As(err, &srv) && srv.UserMessage() != "":
		writeError(w, srv.HTTPStatus(), srv.UserMessage())
	default:
		log.Printf("providers: %v", err)
		writeError(w, http.StatusBadGateway, "暂时连不上服务端，请稍后再试")
	}
}
