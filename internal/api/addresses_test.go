package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"rift/internal/auth"
	"rift/internal/protocol"
)

// Where a device sits on its own network is its owner's to hand out: someone the device is shared with gets only its
// tailnet address (decision 0120).
func TestInfoHidesNetworkAddressesFromSharedUsers(t *testing.T) {
	all := []protocol.DeviceAddress{
		{Kind: protocol.AddressTailnet, IP: "100.84.231.14"},
		{Kind: protocol.AddressLAN, IP: "192.168.0.6", Interface: "ens18"},
		{Kind: protocol.AddressLAN, IP: "172.17.0.1", Interface: "docker0"},
	}
	// The same slice every time, so a reply that cut it down in place would show in the next reply.
	h := Handler(func(*http.Request) protocol.Info {
		return protocol.Info{Name: "astra", Protocol: protocol.Version, Addresses: all}
	}, Services{})
	cases := []struct {
		name string
		p    *auth.Principal
		want []protocol.DeviceAddress
	}{
		{"someone the device is shared with", &auth.Principal{UserID: "u_amy", Device: "d_amy", Workdirs: []string{"/srv/amy"}}, all[:1]},
		{"the device itself, over its local socket", nil, all},
		{"its owner's other device", &auth.Principal{UserID: "u_me", Owner: true, Device: "d_desk"}, all},
		{"the web, which acts for the owner (decision 0076)", &auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}, all},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/info", nil)
			if c.p != nil {
				req = req.WithContext(auth.WithPrincipal(req.Context(), *c.p))
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var got protocol.Info
			if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&got) != nil {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
			}
			if !slices.Equal(got.Addresses, c.want) {
				t.Fatalf("addresses = %+v, want %+v", got.Addresses, c.want)
			}
		})
	}
}

// A device with no address leaves the field out altogether, whoever asks.
func TestInfoWithoutAddresses(t *testing.T) {
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{Name: "old"} }, Services{})
	for _, p := range []*auth.Principal{nil, {UserID: "u_amy", Workdirs: []string{"/srv/amy"}}} {
		req := httptest.NewRequest(http.MethodGet, "/v1/info", nil)
		if p != nil {
			req = req.WithContext(auth.WithPrincipal(req.Context(), *p))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"addresses"`)) {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
		}
	}
}
