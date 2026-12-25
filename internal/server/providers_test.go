package server

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// providerRig: admin owns mac and box; mom owns laptop and has box shared with her.
type providerRig struct {
	*rig
	mac, box, phone, laptop protocol.LoginResponse
}

func newProviderRig(t *testing.T) *providerRig {
	t.Helper()
	r := &providerRig{rig: newRig(t)}
	r.mac = r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	r.box = r.device(t, "admin", adminPass, protocol.KindServer, "nBox")
	r.phone = r.device(t, "admin", adminPass, protocol.KindPhone, "nPhone")
	mom := r.invite(t, r.mac.DeviceCredential, "mom", "longenough")
	r.laptop = r.device(t, "mom", "longenough", protocol.KindComputer, "nLaptop")
	if _, err := r.s.PutShare(context.Background(), r.box.DeviceCredential, r.box.DeviceID, protocol.PutShareRequest{UserID: mom.UserID}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *providerRig) cfg() protocol.ProviderConfig {
	return protocol.ProviderConfig{Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
		Models: []protocol.ModelInfo{{ID: "claude-sonnet"}}, HomeDeviceID: r.mac.DeviceID}
}

func wantStatus(t *testing.T, err error, status int) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Status != status {
		t.Fatalf("err = %v, want status %d", err, status)
	}
}

// A device from before Sharing goes by direct_default: it is set for new providers and stays as it was for older ones.
func TestProviderDirectDefaultIsSetOnCreationOnly(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	stored := func() bool {
		t.Helper()
		list, err := r.s.Providers(ctx, r.box.DeviceCredential)
		if err != nil || len(list.Providers) != 1 {
			t.Fatalf("list = %+v %v", list, err)
		}
		return list.Providers[0].DirectDefault
	}
	// An older riftd does not know the field, so it neither asks for it nor sends it back.
	made, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg())
	if err != nil || !made.DirectDefault || !stored() {
		t.Fatalf("created = %+v %v", made, err)
	}
	edit := r.cfg()
	edit.Name, edit.Revision = "新名字", 1
	if got, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", edit); err != nil || !got.DirectDefault || !stored() {
		t.Fatalf("updated = %+v %v", got, err)
	}
	if _, err := r.s.db.Exec(`UPDATE account_providers SET direct_default = 0`); err != nil {
		t.Fatal(err)
	}
	edit.Revision, edit.DirectDefault = 2, true
	if got, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", edit); err != nil || got.DirectDefault || stored() {
		t.Fatalf("a write changed a provider from before: %+v %v", got, err)
	}
}

func TestProviderKeyHeaderIsKeptFromCreation(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	c := r.cfg()
	c.KeyHeader = protocol.KeyHeaderBearer
	if _, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", c); err != nil {
		t.Fatal(err)
	}
	list, err := r.s.Providers(ctx, r.box.DeviceCredential)
	if err != nil || len(list.Providers) != 1 || list.Providers[0].KeyHeader != protocol.KeyHeaderBearer {
		t.Fatalf("list = %+v %v", list, err)
	}
	c.KeyHeader = "cookie"
	_, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_2", c)
	wantStatus(t, err, http.StatusBadRequest)
}

func TestProvidersCreateUpdateDelete(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	got, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg())
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "p_1" || got.Revision != 1 || got.UpdatedAt == "" {
		t.Fatalf("created = %+v", got)
	}
	if _, err := r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", r.cfg()); err == nil {
		t.Fatal("creating an existing id must conflict")
	} else {
		wantStatus(t, err, http.StatusConflict)
	}

	edit := r.cfg()
	edit.Name, edit.Revision, edit.KeyHeader = "新名字", 1, protocol.KeyHeaderAPIKey
	got, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", edit)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 2 || got.Name != "新名字" {
		t.Fatalf("updated = %+v", got)
	}
	// A device that read revision 1 lost the race.
	_, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", edit)
	wantStatus(t, err, http.StatusConflict)

	if _, err := r.s.PutProviderRoute(ctx, r.box.DeviceCredential, protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: r.box.DeviceID, Mode: protocol.RouteOff}); err != nil {
		t.Fatal(err)
	}
	list, err := r.s.Providers(ctx, r.phone.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Providers) != 1 || list.Providers[0].KeyHeader != protocol.KeyHeaderAPIKey || len(list.Routes) != 1 || list.Routes[0].Mode != protocol.RouteOff {
		t.Fatalf("list = %+v", list)
	}

	wantStatus(t, r.s.DeleteProvider(ctx, r.mac.DeviceCredential, "p_1", 1), http.StatusConflict)
	if err := r.s.DeleteProvider(ctx, r.mac.DeviceCredential, "p_1", 2); err != nil {
		t.Fatal(err)
	}
	list, _ = r.s.Providers(ctx, r.mac.DeviceCredential)
	if len(list.Providers) != 0 || len(list.Routes) != 0 {
		t.Fatalf("after delete = %+v", list)
	}
	wantStatus(t, r.s.DeleteProvider(ctx, r.mac.DeviceCredential, "p_1", 3), http.StatusNotFound)
	// A deleted id is not reused: another device may still hold its key.
	_, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg())
	wantStatus(t, err, http.StatusConflict)
}

func TestProvidersRefused(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	cases := []struct {
		name   string
		cred   string
		id     string
		edit   func(*protocol.ProviderConfig)
		status int
	}{
		{"userinfo in url", r.mac.DeviceCredential, "p_a", func(c *protocol.ProviderConfig) { c.BaseURL = "https://u:sk-1@api.example.com" }, 400},
		{"key in query", r.mac.DeviceCredential, "p_a", func(c *protocol.ProviderConfig) { c.BaseURL = "https://api.example.com?api_key=sk-1" }, 400},
		{"bad id", r.mac.DeviceCredential, "../x", func(*protocol.ProviderConfig) {}, 400},
		{"home is a phone", r.mac.DeviceCredential, "p_a", func(c *protocol.ProviderConfig) { c.HomeDeviceID = r.phone.DeviceID }, 404},
		{"home is someone else's", r.mac.DeviceCredential, "p_a", func(c *protocol.ProviderConfig) { c.HomeDeviceID = r.laptop.DeviceID }, 404},
		{"shared device is not mine", r.laptop.DeviceCredential, "p_a", func(c *protocol.ProviderConfig) { c.HomeDeviceID = r.box.DeviceID }, 404},
		{"no credential", "", "p_a", func(*protocol.ProviderConfig) {}, 401},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := r.cfg()
			tc.edit(&c)
			_, err := r.s.PutProvider(ctx, tc.cred, tc.id, c)
			wantStatus(t, err, tc.status)
			if strings.Contains(err.Error(), "sk-1") {
				t.Fatalf("error echoes the key: %v", err)
			}
		})
	}
}

func TestProvidersAreIsolatedPerAccount(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg()); err != nil {
		t.Fatal(err)
	}
	list, err := r.s.Providers(ctx, r.laptop.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Providers) != 0 {
		t.Fatalf("mom sees admin's providers: %+v", list)
	}
	edit := r.cfg()
	edit.Revision, edit.HomeDeviceID = 1, r.laptop.DeviceID
	_, err = r.s.PutProvider(ctx, r.laptop.DeviceCredential, "p_1", edit)
	wantStatus(t, err, http.StatusNotFound)
	wantStatus(t, r.s.DeleteProvider(ctx, r.laptop.DeviceCredential, "p_1", 1), http.StatusNotFound)
	_, err = r.s.PutProviderRoute(ctx, r.laptop.DeviceCredential, protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: r.laptop.DeviceID, Mode: protocol.RouteOff})
	wantStatus(t, err, http.StatusNotFound)
}

func TestProviderRoutes(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg()); err != nil {
		t.Fatal(err)
	}
	route := func(d protocol.ProviderDeviceRoute) error {
		d.ProviderID = "p_1"
		_, err := r.s.PutProviderRoute(ctx, r.mac.DeviceCredential, d)
		return err
	}
	cases := []struct {
		name   string
		route  protocol.ProviderDeviceRoute
		status int
	}{
		{"via own device", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: protocol.RouteVia, ViaDeviceID: r.mac.DeviceID}, 0},
		{"direct", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: protocol.RouteDirect}, 0},
		{"back to default", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID}, 0},
		{"via itself", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: protocol.RouteVia, ViaDeviceID: r.box.DeviceID}, 400},
		{"via nothing", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: protocol.RouteVia}, 400},
		{"via a phone", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: protocol.RouteVia, ViaDeviceID: r.phone.DeviceID}, 404},
		{"via someone else's", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: protocol.RouteVia, ViaDeviceID: r.laptop.DeviceID}, 404},
		{"route for someone else's", protocol.ProviderDeviceRoute{DeviceID: r.laptop.DeviceID, Mode: protocol.RouteOff}, 404},
		{"bad mode", protocol.ProviderDeviceRoute{DeviceID: r.box.DeviceID, Mode: "sometimes"}, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := route(tc.route)
			if tc.status == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantStatus(t, err, tc.status)
		})
	}
	list, _ := r.s.Providers(ctx, r.mac.DeviceCredential)
	if len(list.Routes) != 0 {
		t.Fatalf("clearing the mode must drop the explicit route: %+v", list.Routes)
	}
	_, err := r.s.PutProviderRoute(ctx, r.mac.DeviceCredential, protocol.ProviderDeviceRoute{ProviderID: "p_none", DeviceID: r.box.DeviceID, Mode: protocol.RouteOff})
	wantStatus(t, err, http.StatusNotFound)
}

func TestProvidersHTTPRejectsSecretFields(t *testing.T) {
	r := newProviderRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	put := func(path, body string) int {
		req, _ := http.NewRequest(http.MethodPut, srv.URL+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+r.mac.DeviceCredential)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	base := `{"kind":"api_anthropic","name":"网关","base_url":"https://api.example.com","models":[{"id":"m"}],"home_device_id":"` + r.mac.DeviceID + `","revision":0`
	if st := put("/v1/providers/p_1", base+`,"api_key":"sk-1"}`); st != http.StatusBadRequest {
		t.Fatalf("api_key field = %d, want 400", st)
	}
	if st := put("/v1/providers/p_1", base+`,"headers":{"x-api-key":"sk-1"}}`); st != http.StatusBadRequest {
		t.Fatalf("headers field = %d, want 400", st)
	}
	if st := put("/v1/providers/p_1", base+`}`); st != http.StatusOK {
		t.Fatalf("plain config = %d, want 200", st)
	}
	var stored string
	if err := r.s.db.QueryRow(`SELECT base_url || name || models_json FROM account_providers`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "sk-") {
		t.Fatalf("a key reached the database: %s", stored)
	}
	if st := put("/v1/provider-routes", `{"provider_id":"p_1","device_id":"`+r.box.DeviceID+`","mode":"off","token":"x"}`); st != http.StatusBadRequest {
		t.Fatalf("route with an unknown field = %d, want 400", st)
	}
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/v1/providers/p_1?revision=1", nil)
	req.Header.Set("Authorization", "Bearer "+r.mac.DeviceCredential)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
}

// key_revision only moves forward: a device holding an older key can never make the account forget a newer one (decision 0108).
func TestProviderKeyRevisionNeverGoesBack(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	c := r.cfg()
	c.KeyRevision = 1
	got, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", c)
	if err != nil || got.KeyRevision != 1 || got.KeyCleared {
		t.Fatalf("created = %+v %v", got, err)
	}
	// An edit that leaves the key alone keeps the revision.
	got.Name = "改名"
	if got, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", got); err != nil || got.KeyRevision != 1 || got.KeyCleared {
		t.Fatalf("renamed = %+v %v", got, err)
	}
	// Clearing the key moves on and says so.
	got.KeyRevision, got.KeyCleared = 2, true
	if got, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", got); err != nil || got.KeyRevision != 2 || !got.KeyCleared {
		t.Fatalf("cleared = %+v %v", got, err)
	}
	list, _ := r.s.Providers(ctx, r.phone.DeviceCredential)
	if len(list.Providers) != 1 || list.Providers[0].KeyRevision != 2 || !list.Providers[0].KeyCleared {
		t.Fatalf("listed = %+v", list.Providers)
	}
	stale := got
	// The same revision cannot flip the cleared flag, and an older revision is refused even with a fresh config revision.
	stale.KeyCleared = false
	_, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", stale)
	wantStatus(t, err, http.StatusConflict)
	stale.KeyRevision = 1
	_, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", stale)
	wantStatus(t, err, http.StatusConflict)
	// A new key at the next revision is accepted.
	got.KeyRevision, got.KeyCleared = 3, false
	if got, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", got); err != nil || got.KeyRevision != 3 || got.KeyCleared {
		t.Fatalf("new key = %+v %v", got, err)
	}
}

// A removed home device must not lock the provider: other devices can still edit it, or take it over as home.
func TestProviderOutlivesItsHomeDevice(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	p, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.RemoveDevice(ctx, r.box.DeviceCredential, r.mac.DeviceID); err != nil {
		t.Fatal(err)
	}
	p.Name = "改名"
	if p, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", p); err != nil {
		t.Fatalf("edit after home removed: %v", err)
	}
	p.HomeDeviceID = r.box.DeviceID
	if p, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", p); err != nil || p.HomeDeviceID != r.box.DeviceID {
		t.Fatalf("move home = %+v %v", p, err)
	}
	// Moving home still has to land on one of the account's computers.
	p.HomeDeviceID = r.mac.DeviceID
	_, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", p)
	wantStatus(t, err, http.StatusNotFound)
}

// Who can use a provider is kept over writes that do not mention it, as those of a device from before the choice, and
// single devices are only set where they are chosen one by one (decision 0200).
func TestProviderSharingIsKept(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	c := r.cfg()
	c.Sharing = protocol.SharingShared
	p, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", c)
	if err != nil || p.Sharing != protocol.SharingShared {
		t.Fatalf("created = %+v %v", p, err)
	}
	old := r.cfg()
	old.Name, old.Revision = "改名", p.Revision
	if p, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", old); err != nil || p.Sharing != protocol.SharingShared {
		t.Fatalf("an old device's edit = %+v %v", p, err)
	}
	if list, _ := r.s.Providers(ctx, r.phone.DeviceCredential); list.Providers[0].Sharing != protocol.SharingShared || list.Providers[0].Name != "改名" {
		t.Fatalf("listed = %+v", list.Providers)
	}
	// What is kept is checked with what is new.
	old.Revision, old.BaseURL = p.Revision, "http://127.0.0.1:8080"
	_, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", old)
	wantStatus(t, err, http.StatusBadRequest)
	old.BaseURL, old.Sharing = c.BaseURL, "friends"
	_, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", old)
	wantStatus(t, err, http.StatusBadRequest)

	off := protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: r.box.DeviceID, Mode: protocol.RouteOff}
	_, err = r.s.PutProviderRoute(ctx, r.box.DeviceCredential, off)
	wantStatus(t, err, http.StatusConflict)
	off.Mode = ""
	if _, err := r.s.PutProviderRoute(ctx, r.box.DeviceCredential, off); err != nil {
		t.Fatalf("clearing a route that counts for nothing: %v", err)
	}
}

// Choosing device by device starts from what each device did until then, whichever way that was decided.
func TestProviderCustomStartsFromHowItWas(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		from protocol.Sharing
		// box is how the other computer reached it; old gives it a route from before.
		old, box protocol.RouteMode
	}{
		{protocol.SharingPrivate, "", protocol.RouteOff},
		{protocol.SharingShared, "", protocol.RouteDirect},
		{protocol.SharingRelay, "", protocol.RouteVia},
		{protocol.SharingUnset, "", protocol.RouteDirect},
		{protocol.SharingUnset, protocol.RouteOff, protocol.RouteOff},
	} {
		t.Run(cmp.Or(string(tc.from), "before")+string(tc.old), func(t *testing.T) {
			r := newProviderRig(t)
			c := r.cfg()
			c.Sharing = tc.from
			p, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", c)
			if err != nil {
				t.Fatal(err)
			}
			if tc.old != "" {
				if _, err := r.s.PutProviderRoute(ctx, r.mac.DeviceCredential, protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: r.box.DeviceID, Mode: tc.old}); err != nil {
					t.Fatal(err)
				}
			}
			p.Sharing = protocol.SharingCustom
			// A write that loses the race leaves the routes alone.
			lost := p
			lost.Revision = 7
			_, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", lost)
			wantStatus(t, err, http.StatusConflict)
			before, _ := r.s.Providers(ctx, r.mac.DeviceCredential)
			if want := len(string(tc.old)) > 0; (len(before.Routes) != 0) != want {
				t.Fatalf("routes after a lost write = %+v", before.Routes)
			}
			if p, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", p); err != nil {
				t.Fatal(err)
			}
			list, _ := r.s.Providers(ctx, r.mac.DeviceCredential)
			got := map[string]protocol.ProviderDeviceRoute{}
			for _, x := range list.Routes {
				got[x.DeviceID] = x
			}
			via := ""
			if tc.box == protocol.RouteVia {
				via = r.mac.DeviceID
			}
			if len(got) != 2 || got[r.mac.DeviceID].Mode != protocol.RouteDirect || got[r.box.DeviceID].Mode != tc.box || got[r.box.DeviceID].ViaDeviceID != via {
				t.Fatalf("routes = %+v", list.Routes)
			}
			// From here on they are the user's to change; saving again does not start over.
			if _, err := r.s.PutProviderRoute(ctx, r.mac.DeviceCredential, protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: r.mac.DeviceID, Mode: protocol.RouteOff}); err != nil {
				t.Fatal(err)
			}
			if _, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", p); err != nil {
				t.Fatal(err)
			}
			list, _ = r.s.Providers(ctx, r.mac.DeviceCredential)
			for _, x := range list.Routes {
				if x.DeviceID == r.mac.DeviceID && x.Mode != protocol.RouteOff {
					t.Fatalf("saving again reset the routes: %+v", list.Routes)
				}
			}
		})
	}
}

// The protocols a provider speaks are kept over writes that do not mention them, as those of an older device (decision 0212).
func TestProviderProtocolsAreKept(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	c := r.cfg()
	c.Protocols = []protocol.ModelProtocol{protocol.ProtocolAnthropic, protocol.ProtocolResponses}
	p, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", c)
	if err != nil || len(p.Protocols) != 2 {
		t.Fatalf("created = %+v %v", p, err)
	}
	old := r.cfg()
	old.Name, old.Revision = "改名", p.Revision
	if p, err = r.s.PutProvider(ctx, r.box.DeviceCredential, "p_1", old); err != nil || len(p.Protocols) != 2 {
		t.Fatalf("an old device's edit = %+v %v", p, err)
	}
	if list, _ := r.s.Providers(ctx, r.mac.DeviceCredential); len(list.Providers[0].Protocols) != 2 || list.Providers[0].Name != "改名" {
		t.Fatalf("listed = %+v", list.Providers)
	}
	p.Protocols = []protocol.ModelProtocol{protocol.ProtocolAnthropic}
	if p, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", p); err != nil || len(p.Protocols) != 1 {
		t.Fatalf("taken back = %+v %v", p, err)
	}
	for _, bad := range [][]protocol.ModelProtocol{{"openai_chat"}, {protocol.ProtocolAnthropic, protocol.ProtocolAnthropic}} {
		p.Protocols = bad
		_, err = r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", p)
		wantStatus(t, err, http.StatusBadRequest)
	}
	// One that never said speaks Messages only, and is listed as before.
	if _, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_2", r.cfg()); err != nil {
		t.Fatal(err)
	}
	list, _ := r.s.Providers(ctx, r.mac.DeviceCredential)
	for _, q := range list.Providers {
		if q.ID == "p_2" && q.Protocols != nil {
			t.Fatalf("p_2 = %+v", q)
		}
	}
}
