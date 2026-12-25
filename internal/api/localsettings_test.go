package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/localsettings"
	"rift/internal/protocol"
	"rift/internal/providers"
)

// stubAccount is a login that answers forwarded requests itself.
type stubAccount struct {
	Account
	in bool
}

func (a *stubAccount) Status() protocol.LocalAccount { return protocol.LocalAccount{LoggedIn: a.in} }

func (a *stubAccount) Forward(w http.ResponseWriter, r *http.Request, rest string) {
	writeJSON(w, http.StatusOK, map[string]string{"forwarded": r.Method + " " + rest})
}

func TestLocalSettingsRoutes(t *testing.T) {
	acct := &stubAccount{}
	local := &localsettings.Service{Store: localsettings.NewStore(filepath.Join(t.TempDir(), "local-settings.json")),
		Account:         func() (localsettings.AccountPrefs, bool) { return nil, false },
		ImportProviders: func(context.Context) (map[string]string, error) { return nil, providers.ErrNotLoggedIn }}
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	handler := func(remote bool) http.Handler {
		return Handler(info, Services{Account: acct, LocalSettings: local, Remote: remote})
	}
	call := func(h http.Handler, method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	const prefs = "/v1/account/server/agent-prefs"
	here := auth.Local(handler(false))

	for _, tc := range []struct {
		name, method, path, body string
		in                       bool
		code                     int
		has                      string
	}{
		{"kept, nothing yet", "GET", "/v1/local-settings", "", false, 200, `{"providers":[],"agents":[]}`},
		{"import without a login", "POST", "/v1/local-settings/import", "", false, 409, "还没有登录"},
		{"prefs without a login", "GET", prefs, "", false, 200, `{"prefs":[]}`},
		{"save them", "PUT", prefs + "/claude-code", `{"default_model":"opus"}`, false, 200, `"revision":1`},
		{"no such agent", "PUT", prefs + "/codex", `{}`, false, 400, "不认识的 Agent"},
		{"not JSON", "PUT", prefs + "/claude-code", `{`, false, 400, "请求格式不对"},
		{"prefs once logged in", "GET", prefs, "", true, 200, `"forwarded":"GET agent-prefs"`},
		{"save once logged in", "PUT", prefs + "/claude-code", `{}`, true, 200, `"forwarded":"PUT agent-prefs/claude-code"`},
		{"what was kept is still here", "GET", "/v1/local-settings", "", true, 200, `"agents":["claude-code"]`},
	} {
		acct.in = tc.in
		if code, body := call(here, tc.method, tc.path, tc.body); code != tc.code || !strings.Contains(body, tc.has) {
			t.Errorf("%s: %d %s", tc.name, code, body)
		}
	}

	// Not even the account's own devices reach it.
	owner := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), auth.Principal{UserID: "u1", Owner: true, Device: "dev_b"})))
		})
	}
	far := owner(handler(true))
	for _, req := range [][2]string{{"GET", "/v1/local-settings"}, {"POST", "/v1/local-settings/import"}, {"GET", prefs}} {
		if code, body := call(far, req[0], req[1], ""); code != http.StatusNotFound {
			t.Errorf("remote %v: %d %s", req, code, body)
		}
	}
}
