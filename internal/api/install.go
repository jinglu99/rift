package api

import (
	"context"
	"errors"
	"net/http"

	"rift/internal/agentinstall"
	"rift/internal/protocol"
)

// Installer installs agent CLIs on this device (decision 0095).
type Installer interface {
	Start(ctx context.Context, kind protocol.AgentKind) (protocol.AgentInstallState, error)
	State(kind protocol.AgentKind) protocol.AgentInstallState
}

const installOwnerOnly = "只有设备主人能安装 Agent"

func (s Services) mountInstall(mux *http.ServeMux) {
	mux.Handle("POST /v1/agents/{kind}/install", ownerGuard(installOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		st, err := s.Installer.Start(r.Context(), protocol.AgentKind(r.PathValue("kind")))
		var busy *agentinstall.BusyError
		switch {
		case errors.Is(err, agentinstall.ErrUnknownAgent):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.As(err, &busy):
			writeError(w, http.StatusConflict, err.Error())
		case err != nil:
			writeError(w, http.StatusInternalServerError, err.Error())
		default:
			writeJSON(w, http.StatusOK, st)
		}
	}))
	mux.Handle("GET /v1/agents/{kind}/install", ownerGuard(installOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		kind := protocol.AgentKind(r.PathValue("kind"))
		if _, ok := agentinstall.Commands[kind]; !ok {
			writeError(w, http.StatusBadRequest, agentinstall.ErrUnknownAgent.Error())
			return
		}
		writeJSON(w, http.StatusOK, s.Installer.State(kind))
	}))
}
