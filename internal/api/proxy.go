package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"rift/internal/devicesettings"
	"rift/internal/netproxy"
	"rift/internal/protocol"
)

// proxyPasswordOnDevice is what the web is told when it sends a proxy's password: it would pass rift-server in the clear.
const proxyPasswordOnDevice = "代理的密码只能在桌面端或手机上填写"

func settingsReply(w http.ResponseWriter, v any, err error) {
	var ve *devicesettings.ValidationError
	if errors.As(err, &ve) {
		writeError(w, http.StatusBadRequest, ve.Msg)
		return
	}
	reply(w, http.StatusOK, v, err)
}

// typedOnWeb refuses p when it came from the web with a password in it (decision 0110).
func (s Services) typedOnWeb(w http.ResponseWriter, r *http.Request, p protocol.ProxySetting) bool {
	who, _ := s.caller(r)
	if who.Device != protocol.WebGatewayDeviceID || p.Mode != protocol.ProxyCustom {
		return false
	}
	u, err := netproxy.Parse(p.URL)
	if err != nil || !hasPassword(u) {
		return false
	}
	writeError(w, http.StatusBadRequest, proxyPasswordOnDevice)
	return true
}

func hasPassword(u *url.URL) bool {
	_, has := u.User.Password()
	return has
}

// testProxy tries the way to an agent's service with what the form says, without the agent's sign-in.
func (s Services) testProxy(w http.ResponseWriter, r *http.Request) {
	var req protocol.ProxyTestRequest
	if !decode(w, r, &req) || s.typedOnWeb(w, r, req.Proxy) {
		return
	}
	kind := protocol.AgentKind(strings.TrimPrefix(req.Source, protocol.ProxyAgentPrefix))
	if netproxy.Source(kind) != req.Source || netproxy.Targets[kind] == "" {
		writeError(w, http.StatusBadRequest, "只能测试 Agent 账号的代理")
		return
	}
	set, err := s.DeviceSettings.DraftProxy(req.Source, req.Proxy)
	if err != nil {
		settingsReply(w, nil, err)
		return
	}
	var env []string
	if s.AgentEnv != nil {
		if env, err = s.AgentEnv(r.Context(), kind); err != nil {
			writeJSON(w, http.StatusOK, protocol.ProxyTestResult{Message: err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, netproxy.Test(r.Context(), kind, set, env))
}
