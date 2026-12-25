package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/tailnet"
	"rift/internal/token"
)

var routes = []struct{ method, path string }{
	{http.MethodGet, "/v1/info"},
	{http.MethodGet, "/v1/devices"},
	{http.MethodPost, "/v1/login"},
	{http.MethodGet, "/v1/account/server/devices"},
	{http.MethodGet, "/v1/devices/d_B/v1/info"},
	{http.MethodPost, "/v1/sessions"},
	{http.MethodGet, "/v1/tasks"},
	{http.MethodPost, "/v1/tasks"},
	{http.MethodGet, "/v1/tasks/t_1/events"},
	{http.MethodPost, "/v1/tasks/t_1/messages"},
	{http.MethodPost, "/v1/attachments"},
	{http.MethodPost, "/v1/tasks/t_1/attachments"},
	{http.MethodGet, "/v1/tasks/t_1/attachments/a_1"},
	{http.MethodPut, "/v1/tasks/t_1/queue/q_1"},
	{http.MethodDelete, "/v1/tasks/t_1/queue/q_1"},
	{http.MethodPost, "/v1/tasks/t_1/queue/q_1/steer"},
	{http.MethodPost, "/v1/tasks/t_1/queue/resume"},
	{http.MethodGet, "/v1/tasks/t_1/files"},
	{http.MethodGet, "/v1/tasks/t_1/files/content"},
	{http.MethodGet, "/v1/tasks/search"},
	{http.MethodPost, "/v1/tasks/t_1/archive"},
	{http.MethodPost, "/v1/tasks/t_1/unarchive"},
	{http.MethodPost, "/v1/tasks/archive"},
	{http.MethodGet, "/v1/commands"},
	{http.MethodPost, "/v1/agent/images"},
	{http.MethodPost, "/v1/tasks/t_1/permissions/perm_1"},
	{http.MethodPost, "/v1/tasks/t_1/interrupt"},
	{http.MethodPost, "/v1/tasks/t_1/steps/toolu_1/stop"},
	{http.MethodPost, "/v1/tasks/t_1/steps/toolu_1/background"},
	{http.MethodGet, "/v1/tasks/t_1/steps/toolu_1/output"},
	{http.MethodGet, "/v1/tasks/t_1/side-questions"},
	{http.MethodPost, "/v1/tasks/t_1/side-questions"},
	{http.MethodGet, "/v1/tasks/t_1/terminal"},
	{http.MethodPost, "/v1/tasks/t_1/terminal/close"},
	{http.MethodPut, "/v1/tasks/t_1/permission_mode"},
	{http.MethodPost, "/v1/tasks/t_1/plan"},
	{http.MethodPut, "/v1/tasks/t_1/title"},
	{http.MethodPut, "/v1/tasks/t_1/pinned"},
	{http.MethodPut, "/v1/tasks/t_1/seen"},
	{http.MethodDelete, "/v1/tasks/t_1"},
	{http.MethodGet, "/v1/events"},
	{http.MethodGet, "/v1/workdirs"},
	{http.MethodGet, "/v1/projects"},
	{http.MethodPut, "/v1/projects"},
	{http.MethodPost, "/v1/tasks/t_1/init-script/retry"},
	{http.MethodPost, "/v1/workdirs"},
	{http.MethodDelete, "/v1/workdirs"},
	{http.MethodGet, "/v1/not-yet-written"},
}

func makeTLSState(t *testing.T, priv ed25519.PrivateKey) *tls.ConnectionState {
	t.Helper()
	cert, err := peerlink.EphemeralCert(priv, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return &tls.ConnectionState{
		Version:            tls.VersionTLS13,
		HandshakeComplete:  true,
		NegotiatedProtocol: peerlink.ALPN,
		PeerCertificates:   []*x509.Certificate{cert.Leaf},
	}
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
	devAKey, _ := peerlink.GenerateKey()
	devPhoneKey, _ := peerlink.GenerateKey()
	devGoneKey, _ := peerlink.GenerateKey()
	devOtherKey, _ := peerlink.GenerateKey()
	devAPub := devAKey.Public().(ed25519.PublicKey)
	devPhonePub := devPhoneKey.Public().(ed25519.PublicKey)
	devGonePub := devGoneKey.Public().(ed25519.PublicKey)
	devOtherPub := devOtherKey.Public().(ed25519.PublicKey)

	now := time.Unix(1_800_000_000, 0)
	sign := func(k ed25519.PrivateKey, user, dev, node string, peerPub ed25519.PublicKey, exp time.Duration) string {
		return token.Sign(k, token.Claims{
			User: user, Device: dev, Key: token.KeyHash(peerPub), Node: node,
			IssuedAt: now.Unix(), Expires: now.Add(exp).Unix(),
		})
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

	tsA := makeTLSState(t, devAKey)
	tsPhone := makeTLSState(t, devPhoneKey)
	tsGone := makeTLSState(t, devGoneKey)
	tsOther := makeTLSState(t, devOtherKey)

	cases := []struct {
		name, addr, auth string
		tls              *tls.ConnectionState
		source           peerlink.Source
		want             int
		owner            bool
	}{
		// Tailnet path
		{"tsnet owner device", "fake:nA", "Rift " + sign(priv, "u_me", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 200, true},
		{"tsnet owner phone", "fake:nPhone", "Rift " + sign(priv, "u_me", "d_nPhone", "nPhone", devPhonePub, time.Hour), tsPhone, peerlink.SourceTailnet, 200, true},
		{"tsnet shared user", "fake:nA", "Rift " + sign(priv, "u_bob", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 200, false},
		{"tsnet untagged peer", "fake:nNone", "Rift " + sign(priv, "u_me", "d_nNone", "nNone", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"tsnet non-rift tag", "fake:nOther", "Rift " + sign(priv, "u_me", "d_nOther", "nOther", devOtherPub, time.Hour), tsOther, peerlink.SourceTailnet, 403, false},
		{"tsnet node mismatch", "fake:nA", "Rift " + sign(priv, "u_me", "d_nA", "nPhone", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},

		// Relay path (no WhoIs required, node optional)
		{"relay owner device", "relay:d_nA", "Rift " + sign(priv, "u_me", "d_nA", "", devAPub, time.Hour), tsA, peerlink.SourceRelay, 200, true},
		{"relay shared user", "relay:d_nA", "Rift " + sign(priv, "u_bob", "d_nA", "", devAPub, time.Hour), tsA, peerlink.SourceRelay, 200, false},
		{"relay removed device", "relay:d_nGone", "Rift " + sign(priv, "u_me", "d_nGone", "", devGonePub, time.Hour), tsGone, peerlink.SourceRelay, 403, false},
		{"relay disabled user", "relay:d_nA", "Rift " + sign(priv, "u_off", "d_nA", "", devAPub, time.Hour), tsA, peerlink.SourceRelay, 403, false},
		{"relay stolen token on another key", "relay:d_nA", "Rift " + sign(priv, "u_me", "d_nPhone", "", devPhonePub, time.Hour), tsA, peerlink.SourceRelay, 403, false},

		// Common rejections on both paths
		{"no TLS", "relay:d_nA", "Rift " + sign(priv, "u_me", "d_nA", "", devAPub, time.Hour), nil, peerlink.SourceRelay, 403, false},
		{"share without workdirs", "fake:nA", "Rift " + sign(priv, "u_empty", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"removed device", "fake:nGone", "Rift " + sign(priv, "u_me", "d_nGone", "nGone", devGonePub, time.Hour), tsGone, peerlink.SourceTailnet, 403, false},
		{"no token", "fake:nA", "", tsA, peerlink.SourceTailnet, 403, false},
		{"bearer scheme", "fake:nA", "Bearer " + sign(priv, "u_me", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"expired", "fake:nA", "Rift " + sign(priv, "u_me", "d_nA", "nA", devAPub, -time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"forged signature", "fake:nA", "Rift " + sign(otherPriv, "u_me", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"token key mismatch", "fake:nA", "Rift " + sign(priv, "u_me", "d_nPhone", "nA", devPhonePub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"not the owner", "fake:nA", "Rift " + sign(priv, "u_someone", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
		{"unknown address on tsnet", "127.0.0.1:5", "Rift " + sign(priv, "u_me", "d_nA", "nA", devAPub, time.Hour), tsA, peerlink.SourceTailnet, 403, false},
	}

	var deniedBody string
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got = Principal{}
			req := httptest.NewRequest(http.MethodGet, "/v1/info", nil)
			req.RemoteAddr = c.addr
			req.TLS = c.tls
			req = req.WithContext(peerlink.WithSource(req.Context(), c.source))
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

func TestRelayWorksWithoutWhoIs(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	devKey, _ := peerlink.GenerateKey()
	devPub := devKey.Public().(ed25519.PublicKey)
	now := time.Unix(1_800_000_000, 0)
	tok := token.Sign(priv, token.Claims{User: "u_me", Device: "d_1", Key: token.KeyHash(devPub), IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()})

	var got Principal
	h := Remote(RemoteConfig{
		WhoIs: nil,
		Trust: func() (Trust, bool) { return Trust{Pubkey: pub, Owner: "u_me"}, true },
		Now:   func() time.Time { return now },
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = From(r.Context()) }))

	req := httptest.NewRequest(http.MethodGet, "/v1/info", nil)
	req.TLS = makeTLSState(t, devKey)
	req = req.WithContext(peerlink.WithSource(req.Context(), peerlink.SourceRelay))
	req.Header.Set("Authorization", "Rift "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !got.Owner || got.Device != "d_1" {
		t.Fatalf("status=%d principal=%+v", rec.Code, got)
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

func TestRemoteDelegation(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	execKey, _ := peerlink.GenerateKey()
	thiefKey, _ := peerlink.GenerateKey()
	execPub := execKey.Public().(ed25519.PublicKey)
	thiefPub := thiefKey.Public().(ed25519.PublicKey)
	now := time.Unix(1_800_000_000, 0)
	snapshotAt := now.Add(-time.Minute).UnixMilli()
	// Execution device E belongs to u_x, who has no access to this device (G) at all.
	idTok := func(dev string, devPub ed25519.PublicKey) string {
		return token.Sign(priv, token.Claims{User: "u_x", Device: dev, Key: token.KeyHash(devPub), IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()})
	}
	dlg := func(k ed25519.PrivateKey, user, exec string, execPub ed25519.PublicKey, agent string, iat time.Time, ttl time.Duration) string {
		return token.SignDelegation(k, token.Delegation{User: user, Exec: exec, ExecKey: token.KeyHash(execPub), Agent: agent, IssuedAt: iat.Unix(), Expires: iat.Add(ttl).Unix(), IssuedAtMS: iat.UnixMilli()})
	}
	trust := Trust{Pubkey: pub, Owner: "u_y", Self: "d_G",
		Shares:  map[string]Share{"u_bob": {Name: "Bob", Workdirs: []string{"/home/y/Rift/bob"}}, "u_off": {Name: "Off", Workdirs: []string{"/x"}}},
		Removed: map[string]bool{}, Disabled: map[string]bool{"u_off": true},
		Delegations: map[string]bool{DelegationKey("u_y", "d_E"): true, DelegationKey("u_off", "d_E"): true},
		IssuedAtMS:  snapshotAt}
	var got Principal
	h := Remote(RemoteConfig{Trust: func() (Trust, bool) { return trust, true }, Now: func() time.Time { return now }},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got, _ = From(r.Context()) }))

	// old was issued before the snapshot, so only the snapshot's list can admit it; fresh came after it.
	old, fresh := now.Add(-2*time.Minute), now
	cases := []struct {
		name          string
		method, path  string
		id, delegated string
		tls           ed25519.PrivateKey
		want          int
		user          string
		owner         bool
	}{
		{"owner delegates, listed", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_y", "d_E", execPub, "d_G", old, 5*time.Minute), execKey, 200, "u_y", true},
		{"shared user, issued after snapshot", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_bob", "d_E", execPub, "d_G", fresh, 5*time.Minute), execKey, 200, "u_bob", false},
		{"revoked: unlisted in a newer snapshot", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_bob", "d_E", execPub, "d_G", old, 5*time.Minute), execKey, 403, "", false},
		{"user who may not use this device", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_carol", "d_E", execPub, "d_G", fresh, 5*time.Minute), execKey, 403, "", false},
		{"other API with delegation", "GET", "/v1/tasks", idTok("d_E", execPub), dlg(priv, "u_y", "d_E", execPub, "d_G", fresh, 5*time.Minute), execKey, 403, "", false},
		{"expired", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_y", "d_E", execPub, "d_G", now.Add(-10*time.Minute), 5*time.Minute), execKey, 403, "", false},
		{"replayed by another device", "POST", DelegationPath, idTok("d_T", thiefPub), dlg(priv, "u_y", "d_E", execPub, "d_G", fresh, 5*time.Minute), thiefKey, 403, "", false},
		{"replayed with exec id but other key", "POST", DelegationPath, idTok("d_E", thiefPub), dlg(priv, "u_y", "d_E", execPub, "d_G", fresh, 5*time.Minute), thiefKey, 403, "", false},
		{"exec id differs from caller", "POST", DelegationPath, idTok("d_Z", execPub), dlg(priv, "u_y", "d_E", execPub, "d_G", fresh, 5*time.Minute), execKey, 403, "", false},
		{"for another agent device", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_y", "d_E", execPub, "d_G2", fresh, 5*time.Minute), execKey, 403, "", false},
		{"disabled user", "POST", DelegationPath, idTok("d_E", execPub), dlg(priv, "u_off", "d_E", execPub, "d_G", fresh, 5*time.Minute), execKey, 403, "", false},
		{"forged", "POST", DelegationPath, idTok("d_E", execPub), dlg(otherPriv, "u_y", "d_E", execPub, "d_G", fresh, 5*time.Minute), execKey, 403, "", false},
		{"identity token as delegation", "POST", DelegationPath, idTok("d_E", execPub), idTok("d_E", execPub), execKey, 403, "", false},
		{"no delegation, no access", "POST", DelegationPath, idTok("d_E", execPub), "", execKey, 403, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got = Principal{}
			req := httptest.NewRequest(c.method, c.path, nil)
			req.TLS = makeTLSState(t, c.tls)
			req = req.WithContext(peerlink.WithSource(req.Context(), peerlink.SourceRelay))
			req.Header.Set("Authorization", "Rift "+c.id)
			if c.delegated != "" {
				req.Header.Set(DelegationHeader, c.delegated)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("status = %d, want %d", rec.Code, c.want)
			}
			if c.want == 200 && (got.UserID != c.user || got.Owner != c.owner || !got.Delegated || got.Device != "d_E") {
				t.Fatalf("principal = %+v", got)
			}
		})
	}
}
