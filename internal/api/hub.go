package api

import (
	"encoding/json"
	"net/http"

	"rift/internal/auth"
	"rift/internal/hub"
	"rift/internal/protocol"
)

const (
	hubPeersOnly = "只有同账号的电脑和服务器能派活和送结果"
	toolsOwner   = "只有设备主人能查看这台设备有什么工具"
)

// mountHub answers for tasks on the account's other computers and servers, and shows the owner what this device has.
func (s Services) mountHub(mux *http.ServeMux) {
	mux.Handle("GET /v1/capabilities", ownerGuard(toolsOwner, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Tasks.Capabilities(r.Context()))
	}))
	if !s.Remote {
		return
	}
	mux.Handle("POST /v1/hub/calls", s.ownComputer(hubPeersOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.HubCall
		if !loose(w, r, &req) {
			return
		}
		from, _ := auth.From(r.Context())
		v, err := s.Tasks.HubCall(r.Context(), from.Device, req)
		reply(w, http.StatusOK, v, err)
	}))
	mux.Handle("POST /v1/hub/reports", s.ownComputer(hubPeersOnly, func(w http.ResponseWriter, r *http.Request) {
		var req protocol.HubReport
		if !loose(w, r, &req) {
			return
		}
		from, _ := auth.From(r.Context())
		reply(w, http.StatusOK, struct{}{}, s.Tasks.TakeReport(r.Context(), from.Device, req))
	}))
}

// loose reads a message of another device: a newer Rift may say more.
func loose(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, hub.MaxBody)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式不对")
		return false
	}
	return true
}
