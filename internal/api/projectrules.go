package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"rift/internal/auth"
	"rift/internal/protocol"
)

const (
	rulesOwnerOnly = "只有设备主人能看和改项目组的规范"
	// maxRulesBody has room for the longest rules with every character of them escaped.
	maxRulesBody = 2 << 20
)

// mountProjectRules serves the rules of project groups to their owner; agents are turned away before they get here, with
// a command of their own (usersAlone) as with the token of a task.
func (s Services) mountProjectRules(mux *http.ServeMux) {
	owner := func(h http.HandlerFunc) http.Handler {
		return ownerGuard(rulesOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
			if p, _ := auth.From(r.Context()); p.AgentTask != "" || s.Tasks.OthersToken(bearerToken(r), "") {
				writeError(w, http.StatusForbidden, rulesOwnerOnly)
				return
			}
			h(w, r)
		})
	}
	mux.Handle("GET /v1/project-rules", owner(func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Tasks.ProjectRules(r.Context(), r.URL.Query().Get("path"))
		reply(w, http.StatusOK, v, err)
	}))
	mux.Handle("PUT /v1/project-rules", owner(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.SaveRulesRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRulesBody)).Decode(&req); err != nil {
			var long *http.MaxBytesError
			if errors.As(err, &long) {
				writeError(w, http.StatusRequestEntityTooLarge, "内容超过 256 KB，太长了，没有保存")
				return
			}
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		v, err := s.Tasks.SaveProjectRules(r.Context(), req)
		reply(w, http.StatusOK, v, err)
	}))
}
