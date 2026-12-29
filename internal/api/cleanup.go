package api

import (
	"net/http"

	"rift/internal/protocol"
)

const cleanupOwnerOnly = "只有设备主人能清理任务"

// mountCleanup serves what a boss's tasks are done with, for the owner to clean up or bring back (decision 0222).
func (s Services) mountCleanup(mux *http.ServeMux) {
	mux.Handle("GET /v1/categories/{id}/cleanup", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Tasks.Cleanable(r.Context(), r.PathValue("id"), r.URL.Query().Get("match") == "1")
		categoryReply(w, v, err)
	}))
	mux.Handle("POST /v1/categories/{id}/cleanup", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CleanRequest
		if decode(w, r, &req) {
			v, err := s.Tasks.Clean(r.Context(), r.PathValue("id"), req.Tasks)
			categoryReply(w, v, err)
		}
	}))
	mux.Handle("POST /v1/categories/{id}/cleanup/{record}/restore", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Tasks.Restore(r.Context(), r.PathValue("id"), r.PathValue("record"))
		categoryReply(w, v, err)
	}))
}
