package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/agentinstall"
	"rift/internal/auth"
	"rift/internal/protocol"
)

type fakeInstaller struct {
	started     []protocol.AgentKind
	err         error
	unsupported string
}

func (f *fakeInstaller) Unsupported(protocol.AgentKind) string { return f.unsupported }

func (f *fakeInstaller) Start(_ context.Context, kind protocol.AgentKind) (protocol.AgentInstallState, error) {
	if f.err != nil {
		return protocol.AgentInstallState{}, f.err
	}
	f.started = append(f.started, kind)
	return protocol.AgentInstallState{Agent: kind, Status: protocol.InstallRunning}, nil
}

func (f *fakeInstaller) State(kind protocol.AgentKind) protocol.AgentInstallState {
	return protocol.AgentInstallState{Agent: kind, Status: protocol.InstallIdle}
}

func TestInstallEndpoints(t *testing.T) {
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	do := func(h http.Handler, method, path string, who *auth.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if who != nil {
			req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	owner := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	amy := &auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{"/tmp"}}

	f := &fakeInstaller{}
	local := auth.Local(Handler(info, Services{Installer: f}))
	if rec := do(local, "POST", "/v1/agents/claude-code/install", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"running"`) {
		t.Fatalf("local install = %d %s", rec.Code, rec.Body)
	}
	if rec := do(local, "GET", "/v1/agents/agy/install", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"idle"`) {
		t.Fatalf("local state = %d %s", rec.Code, rec.Body)
	}

	// Another device of the account installs through the tailnet listener; a shared user cannot.
	remote := Handler(info, Services{Remote: true, Installer: f})
	if rec := do(remote, "POST", "/v1/agents/agy/install", owner); rec.Code != http.StatusOK {
		t.Fatalf("owner from another device = %d %s", rec.Code, rec.Body)
	}
	for _, m := range []string{"POST", "GET"} {
		if rec := do(remote, m, "/v1/agents/claude-code/install", amy); rec.Code != http.StatusForbidden {
			t.Fatalf("shared user %s = %d %s", m, rec.Code, rec.Body)
		}
	}
	if len(f.started) != 2 {
		t.Fatalf("started = %v", f.started)
	}

	for _, c := range []struct {
		err  error
		code int
		msg  string
	}{
		{agentinstall.ErrUnknownAgent, http.StatusBadRequest, "不认识的 Agent"},
		{&agentinstall.BusyError{Running: protocol.AgentClaudeCode}, http.StatusConflict, "正在安装 Claude Code"},
		{&agentinstall.UnsupportedError{Msg: "这台设备的处理器不支持 agy"}, http.StatusConflict, "处理器不支持"},
	} {
		h := auth.Local(Handler(info, Services{Installer: &fakeInstaller{err: c.err}}))
		if rec := do(h, "POST", "/v1/agents/codex/install", nil); rec.Code != c.code || !strings.Contains(rec.Body.String(), c.msg) {
			t.Fatalf("%v = %d %s", c.err, rec.Code, rec.Body)
		}
	}
}
