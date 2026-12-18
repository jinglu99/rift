package integration

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"

	"rift/internal/protocol"
)

// hasInterfaceIPv4 says whether this machine has an IPv4 address worth reporting at all.
func hasInterfaceIPv4() bool {
	ifs, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, ifc := range ifs {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && p.Addr().IsGlobalUnicast() && !p.Addr().IsLoopback() {
				return true
			}
		}
	}
	return false
}

// Each riftd reports its own addresses over its socket, and its owner's other device gets the same list (decision 0120).
func TestDevicesReportTheirAddresses(t *testing.T) {
	if !hasInterfaceIPv4() {
		t.Skip("this machine has no IPv4 interface address to report")
	}
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	desk := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk"})
	desk.start()
	login(t, desk, base)
	box := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box"})
	box.start()
	login(t, box, base)

	var deskInfo, boxInfo protocol.Info
	if code := desk.do("GET", "/v1/info", nil, &deskInfo); code != 200 {
		t.Fatalf("desk's info = %d", code)
	}
	if code := box.do("GET", "/v1/info", nil, &boxInfo); code != 200 {
		t.Fatalf("box's info = %d", code)
	}
	for name, info := range map[string]protocol.Info{"desk": deskInfo, "box": boxInfo} {
		if len(info.Addresses) == 0 {
			t.Fatalf("%s reports no address: %+v", name, info)
		}
		// The fake tailnet hands out no address of its own, so everything here is one of this machine's interfaces.
		for _, a := range info.Addresses {
			ip, err := netip.ParseAddr(a.IP)
			if err != nil || a.Kind != protocol.AddressLAN || a.Interface == "" || !ip.Is4() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				t.Fatalf("%s reports %+v (%v)", name, a, err)
			}
		}
	}
	if !slices.Equal(deskInfo.Addresses, boxInfo.Addresses) {
		t.Fatalf("two riftds on one machine report different addresses: %+v and %+v", deskInfo.Addresses, boxInfo.Addresses)
	}

	// What a device says of itself is what its owner's other device gets, both forwarded and in its device list.
	eventually(t, "box gets desk's addresses", func() bool {
		var via protocol.Info
		return box.do("GET", "/v1/devices/"+deskInfo.DeviceID+"/v1/info", nil, &via) == 200 && slices.Equal(via.Addresses, deskInfo.Addresses)
	})
	eventually(t, "desk lists box with its addresses", func() bool {
		var list []protocol.Device
		desk.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, boxInfo.DeviceID)
		return ok && d.Online && slices.Equal(d.Info.Addresses, boxInfo.Addresses)
	})
}
