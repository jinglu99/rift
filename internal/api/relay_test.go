package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/protocol"
)

// Only the account's own computers and servers reach each other to relay model requests (decision 0107): not the web
// gateway, which holds no key, not a phone, not a device shared by someone else.
func TestProviderRelayOnlyForOwnComputers(t *testing.T) {
	f := &fakeProviders{}
	dir := devices.NewDirectory(nil)
	add := func(id, kind string, mine bool) {
		dir.Offline(protocol.Info{DeviceID: id, Name: id}, devices.Meta{Kind: kind, Mine: mine}, "")
	}
	add("nA", protocol.KindComputer, true)
	add("nB", protocol.KindServer, true)
	add("nPhone", protocol.KindPhone, true)
	add("nShared", protocol.KindServer, false)
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	h := Handler(info, Services{Remote: true, Providers: f, Joined: fixed(Joined{Devices: dir})})
	call := func(p auth.Principal, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		r = r.WithContext(auth.WithPrincipal(r.Context(), p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	own := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	for _, path := range []string{"/v1/provider-relay/p_1/v1/messages", "/v1/provider-relay/p_1/v1/messages/count_tokens"} {
		if rec := call(own, path); rec.Code != http.StatusNoContent {
			t.Fatalf("own computer %s = %d %s", path, rec.Code, rec.Body)
		}
	}
	if want := []string{"nA p_1 /v1/messages", "nA p_1 /v1/messages/count_tokens"}; strings.Join(f.relayed, "|") != strings.Join(want, "|") {
		t.Fatalf("relayed = %v", f.relayed)
	}
	for name, p := range map[string]auth.Principal{
		"the web gateway":               {UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID},
		"a phone":                       {UserID: "u_me", Owner: true, Device: "nPhone"},
		"a device shared by someone":    {UserID: "u_me", Owner: true, Device: "nShared"},
		"a device not in the directory": {UserID: "u_me", Owner: true, Device: "nElsewhere"},
		"a delegated request":           {UserID: "u_me", Owner: true, Device: "nA", Delegated: true},
		"a shared user":                 {UserID: "u_amy", Device: "nAmy"},
	} {
		if rec := call(p, "/v1/provider-relay/p_1/v1/messages"); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if len(f.relayed) != 2 {
		t.Fatalf("a refused caller reached the relay: %v", f.relayed)
	}

	// The local socket does not have the route at all.
	rec := httptest.NewRecorder()
	auth.Local(Handler(info, Services{Providers: f})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/provider-relay/p_1/v1/messages", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("local relay = %d %s", rec.Code, rec.Body)
	}
}
