package api

import (
	"context"
	"net/http"

	"rift/internal/protocol"
)

// LocalSettings is what this device keeps in place of an account while logged out (decision 0187).
type LocalSettings interface {
	Kept(ctx context.Context) (protocol.LocalSettings, error)
	// Import adds it to the account logged in now and answers with what is left.
	Import(ctx context.Context) (protocol.LocalSettings, error)
	AgentPrefs(ctx context.Context) (protocol.AgentPrefsResponse, error)
	PutAgentPrefs(ctx context.Context, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error)
}

// mountLocalSettings is for the local socket only: another device's user is logged in, and adds from here or not at all.
func (s Services) mountLocalSettings(mux *http.ServeMux) {
	l := s.LocalSettings
	mux.HandleFunc("GET /v1/local-settings", func(w http.ResponseWriter, r *http.Request) {
		v, err := l.Kept(r.Context())
		providerReply(w, v, err)
	})
	mux.HandleFunc("POST /v1/local-settings/import", func(w http.ResponseWriter, r *http.Request) {
		// Hanging up halfway would leave part of it behind for no reason.
		ctx := context.WithoutCancel(r.Context())
		v, err := l.Import(ctx)
		if s.Providers != nil {
			go s.Providers.SyncKeys(ctx)
		}
		providerReply(w, v, err)
	})
	// The account's model settings, answered from here while there is no account.
	const prefs = "/v1/account/server/agent-prefs"
	mux.HandleFunc("GET "+prefs, func(w http.ResponseWriter, r *http.Request) {
		if s.Account.Status().LoggedIn {
			s.Account.Forward(w, r, "agent-prefs")
			return
		}
		v, err := l.AgentPrefs(r.Context())
		providerReply(w, v, err)
	})
	mux.HandleFunc("PUT "+prefs+"/{agent}", func(w http.ResponseWriter, r *http.Request) {
		agent := r.PathValue("agent")
		if s.Account.Status().LoggedIn {
			s.Account.Forward(w, r, "agent-prefs/"+agent)
			return
		}
		var req protocol.SaveAgentPrefsRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := l.PutAgentPrefs(r.Context(), protocol.AgentKind(agent), req)
		providerReply(w, v, err)
	})
}
