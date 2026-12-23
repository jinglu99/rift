package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"rift/internal/devices"
	"rift/internal/protocol"
)

const (
	webCookie    = "rift_web"
	webAPIPrefix = "/web/api"
	// webHeader must accompany every non-GET request: a cross-site form or fetch without CORS cannot set it.
	webHeader = "X-Rift-Web"
)

// webAPI serves the browser the same routes riftd serves the desktop on its local socket, prefixed with /web/api (decision 0077).
func (s *Server) webAPI(api http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /web/api/v1/login", s.webLogin)
	mux.HandleFunc("POST /web/api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		if ck, err := r.Cookie(webCookie); err == nil {
			if err := s.WebLogout(r.Context(), ck.Value); err != nil {
				reply(w, r, nil, err)
				return
			}
		}
		http.SetCookie(w, s.sessionCookie(r, "", -1))
		writeJSON(w, http.StatusOK, protocol.LocalAccount{ServerOnline: true, ServerRelay: s.relay != nil})
	})
	mux.HandleFunc("GET /web/api/v1/account", func(w http.ResponseWriter, r *http.Request) {
		c, err := s.webCaller(r)
		if errors.Is(err, ErrWebSession) {
			writeJSON(w, http.StatusOK, protocol.LocalAccount{ServerOnline: true, ServerRelay: s.relay != nil})
			return
		}
		if err != nil {
			reply(w, r, nil, err)
			return
		}
		s.writeWebAccount(w, r, c)
	})
	mux.Handle("/web/api/v1/account/server/{rest...}", s.withWebSession(func(w http.ResponseWriter, r *http.Request, c caller) {
		rest := r.PathValue("rest")
		if !protocol.AccountForwardAllowed(r.Method, rest) {
			writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Error: "不支持转发这个请求"})
			return
		}
		in := r.Clone(withWebCaller(r.Context(), c))
		in.URL.Path, in.URL.RawPath, in.RequestURI = "/v1/"+rest, "", ""
		in.Header.Del("Authorization")
		in.Header.Del("Cookie")
		api.ServeHTTP(w, in)
	}))
	mux.Handle("GET /web/api/v1/devices", s.withWebSession(func(w http.ResponseWriter, r *http.Request, c caller) {
		u := s.gateway.user(c)
		u.waitReady(r.Context())
		writeJSON(w, http.StatusOK, u.dir.List())
	}))
	mux.Handle("/web/api/v1/devices/{id}/{rest...}", s.withWebSession(func(w http.ResponseWriter, r *http.Request, c caller) {
		u := s.gateway.user(c)
		u.waitReady(r.Context())
		// The device must see neither the browser's session nor its origin (riftd's WebSockets check Origin against their own host).
		for _, h := range []string{"Cookie", "Origin", "Referer", webHeader} {
			r.Header.Del(h)
		}
		devices.Proxy(u.dir, u.rt, func(ctx context.Context, execID, agentID string) error {
			return s.CreateDelegation(withWebCaller(ctx, c), "", protocol.CreateDelegationRequest{ExecDeviceID: execID, AgentDeviceID: agentID})
		}).ServeHTTP(w, r)
	}))
	mux.HandleFunc("/web/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Error: "没有这个接口"})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r, s.publicURL) {
			writeJSON(w, http.StatusForbidden, protocol.ErrorResponse{Error: "请求来自别的网站，已拒绝"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// sameOrigin refuses cross-site requests: any Origin must be this server, and writes and WebSocket upgrades must carry one plus webHeader for writes.
func sameOrigin(r *http.Request, publicURL string) bool {
	origin := r.Header.Get("Origin")
	upgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	write := r.Method != http.MethodGet && r.Method != http.MethodHead
	if origin == "" {
		return !write && !upgrade
	}
	if write && r.Header.Get(webHeader) != "1" {
		return false
	}
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return false
	}
	if o.Host == r.Host {
		return true
	}
	p, err := url.Parse(publicURL)
	return err == nil && p.Host != "" && strings.EqualFold(p.Scheme+"://"+p.Host, o.Scheme+"://"+o.Host)
}

func (s *Server) webLogin(w http.ResponseWriter, r *http.Request) {
	var req protocol.LocalLoginRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.InviteLink != "" || req.CodeLink != "" {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "网页版只能用登录名和密码登录；邀请链接请直接在浏览器里打开"})
		return
	}
	secret, err := s.WebLogin(r.Context(), req.Login, req.Password)
	if err != nil {
		reply(w, r, nil, err)
		return
	}
	c, err := s.webSession(r.Context(), secret)
	if err != nil {
		reply(w, r, nil, err)
		return
	}
	s.gateway.user(c) // start finding the user's devices while the page loads
	http.SetCookie(w, s.sessionCookie(r, secret, int(WebSessionTTL.Seconds())))
	s.writeWebAccount(w, r, c)
}

func (s *Server) writeWebAccount(w http.ResponseWriter, r *http.Request, c caller) {
	u, err := s.userByID(r.Context(), c.userID)
	if err != nil {
		reply(w, r, nil, err)
		return
	}
	a := u.account()
	writeJSON(w, http.StatusOK, protocol.LocalAccount{
		LoggedIn:     true,
		ServerURL:    s.publicURL,
		Account:      &a,
		DeviceID:     GatewayDeviceID,
		ServerOnline: true,
		RelayOnline:  s.relay != nil,
		ServerRelay:  s.relay != nil,
	})
}

func (s *Server) webCaller(r *http.Request) (caller, error) {
	ck, err := r.Cookie(webCookie)
	if err != nil {
		return caller{}, ErrWebSession
	}
	return s.webSession(r.Context(), ck.Value)
}

func (s *Server) withWebSession(f func(http.ResponseWriter, *http.Request, caller)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := s.webCaller(r)
		var e *Error
		switch {
		case err == nil:
			f(w, r, c)
		case errors.As(err, &e):
			writeJSON(w, e.Status, protocol.ErrorResponse{Error: e.Msg})
		default:
			reply(w, r, nil, err)
		}
	})
}

// sessionCookie is Secure except on plain HTTP to a loopback, private-network or tailnet address: browsers drop Secure cookies from such http origins, and the owner accepted LAN cleartext (decision 0088).
func (s *Server) sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     webCookie,
		Value:    value,
		Path:     webAPIPrefix,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   !plainLocalNetwork(r),
		SameSite: http.SameSiteStrictMode,
	}
}

var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

func plainLocalNetwork(r *http.Request) bool {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || tailnetRange.Contains(ip)
}
