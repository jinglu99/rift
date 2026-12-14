package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"rift/internal/protocol"
)

// Handler serves the rift-server HTTP API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /v1/pubkey", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, protocol.PubkeyResponse{Pubkey: s.Pubkey()})
	})
	mux.HandleFunc("POST /v1/join", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.JoinRequest
		if !readJSON(w, r, &req) {
			return
		}
		resp, err := s.Join(r.Context(), req.Code)
		reply(w, r, resp, err)
	})
	mux.HandleFunc("POST /v1/devices/register", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.RegisterDeviceRequest
		if !readJSON(w, r, &req) {
			return
		}
		err := s.Register(r.Context(), bearer(r), req)
		reply(w, r, struct{}{}, err)
	})
	mux.HandleFunc("POST /v1/token", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Token(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		resp, err := s.Devices(r.Context(), bearer(r))
		reply(w, r, resp, err)
	})
	mux.HandleFunc("POST /v1/join-codes", func(w http.ResponseWriter, r *http.Request) {
		// An empty body means a device join code, as before kinds existed.
		var req protocol.JoinCommandRequest
		if r.ContentLength != 0 && !readJSON(w, r, &req) {
			return
		}
		resp, err := s.JoinCommand(r.Context(), bearer(r), req.Kind)
		reply(w, r, resp, err)
	})
	return mux
}

func bearer(r *http.Request) string {
	v, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "请求格式不对"})
		return false
	}
	return true
}

func reply(w http.ResponseWriter, r *http.Request, v any, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, v)
	case errors.Is(err, ErrUnauthorized):
		writeJSON(w, http.StatusUnauthorized, protocol.ErrorResponse{Error: "加入码或设备凭证无效"})
	case errors.Is(err, ErrBadRequest):
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "请求缺少必要字段"})
	case errors.Is(err, ErrConflict):
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: "这台设备已经属于别的用户或别的凭证"})
	case errors.Is(err, ErrNotJoined):
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: "设备还没有登记"})
	default:
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		writeJSON(w, http.StatusBadGateway, protocol.ErrorResponse{Error: "服务端暂时无法完成：" + err.Error()})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
