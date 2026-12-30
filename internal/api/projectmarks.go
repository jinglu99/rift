package api

import (
	"context"
	"encoding/json"
	"net/http"

	"rift/internal/projectmarks"
	"rift/internal/protocol"
)

const projectSyncOnly = "只有同账号自己的设备能核对项目设置"

// ProjectSync has the account's devices agree on what the user set for projects (projectmarks.Syncer in production).
type ProjectSync interface {
	Sync(ctx context.Context)
	Receive(req protocol.ProjectSync, phone bool) (protocol.ProjectSync, error)
}

// mountProjectSync answers the account's other devices. A phone keeps them too: it is to be quiet of what the user muted
// on a computer that is off by now.
func (s Services) mountProjectSync(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/project-sync", func(w http.ResponseWriter, r *http.Request) {
		computer := s.fromOwnComputer(r)
		if !computer && !s.fromOwnPhone(r) {
			writeError(w, http.StatusForbidden, projectSyncOnly)
			return
		}
		var req protocol.ProjectSync
		// Not strict: a newer Rift may say more.
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, projectmarks.MaxSyncBody)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求格式不对")
			return
		}
		v, err := s.ProjectMarks.Receive(req, !computer)
		reply(w, http.StatusOK, v, err)
	})
}

// fromOwnPhone is whether r is from a device of the account that is no computer as far as the directory knows, which may
// not list phones; the web gateway keeps nothing.
func (s Services) fromOwnPhone(r *http.Request) bool {
	p, _ := s.caller(r)
	dir := s.joined().Devices
	if !p.Owner || p.Delegated || p.Device == "" || p.Device == protocol.WebGatewayDeviceID || dir == nil {
		return false
	}
	dev, known := dir.Get(p.Device)
	return !known || dev.Mine
}

// mountProjectMarks serves the user's own clients.
func (s Services) mountProjectMarks(mux *http.ServeMux) {
	mux.Handle("GET /v1/project-marks", ownerOnly(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.Tasks.ProjectMarks())
	}))
	mux.Handle("PUT /v1/project-marks", settingsOwner(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.MuteProjectsRequest
		if decode(w, r, &req) {
			v, err := s.Tasks.MuteProjects(req)
			reply(w, http.StatusOK, v, err)
		}
	}))
}
