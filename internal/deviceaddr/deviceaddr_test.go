package deviceaddr

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"rift/internal/protocol"
)

func must(s string) netip.Addr { return netip.MustParseAddr(s) }

func lan(ip, ifName string) protocol.DeviceAddress {
	return protocol.DeviceAddress{Kind: protocol.AddressLAN, IP: ip, Interface: ifName}
}

func TestFromInterfaces(t *testing.T) {
	cases := []struct {
		name    string
		tailnet []netip.Addr
		ifaces  []Interface
		want    []protocol.DeviceAddress
	}{
		{
			name:    "tailnet first, IPv4 before IPv6, then interfaces in index order",
			tailnet: []netip.Addr{must("fd7a:115c:a1e0::1"), must("100.84.231.14")},
			ifaces: []Interface{
				{Name: "ens18", Index: 4, Addrs: []netip.Addr{must("192.168.0.6")}},
				{Name: "docker0", Index: 5, Addrs: []netip.Addr{must("172.17.0.1")}},
				{Name: "lo", Index: 1, Addrs: []netip.Addr{must("127.0.0.1"), must("::1")}},
			},
			want: []protocol.DeviceAddress{
				{Kind: protocol.AddressTailnet, IP: "100.84.231.14"},
				{Kind: protocol.AddressTailnet, IP: "fd7a:115c:a1e0::1"},
				lan("192.168.0.6", "ens18"),
				lan("172.17.0.1", "docker0"),
			},
		},
		{
			name: "interfaces are listed by index whatever order they come in",
			ifaces: []Interface{
				{Name: "br-1", Index: 7, Addrs: []netip.Addr{must("172.18.0.1")}},
				{Name: "en0", Index: 6, Addrs: []netip.Addr{must("192.168.2.23")}},
			},
			want: []protocol.DeviceAddress{lan("192.168.2.23", "en0"), lan("172.18.0.1", "br-1")},
		},
		{
			name: "the loopback interface is left out, whatever address was put on it",
			ifaces: []Interface{
				{Name: "lo0", Index: 1, Loopback: true, Addrs: []netip.Addr{must("127.0.0.1"), must("172.30.226.84")}},
				{Name: "en0", Index: 6, Addrs: []netip.Addr{must("192.168.2.23")}},
			},
			want: []protocol.DeviceAddress{lan("192.168.2.23", "en0")},
		},
		{
			name: "loopback, link-local, benchmark, multicast, unspecified and IPv6 interface addresses are left out",
			tailnet: []netip.Addr{
				must("fd7a:115c:a1e0::1"), must("127.0.0.1"), must("fe80::1"), must("100.84.231.14"), must("100.84.231.14"),
			},
			ifaces: []Interface{
				{Name: "lo", Index: 1, Addrs: []netip.Addr{must("127.0.0.1"), must("::1"), must("0.0.0.0"), must("255.255.255.255")}},
				{Name: "ens18", Index: 2, Addrs: []netip.Addr{
					must("169.254.10.1"), must("fe80::1%ens18"), must("198.18.0.1"), must("198.19.255.254"), must("224.0.0.1"),
					must("2001:db8::1"), must("198.20.0.1"), must("192.168.0.6"),
				}},
			},
			want: []protocol.DeviceAddress{
				{Kind: protocol.AddressTailnet, IP: "100.84.231.14"},
				{Kind: protocol.AddressTailnet, IP: "fd7a:115c:a1e0::1"},
				lan("198.20.0.1", "ens18"),
				lan("192.168.0.6", "ens18"),
			},
		},
		{
			name:    "an interface address that is one of this device's own tailnet addresses is left out once",
			tailnet: []netip.Addr{must("100.84.231.14"), must("fd7a:115c:a1e0::6f12:a1c4")},
			ifaces: []Interface{
				{Name: "utun8", Index: 9, Addrs: []netip.Addr{must("100.84.231.14"), must("fd7a:115c:a1e0::6f12:a1c4"), must("100.100.100.100")}},
				{Name: "en0", Index: 5, Addrs: []netip.Addr{must("100.84.231.14"), must("192.168.2.23")}},
			},
			want: []protocol.DeviceAddress{
				{Kind: protocol.AddressTailnet, IP: "100.84.231.14"},
				{Kind: protocol.AddressTailnet, IP: "fd7a:115c:a1e0::6f12:a1c4"},
				lan("192.168.2.23", "en0"),
				lan("100.100.100.100", "utun8"),
			},
		},
		{
			name: "an IPv4-mapped address counts as its IPv4 address",
			ifaces: []Interface{
				{Name: "en0", Index: 3, Addrs: []netip.Addr{must("::ffff:10.7.7.5")}},
			},
			want: []protocol.DeviceAddress{lan("10.7.7.5", "en0")},
		},
		{
			name:    "at most six interface addresses, the first ones by index",
			tailnet: []netip.Addr{must("100.84.231.14")},
			ifaces: []Interface{
				{Name: "a", Index: 1, Addrs: []netip.Addr{must("10.0.0.1"), must("10.0.0.2"), must("10.0.0.3")}},
				{Name: "b", Index: 2, Addrs: []netip.Addr{must("10.0.1.1"), must("10.0.1.2"), must("10.0.1.3"), must("10.0.1.4")}},
				{Name: "c", Index: 3, Addrs: []netip.Addr{must("10.0.2.1")}},
			},
			want: []protocol.DeviceAddress{
				{Kind: protocol.AddressTailnet, IP: "100.84.231.14"},
				lan("10.0.0.1", "a"), lan("10.0.0.2", "a"), lan("10.0.0.3", "a"),
				lan("10.0.1.1", "b"), lan("10.0.1.2", "b"), lan("10.0.1.3", "b"),
			},
		},
		{
			name:   "nothing to report",
			ifaces: []Interface{{Name: "lo", Index: 1, Addrs: []netip.Addr{must("127.0.0.1")}}},
		},
		{
			name:    "an address that does not parse is skipped",
			tailnet: []netip.Addr{must("100.84.231.14"), {}},
			ifaces: []Interface{
				{Name: "en0", Index: 3, Addrs: []netip.Addr{{}, must("10.7.7.5")}},
			},
			want: []protocol.DeviceAddress{{Kind: protocol.AddressTailnet, IP: "100.84.231.14"}, lan("10.7.7.5", "en0")},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FromInterfaces(c.tailnet, c.ifaces)
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			if c.want == nil && got != nil {
				t.Fatalf("got %#v, want nil", got)
			}
		})
	}
}

func TestFromInterfacesKeepsItsInputs(t *testing.T) {
	tailnet := []netip.Addr{must("fd7a:115c:a1e0::1"), must("100.84.231.14")}
	ifaces := []Interface{
		{Name: "b", Index: 9, Addrs: []netip.Addr{must("10.0.1.1")}},
		{Name: "a", Index: 2, Addrs: []netip.Addr{must("10.0.0.1")}},
	}
	FromInterfaces(tailnet, ifaces)
	if tailnet[0] != must("fd7a:115c:a1e0::1") || ifaces[0].Name != "b" {
		t.Fatalf("inputs were reordered: %v %v", tailnet, ifaces)
	}
}

func TestTailnet(t *testing.T) {
	all := []protocol.DeviceAddress{
		{Kind: protocol.AddressTailnet, IP: "100.84.231.14"},
		lan("192.168.0.6", "ens18"),
		{Kind: protocol.AddressTailnet, IP: "fd7a:115c:a1e0::1"},
	}
	got := Tailnet(all)
	want := []protocol.DeviceAddress{{Kind: protocol.AddressTailnet, IP: "100.84.231.14"}, {Kind: protocol.AddressTailnet, IP: "fd7a:115c:a1e0::1"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// The answer is the caller's to change: what it was cut from stays as it was.
	got[0].IP = "changed"
	if all[0].IP != "100.84.231.14" {
		t.Fatalf("the original was changed: %+v", all)
	}
	if l := Tailnet([]protocol.DeviceAddress{lan("10.0.0.1", "en0")}); len(l) != 0 {
		t.Fatalf("only interface addresses: got %+v", l)
	}
}

func TestLocalReportsRealAddresses(t *testing.T) {
	loopback := map[string]bool{}
	for _, ifc := range ifaces(t) {
		loopback[ifc.Name] = ifc.Flags&net.FlagLoopback != 0
	}
	got := Local([]netip.Addr{must("100.84.231.14")})
	for i, a := range got {
		ip, err := netip.ParseAddr(a.IP)
		switch {
		case err != nil:
			t.Fatalf("%d: %q does not parse: %v", i, a.IP, err)
		case a.Kind == protocol.AddressTailnet && (i > 0 || a.IP != "100.84.231.14"):
			t.Fatalf("%d: tailnet address out of place: %+v", i, a)
		case a.Kind == protocol.AddressLAN && (!ip.Is4() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || a.Interface == "" || loopback[a.Interface]):
			t.Fatalf("%d: not an interface's IPv4 address: %+v", i, a)
		case a.Kind != protocol.AddressTailnet && a.Kind != protocol.AddressLAN:
			t.Fatalf("%d: unknown kind %+v", i, a)
		}
	}
}

func ifaces(t *testing.T) []net.Interface {
	t.Helper()
	list, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	return list
}
