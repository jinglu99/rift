package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"rift/internal/agent"
	"rift/internal/agentinstall"
	"rift/internal/protocol"
	"rift/internal/terminal"
)

// Installer installs agent CLIs on this device (decision 0099).
type Installer interface {
	Start(ctx context.Context, kind protocol.AgentKind) (protocol.AgentInstallState, error)
	State(kind protocol.AgentKind) protocol.AgentInstallState
	// Unsupported says why this device cannot run kind; "" when it can.
	Unsupported(kind protocol.AgentKind) string
}

const installOwnerOnly = "只有设备主人能安装 Agent"

func (s Services) mountInstall(mux *http.ServeMux) {
	mux.Handle("POST /v1/agents/{kind}/install", ownerGuard(installOwnerOnly, func(w http.ResponseWriter, r *http.Request) {
		st, err := s.Installer.Start(r.Context(), protocol.AgentKind(r.PathValue("kind")))
		var busy *agentinstall.BusyError
		var unsupported *agentinstall.UnsupportedError
		switch {
		case errors.Is(err, agentinstall.ErrUnknownAgent):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.As(err, &busy), errors.As(err, &unsupported):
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

const loginOwnerOnly = "只有设备主人能登录 Agent"

// agentLogin runs the agent's own login command on a terminal; there is no shell, so nothing else can be typed into the device.
func (s Services) agentLogin(w http.ResponseWriter, r *http.Request) {
	kind := protocol.AgentKind(r.PathValue("kind"))
	args, ok := agentinstall.LoginArgs[kind]
	if !ok {
		writeError(w, http.StatusBadRequest, agentinstall.ErrUnknownAgent.Error())
		return
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		writeError(w, http.StatusUpgradeRequired, "登录终端要用 WebSocket 连接")
		return
	}
	if msg := s.Installer.Unsupported(kind); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	path, err := agent.LookPath(agentinstall.Commands[kind])
	if err != nil {
		writeError(w, http.StatusConflict, agentinstall.Names[kind]+" 还没安装，先安装再登录")
		return
	}
	home, _ := os.UserHomeDir()
	var baseEnv []string
	if s.Tasks != nil {
		baseEnv, err = s.Tasks.PrepareDeviceAgentEnv(r.Context(), kind, home)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if baseEnv != nil {
			// OAuth login must never carry ANTHROPIC_BASE_URL (decision 0071).
			baseEnv = agent.StripEnvKeys(baseEnv, "ANTHROPIC_BASE_URL")
		}
	}
	extra, release := agentinstall.LoginEnv[kind], func() {}
	if s.LoginProxy != nil {
		env := baseEnv
		if env == nil {
			env = os.Environ()
		}
		var vars, first []string
		vars, first, release, err = s.LoginProxy(kind, env)
		if err != nil {
			release()
			writeError(w, http.StatusInternalServerError, "没能准备登录用的代理")
			return
		}
		extra = append(slices.Clone(extra), vars...)
		args = append(first, args...)
	}
	key := "agent-login:" + string(kind)
	q := r.URL.Query()
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	a, hello, replay, err := s.Terminals.AttachCommandWithBaseEnv(key, append([]string{path}, args...), baseEnv, extra, home, dim(q.Get("cols")), dim(q.Get("rows")), q.Get("session"), max(since, 0))
	if err != nil {
		release()
	}
	switch {
	case errors.Is(err, terminal.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.pumpTerminal(w, r, a, hello, replay)
	a.Detach()
	if replaced, _, _ := a.Ended(); replaced {
		// The login goes on in another window, with the way out it was started with.
		return
	}
	release()
	// A login left half-way would wait for a code nobody can paste any more.
	s.Terminals.CloseTask(key)
	if s.LoginDone != nil {
		s.LoginDone(kind)
	}
}
