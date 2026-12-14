// Package api serves the riftd HTTP API (port 7443 on the tailnet, plus the local socket).
package api

import (
	"encoding/json"
	"net/http"

	"rift/internal/protocol"
)

type InfoFunc func(r *http.Request) protocol.Info

func Handler(info InfoFunc) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, info(r))
	})
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, []protocol.Info{info(r)})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
