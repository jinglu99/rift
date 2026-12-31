package api

import (
	"net/http"
	"strconv"

	"rift/internal/protocol"
)

const cleanupOwnerOnly = "只有设备主人能清理任务"

// mountCleanup serves what a boss's tasks are done with, for the owner to clean up or bring back (decision 0222).
func (s Services) mountCleanup(mux *http.ServeMux) {
	mux.Handle("GET /v1/categories/{id}/cleanup", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("live") == "1" {
			since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
			v, err := s.Tasks.CleanableNow(r.Context(), r.PathValue("id"), q.Get("match") == "1", since)
			categoryReply(w, v, err)
			return
		}
		v, err := s.Tasks.Cleanable(r.Context(), r.PathValue("id"), q.Get("match") == "1")
		categoryReply(w, v, err)
	}))
	mux.Handle("POST /v1/categories/{id}/cleanup", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.CleanRequest
		if !decode(w, r, &req) {
			return
		}
		if req.Background {
			j, err := s.Tasks.CleanLater(r.Context(), r.PathValue("id"), req.Tasks)
			categoryReply(w, protocol.CleanResponse{Outcomes: []protocol.CleanOutcome{}, Job: &j}, err)
		} else {
			v, err := s.Tasks.Clean(r.Context(), r.PathValue("id"), req.Tasks)
			categoryReply(w, v, err)
		}
	}))
	mux.Handle("GET /v1/categories/{id}/cleanup/job", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		j, err := s.Tasks.CleanJob(r.PathValue("id"))
		categoryReply(w, protocol.CleanJobReply{Job: j}, err)
	}))
	mux.Handle("POST /v1/categories/{id}/cleanup/stop", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		j, err := s.Tasks.StopCleaning(r.PathValue("id"))
		categoryReply(w, protocol.CleanJobReply{Job: j}, err)
	}))
	mux.Handle("POST /v1/categories/{id}/cleanup/{record}/restore", ownerGuard(cleanupOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Tasks.Restore(r.Context(), r.PathValue("id"), r.PathValue("record"))
		categoryReply(w, v, err)
	}))
}
