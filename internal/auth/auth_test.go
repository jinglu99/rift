package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/tailnet"
	"rift/internal/token"
)

var routes = []struct{ method, path string }{
	{http.MethodGet, "/v1/info"},
	{http.MethodGet, "/v1/devices"},
	{http.MethodPost, "/v1/login"},
	{http.MethodGet, "/v1/account/server/devices"},
	{http.MethodGet, "/v1/devices/nB/v1/info"},
	{http.MethodPost, "/v1/sessions"},
	{http.MethodGet, "/v1/tasks"},
	{http.MethodPost, "/v1/tasks"},
	{http.MethodGet, "/v1/tasks/t_1/events"},
	{http.MethodPost, "/v1/tasks/t_1/messages"},
	{http.MethodPost, "/v1/tasks/t_1/permissions/perm_1"},
	{http.MethodPost, "/v1/tasks/t_1/interrupt"},
	{http.MethodPost, "/v1/tasks/t_1/steps/toolu_1/stop"},
	{http.MethodPost, "/v1/tasks/t_1/steps/toolu_1/background"},
	{http.MethodGet, "/v1/tasks/t_1/steps/toolu_1/output"},
	{http.MethodGet, "/v1/tasks/t_1/side-questions"},
	{http.MethodPost, "/v1/tasks/t_1/side-questions"},
	{http.MethodGet, "/v1/tasks/t_1/terminal"},
	{http.MethodPost, "/v1/tasks/t_1/terminal/close"},
	{http.MethodGet, "/v1/devices/nB/v1/tasks/t_1/terminal"},
	{http.MethodPut, "/v1/tasks/t_1/permission_mode"},
	{http.MethodPost, "/v1/tasks/t_1/plan"},
	{http.MethodPut, "/v1/tasks/t_1/title"},
	{http.MethodPut, "/v1/devices/nB/v1/tasks/t_1/title"},
	{http.MethodGet, "/v1/events"},
	{http.MethodGet, "/v1/workdirs"},
	{http.MethodGet, "/v1/projects"},
	{http.MethodPut, "/v1/projects"},
	{http.MethodPost, "/v1/tasks/t_1/init-script/retry"},
	{http.MethodPost, "/v1/workdirs"},
	{http.MethodDelete, "/v1/workdirs"},
	{http.MethodGet, "/v1/not-yet-written"},
}

func TestRemoteDeniesWithoutTrust(t *testing.T) {
	reached := false
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })
	for _, h := range []http.Handler{
		Remote(RemoteConfig{}, inner),
		Remote(RemoteConfig{
			WhoIs: func(context.Context, string) (tailnet.Peer, error) {
				return tailnet.Peer{NodeID: "nA", Tags: []string{protocol.TagDevice}}, nil
			},
			Trust: func() (Trust, bool) { return Trust{}, false },
		}, inner),
	} {
		for _, tc := range routes {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != http.StatusForbidden || reached {
				t.Fatalf("%s %s: status = %d reached = %v", tc.method, tc.path, rec.Code, reached)
			}
		}
	}
}

func TestRemoteChecks(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_800_000_000, 0)
	sign := func(k ed25519.PrivateKey, user, dev string, exp time.Duration) string {
		return token.Sign(k, token.Claims{User: user, Device: "d_" + dev, Node: dev, IssuedAt: now.Unix(), Expires: now.Add(exp).Unix()})
	}
	peers := map[string]tailnet.Peer{
		"fake:nA":     {NodeID: "nA", Tags: []string{protocol.TagDevice}},
		"fake:nPhone": {NodeID: "nPhone", Tags: []string{protocol.TagClient}},
		"fake:nOther": {NodeID: "nOther", Tags: []string{"tag:ci"}},
		"fake:nNone":  {NodeID: "nNone"},
		"fake:nGone":  {NodeID: "nGone", Tags: []string{protocol.TagDevice}},
	}
	cfg := RemoteConfig{
		WhoIs: func(_ context.Context, addr string) (tailnet.Peer, error) {
			p, ok := peers[addr]
			if !ok {
				return tailnet.Peer{}, errors.New("unknown")
			}
			return p, nil
		},
		Trust: func() (Trust, bool) {
			return Trust{Pubkey: pub, Owner: "u_me",
				Shares:   map[string]Share{"u_bob": {Name: "Bob", Workdirs: []string{"/home/me/Rift/bob"}}, "u_empty": {Name: "E"}, "u_off": {Name: "Off", Workdirs: []string{"/x"}}},
				Removed:  map[string]bool{"d_nGone": true},
				Disabled: map[string]bool{"u_off": true}}, true
		},
		Now: func() time.Time { return now },
	}
	var got Principal
	h := Remote(cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = From(r.Context()) }))

	rename := "/v1/tasks/t_1/title"
	stopStep := "/v1/tasks/t_1/steps/toolu_1/stop"
	cases := []struct {
		name, addr, auth string
		want             int
		path             string
		owner            bool
	}{
		{"owner device", "fake:nA", "Rift " + sign(priv, "u_me", "nA", time.Hour), 200, "", true},
		{"owner phone", "fake:nPhone", "Rift " + sign(priv, "u_me", "nPhone", time.Hour), 200, "", true},
		{"shared user", "fake:nA", "Rift " + sign(priv, "u_bob", "nA", time.Hour), 200, "", false},
		{"share without workdirs", "fake:nA", "Rift " + sign(priv, "u_empty", "nA", time.Hour), 403, "", false},
		{"disabled shared user", "fake:nA", "Rift " + sign(priv, "u_off", "nA", time.Hour), 403, "", false},
		{"removed device", "fake:nGone", "Rift " + sign(priv, "u_me", "nGone", time.Hour), 403, "", false},
		{"no token", "fake:nA", "", 403, "", false},
		{"bearer scheme", "fake:nA", "Bearer " + sign(priv, "u_me", "nA", time.Hour), 403, "", false},
		{"expired", "fake:nA", "Rift " + sign(priv, "u_me", "nA", -time.Hour), 403, "", false},
		{"forged signature", "fake:nA", "Rift " + sign(otherPriv, "u_me", "nA", time.Hour), 403, "", false},
		{"token from another device", "fake:nA", "Rift " + sign(priv, "u_me", "nPhone", time.Hour), 403, "", false},
		{"not the owner", "fake:nA", "Rift " + sign(priv, "u_someone", "nA", time.Hour), 403, "", false},
		{"untagged peer", "fake:nNone", "Rift " + sign(priv, "u_me", "nNone", time.Hour), 403, "", false},
		{"non-rift tag", "fake:nOther", "Rift " + sign(priv, "u_me", "nOther", time.Hour), 403, "", false},
		{"unknown address", "127.0.0.1:5", "Rift " + sign(priv, "u_me", "nA", time.Hour), 403, "", false},
		// Renaming follows the same rule as every task route.
		{"owner renames", "fake:nPhone", "Rift " + sign(priv, "u_me", "nPhone", time.Hour), 200, rename, true},
		{"other user renames", "fake:nPhone", "Rift " + sign(priv, "u_someone", "nPhone", time.Hour), 403, rename, false},
		{"anonymous rename", "fake:nPhone", "", 403, rename, false},
		// Stopping or backgrounding one step is gated like interrupting the whole turn.
		{"owner stops a step", "fake:nA", "Rift " + sign(priv, "u_me", "nA", time.Hour), 200, stopStep, true},
		{"other user stops a step", "fake:nA", "Rift " + sign(priv, "u_someone", "nA", time.Hour), 403, stopStep, false},
		{"other user backgrounds a step", "fake:nPhone", "Rift " + sign(priv, "u_someone", "nPhone", time.Hour), 403, "/v1/tasks/t_1/steps/toolu_1/background", false},
		// Reading a step's output and side questions follow the same rule.
		{"owner reads output", "fake:nA", "Rift " + sign(priv, "u_me", "nA", time.Hour), 200, "/v1/tasks/t_1/steps/toolu_1/output", true},
		{"other user reads output", "fake:nA", "Rift " + sign(priv, "u_someone", "nA", time.Hour), 403, "/v1/tasks/t_1/steps/toolu_1/output", false},
		{"owner asks aside", "fake:nPhone", "Rift " + sign(priv, "u_me", "nPhone", time.Hour), 200, "/v1/tasks/t_1/side-questions", true},
		{"other user asks aside", "fake:nPhone", "Rift " + sign(priv, "u_someone", "nPhone", time.Hour), 403, "/v1/tasks/t_1/side-questions", false},
		{"anonymous side questions", "fake:nPhone", "", 403, "/v1/tasks/t_1/side-questions", false},
	}
	var deniedBody string
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got = Principal{}
			method, path := http.MethodGet, "/v1/info"
			if c.path != "" {
				method, path = http.MethodPut, c.path
			}
			req := httptest.NewRequest(method, path, nil)
			req.RemoteAddr = c.addr
			if c.auth != "" {
				req.Header.Set("Authorization", c.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("status = %d, want %d", rec.Code, c.want)
			}
			if c.want == 200 && (got.Owner != c.owner || got.Local || got.Device == "" || got.UserID == "") {
				t.Fatalf("principal = %+v", got)
			}
			if c.want == 200 && !c.owner && (got.Name != "Bob" || len(got.Workdirs) != 1) {
				t.Fatalf("shared principal = %+v", got)
			}
			if c.want == 403 {
				if deniedBody == "" {
					deniedBody = rec.Body.String()
				} else if rec.Body.String() != deniedBody {
					t.Fatalf("denials differ: %q vs %q", rec.Body.String(), deniedBody)
				}
			}
		})
	}
}

func TestLocalIsOwner(t *testing.T) {
	var got Principal
	var ok bool
	h := Local(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, ok = From(r.Context()) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/info", nil))
	if !ok || !got.Local || !got.Owner || got.UserID != "" {
		t.Fatalf("principal = %+v, %v", got, ok)
	}
}

func TestFromWithoutPrincipal(t *testing.T) {
	if _, ok := From(httptest.NewRequest(http.MethodGet, "/", nil).Context()); ok {
		t.Fatal("request without auth middleware must have no principal")
	}
}
