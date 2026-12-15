package api

import (
	"context"
	"errors"
	"log"
	"net/http"

	"rift/internal/account"
	"rift/internal/protocol"
)

// Account is this device's login, served only on the local socket.
type Account interface {
	Status() protocol.LocalAccount
	Login(ctx context.Context, req protocol.LocalLoginRequest) error
	Logout(ctx context.Context) error
	SetTryDirect(ctx context.Context, on bool) error
	// Forward relays a whitelisted request to rift-server's /v1/<rest> with the device credential.
	Forward(w http.ResponseWriter, r *http.Request, rest string)
}

// MountAccount adds the local account routes; the phone node serves them too.
func MountAccount(mux *http.ServeMux, a Account) {
	mux.HandleFunc("GET /v1/account", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.Status())
	})
	mux.HandleFunc("POST /v1/login", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.LocalLoginRequest
		if !decode(w, r, &req) {
			return
		}
		if err := a.Login(r.Context(), req); err != nil {
			accountFailure(w, err)
			return
		}
		writeJSON(w, http.StatusOK, a.Status())
	})
	mux.HandleFunc("POST /v1/logout", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Logout(r.Context()); err != nil {
			accountFailure(w, err)
			return
		}
		writeJSON(w, http.StatusOK, a.Status())
	})
	mux.HandleFunc("PUT /v1/account/direct", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SetDirectRequest
		if !decode(w, r, &req) {
			return
		}
		if err := a.SetTryDirect(r.Context(), req.TryDirect); err != nil {
			accountFailure(w, err)
			return
		}
		writeJSON(w, http.StatusOK, a.Status())
	})
	mux.HandleFunc("/v1/account/server/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		a.Forward(w, r, r.PathValue("rest"))
	})
}

// accountFailure never echoes the request: it may carry a password, an invite code or a login code.
func accountFailure(w http.ResponseWriter, err error) {
	var e *account.Error
	switch {
	case errors.As(err, &e) && e.SwitchFrom != "":
		writeJSON(w, e.Status, protocol.SwitchAccountResponse{Error: e.Msg, SwitchFrom: e.SwitchFrom})
	case errors.As(err, &e):
		writeError(w, e.Status, e.Msg)
	default:
		log.Printf("account: %v", err)
		writeError(w, http.StatusInternalServerError, "操作失败，请稍后重试")
	}
}
