package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"rift/internal/protocol"
	"rift/internal/server/preview"
	"rift/internal/server/web"
)

// Handler serves the rift-server HTTP API, the browser invite page and, unless turned off, the web app and its API.
func (s *Server) Handler() http.Handler {
	h := s.ownHandler()
	if s.previews == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// First, whatever the path: a page asks its own server for /v1/x or /web/api/y, and gets its own server's answer.
		if preview.Match(r) {
			s.previews.ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) ownHandler() http.Handler {
	api := s.apiHandler()
	if !s.web {
		return api
	}
	webAPI := s.webAPI(api)
	static := web.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, webAPIPrefix+"/"):
			webAPI.ServeHTTP(w, r)
		case strings.HasPrefix(p, "/v1/"), strings.HasPrefix(p, "/invite/"), p == "/healthz":
			api.ServeHTTP(w, r)
		default:
			static.ServeHTTP(w, r)
		}
	})
}

func (s *Server) apiHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /v1/server-info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.ServerInfo())
	})
	mux.HandleFunc("GET /v1/pubkey", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, protocol.PubkeyResponse{Pubkey: s.Pubkey()})
	})
	mux.HandleFunc("POST /v1/login", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.LoginRequest
		if readJSON(w, r, &req) {
			resp, err := s.Login(r.Context(), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("POST /v1/invites/{code}/accept", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.AcceptInviteRequest
		if readJSON(w, r, &req) {
			resp, err := s.AcceptInvite(r.Context(), r.PathValue("code"), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("GET /invite/{code}", s.invitePage)
	mux.HandleFunc("POST /invite/{code}", s.invitePage)

	mux.HandleFunc("POST /v1/devices/register", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.RegisterDeviceRequest
		if readJSON(w, r, &req) {
			reply(w, r, struct{}{}, s.Register(r.Context(), bearer(r), req))
		}
	})
	mux.HandleFunc("POST /v1/token", func(w http.ResponseWriter, r *http.Request) {
		protoVer, _ := strconv.Atoi(r.Header.Get("X-Rift-Protocol"))
		resp, err := s.TokenWithProtocol(r.Context(), bearer(r), protoVer)
		reply(w, r, resp, err)
	})
	mux.HandleFunc("POST /v1/devices/self/tailnet-key", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.TailnetKey(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	if s.relay != nil {
		mux.HandleFunc("GET /v1/relay/listen", s.relay.ServeListen)
		mux.HandleFunc("GET /v1/relay/dial", s.relay.ServeDial)
		mux.HandleFunc("GET /v1/relay/accept", s.relay.ServeAccept)
	}
	mux.HandleFunc("GET /v1/trust", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Trust(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("GET /v1/account", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Account(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("POST /v1/logout", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, struct{}{}, s.Logout(r.Context(), bearer(r)))
	})
	mux.HandleFunc("PUT /v1/password", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ChangePasswordRequest
		if readJSON(w, r, &req) {
			reply(w, r, struct{}{}, s.ChangePassword(r.Context(), bearer(r), req))
		}
	})
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Devices(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("DELETE /v1/devices/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, struct{}{}, s.RemoveDevice(r.Context(), bearer(r), r.PathValue("id")))
	})
	mux.HandleFunc("PATCH /v1/devices/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.RenameDeviceRequest
		if readStrictJSON(w, r, &req, "请求格式不对") {
			resp, err := s.RenameDevice(r.Context(), bearer(r), r.PathValue("id"), req.Name)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("GET /v1/devices/{id}/shares", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Shares(r.Context(), bearer(r), r.PathValue("id"))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("PUT /v1/devices/{id}/shares", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.PutShareRequest
		if readJSON(w, r, &req) {
			resp, err := s.PutShare(r.Context(), bearer(r), r.PathValue("id"), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("DELETE /v1/devices/{id}/shares", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, struct{}{}, s.DeleteShare(r.Context(), bearer(r), r.PathValue("id"), r.URL.Query().Get("user_id")))
	})
	mux.HandleFunc("GET /v1/accessible-devices", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.AccessibleDevices(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("POST /v1/delegations", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CreateDelegationRequest
		if readJSON(w, r, &req) {
			reply(w, r, struct{}{}, s.CreateDelegation(r.Context(), bearer(r), req))
		}
	})
	mux.HandleFunc("POST /v1/previews", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CreatePreviewRequest
		if readJSON(w, r, &req) {
			resp, err := s.CreatePreview(r.Context(), bearer(r), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("POST /v1/delegation-token", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.DelegationTokenRequest
		if readJSON(w, r, &req) {
			resp, err := s.DelegationToken(r.Context(), bearer(r), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("GET /v1/providers", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Providers(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("PUT /v1/providers/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ProviderConfig
		if readStrictJSON(w, r, &req, providerStrictMsg) {
			resp, err := s.PutProvider(r.Context(), bearer(r), r.PathValue("id"), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("DELETE /v1/providers/{id}", func(w http.ResponseWriter, r *http.Request) {
		rev, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "缺少 revision"})
			return
		}
		reply(w, r, struct{}{}, s.DeleteProvider(r.Context(), bearer(r), r.PathValue("id"), rev))
	})
	mux.HandleFunc("PUT /v1/provider-routes", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ProviderDeviceRoute
		if readStrictJSON(w, r, &req, providerStrictMsg) {
			resp, err := s.PutProviderRoute(r.Context(), bearer(r), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("GET /v1/env-vars", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.EnvVars(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("PUT /v1/env-vars/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.EnvVarMeta
		if readStrictJSON(w, r, &req, envVarStrictMsg) {
			resp, err := s.PutEnvVar(r.Context(), bearer(r), r.PathValue("id"), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("POST /v1/env-vars/{id}/replace", func(w http.ResponseWriter, r *http.Request) {
		rev, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "缺少 revision"})
			return
		}
		var req protocol.EnvVarMeta
		if readStrictJSON(w, r, &req, envVarStrictMsg) {
			resp, err := s.ReplaceEnvVar(r.Context(), bearer(r), r.PathValue("id"), rev, req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("DELETE /v1/env-vars/{id}", func(w http.ResponseWriter, r *http.Request) {
		rev, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "缺少 revision"})
			return
		}
		reply(w, r, struct{}{}, s.DeleteEnvVar(r.Context(), bearer(r), r.PathValue("id"), rev))
	})
	mux.HandleFunc("PUT /v1/env-vars-held", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.EnvVarHeld
		if readStrictJSON(w, r, &req, envVarStrictMsg) {
			reply(w, r, struct{}{}, s.PutEnvVarHeld(r.Context(), bearer(r), req))
		}
	})
	mux.HandleFunc("GET /v1/agent-prefs", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.AgentPrefs(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("PUT /v1/agent-prefs/{agent}", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SaveAgentPrefsRequest
		if readStrictJSON(w, r, &req, "请求格式不对") {
			resp, err := s.PutAgentPrefs(r.Context(), bearer(r), protocol.AgentKind(r.PathValue("agent")), req)
			reply(w, r, resp, err)
		}
	})
	// Agent profiles were replaced by per-agent prefs (decision 0123); a desktop still asking for them is too old.
	gone := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusGone, protocol.ErrorResponse{Error: "Agent 配置改版了，请升级桌面端"})
	}
	mux.HandleFunc("/v1/agent-profiles", gone)
	mux.HandleFunc("/v1/agent-profiles/{id}", gone)
	mux.HandleFunc("POST /v1/login-codes", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.LoginCode(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("GET /v1/users", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Users(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})

	mux.HandleFunc("GET /v1/admin/users", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.AdminUsers(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("POST /v1/admin/invites", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CreateInviteRequest
		if readJSON(w, r, &req) {
			resp, err := s.CreateInvite(r.Context(), bearer(r), req)
			reply(w, r, resp, err)
		}
	})
	mux.HandleFunc("POST /v1/admin/users/{id}/disable", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, struct{}{}, s.SetDisabled(r.Context(), bearer(r), r.PathValue("id"), true))
	})
	mux.HandleFunc("POST /v1/admin/users/{id}/enable", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, struct{}{}, s.SetDisabled(r.Context(), bearer(r), r.PathValue("id"), false))
	})
	mux.HandleFunc("POST /v1/admin/users/{id}/reset-password", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.ResetPassword(r.Context(), bearer(r), r.PathValue("id"))
		reply(w, r, resp, err)
	})
	return mux
}

func bearer(r *http.Request) string {
	v, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(v)
}

const envVarStrictMsg = "请求格式不对，环境变量的值不能发到服务端"

const providerStrictMsg = "请求格式不对，供应商配置里不能带密钥字段"

// readStrictJSON refuses unknown fields, so a client cannot slip a key or auth header into stored account settings (decision 0071).
func readStrictJSON(w http.ResponseWriter, r *http.Request, v any, msg string) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: msg})
		return false
	}
	return true
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "请求格式不对"})
		return false
	}
	return true
}

// reply logs only unexpected errors, and only the route pattern: bodies and some paths carry passwords and codes.
func reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	var e *Error
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.As(err, &e):
		writeJSON(w, e.Status, protocol.ErrorResponse{Error: e.Msg})
	default:
		log.Printf("%s: %v", r.Pattern, err)
		writeJSON(w, http.StatusBadGateway, protocol.ErrorResponse{Error: "服务端暂时无法完成，请稍后再试"})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
