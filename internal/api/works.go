package api

import (
	"net/http"

	"rift/internal/protocol"
)

const worksOwnerOnly = "只有设备主人能看和改工作"

// mountWorks serves the works this device keeps (decision 0296).
func (s Services) mountWorks(mux *http.ServeMux) {
	mux.Handle("GET /v1/works", ownerGuard(worksOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Tasks.Works(r.Context(), r.URL.Query().Get("archived") != "")
		reply(w, http.StatusOK, list, err)
	}))
	mux.Handle("GET /v1/works/{id}", ownerGuard(worksOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Tasks.Work(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, v, err)
	}))
	mux.Handle("PATCH /v1/works/{id}", ownerGuard(worksOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ChangeWorkRequest
		if decode(w, r, &req) {
			v, err := s.Tasks.ChangeWork(r.Context(), r.PathValue("id"), req)
			reply(w, http.StatusOK, v, err)
		}
	}))
	mux.Handle("POST /v1/works/{id}/end", ownerGuard(worksOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.EndWorkRequest
		if decode(w, r, &req) {
			v, err := s.Tasks.EndWork(r.Context(), r.PathValue("id"), req.Version)
			reply(w, http.StatusOK, v, err)
		}
	}))
	mux.Handle("POST /v1/works/{id}/archive", ownerGuard(worksOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.ArchiveWorkRequest
		if decode(w, r, &req) {
			v, err := s.Tasks.ArchiveWork(r.Context(), r.PathValue("id"), req)
			reply(w, http.StatusOK, v, err)
		}
	}))
	mux.Handle("POST /v1/tasks/{id}/let-others", ownerGuard(worksOwnerOnly, s.task(false, func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Tasks.LetOthers(r.Context(), r.PathValue("id"))
		reply(w, http.StatusOK, v, err)
	})))
}
