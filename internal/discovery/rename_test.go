package discovery

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"

	"rift/internal/devices"
	"rift/internal/peerlink"
	"rift/internal/protocol"
)

// What rift-server calls a device wins over what it calls itself, online or not;
// this device's own name there is kept for /v1/info (decision 0109).
func TestRefreshTakesNamesFromTheServer(t *testing.T) {
	pB := riftd(t, protocol.Info{Name: "host-192.local", Protocol: protocol.Version}, 200)
	cliKey, _ := peerlink.GenerateKey()
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key: cliKey,
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", pB.addr)
		},
	})
	srv := &fakeServer{list: []protocol.AccessibleDevice{
		{DeviceID: "d_self", Name: "我的 Mac", Mine: true},
		{DeviceID: "d_box", Name: "box", Mine: true, Pubkey: pB.pub, RelayOnline: true, Protocol: protocol.Version},
	}}
	dir := devices.NewDirectory(nil)
	d := &Discoverer{
		SelfDeviceID:       "d_self",
		ServerCapabilities: func() (bool, bool) { return false, false },
		Server:             srv,
		Dialer:             dialer,
		Dir:                dir,
		Client:             &http.Client{Transport: dialer.Transport(func(context.Context) (string, error) { return "tok", nil })},
	}
	ctx := context.Background()
	d.Refresh(ctx)
	if box, _ := dir.Get("d_box"); !box.Online || box.Info.Name != "box" {
		t.Fatalf("online device under its hostname = %+v", box)
	}
	if dir.SelfName() != "我的 Mac" {
		t.Fatalf("self name = %q", dir.SelfName())
	}

	// Renamed on the server while it is offline here: the list shows the new name without a handshake.
	srv.list[1].RelayOnline = false
	srv.list[1].Name = "家里的 4090"
	d.Refresh(ctx)
	if box, _ := dir.Get("d_box"); box.Online || box.Info.Name != "家里的 4090" {
		t.Fatalf("offline device after a rename = %+v", box)
	}

	// Back online: still the server's name, not the hostname it reports.
	srv.list[1].RelayOnline = true
	d.Refresh(ctx)
	if box, _ := dir.Get("d_box"); !box.Online || box.Info.Name != "家里的 4090" {
		t.Fatalf("online device after a rename = %+v", box)
	}

	// A server outage keeps the last list, so both names stand.
	srv.err = errors.New("down")
	d.Refresh(ctx)
	if box, _ := dir.Get("d_box"); box.Info.Name != "家里的 4090" || dir.SelfName() != "我的 Mac" {
		t.Fatalf("names during an outage = %+v %q", box, dir.SelfName())
	}

	// No longer on the server's list: /v1/info falls back to --name.
	srv.err = nil
	srv.list = srv.list[1:]
	d.Refresh(ctx)
	if dir.SelfName() != "" {
		t.Fatalf("self name after leaving the list = %q", dir.SelfName())
	}
}
