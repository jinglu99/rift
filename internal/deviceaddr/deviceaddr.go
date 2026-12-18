// Package deviceaddr lists the addresses a device reports about itself: its tailnet addresses, then those of its network interfaces (decision 0121).
package deviceaddr

import (
	"cmp"
	"net"
	"net/netip"
	"slices"

	"rift/internal/protocol"
)

// MaxLAN is how many interface addresses are reported: a machine with many virtual interfaces has more than anyone reads.
const MaxLAN = 6

// benchmark is the range set aside for network benchmarks. Proxies that answer DNS with made-up addresses hand them out from it.
var benchmark = netip.MustParsePrefix("198.18.0.0/15")

// An Interface is one of the device's network interfaces with the addresses on it.
type Interface struct {
	Name  string
	Index int
	// Loopback is set for the interface that only talks to this device itself.
	Loopback bool
	Addrs    []netip.Addr
}

// FromInterfaces lists tailnet addresses first (IPv4 before IPv6), then up to MaxLAN IPv4 interface addresses by interface index, none of them one of this device's own tailnet addresses; nil when there is no address.
func FromInterfaces(tailnet []netip.Addr, ifaces []Interface) []protocol.DeviceAddress {
	var out []protocol.DeviceAddress
	own := map[netip.Addr]bool{}
	v4First := func(a, b netip.Addr) int {
		if a.Is4() == b.Is4() {
			return 0
		}
		if a.Is4() {
			return -1
		}
		return 1
	}
	for _, ip := range slices.SortedStableFunc(slices.Values(tailnet), v4First) {
		ip = ip.Unmap().WithZone("")
		if !ip.IsValid() || !ip.IsGlobalUnicast() || own[ip] {
			continue
		}
		own[ip] = true
		out = append(out, protocol.DeviceAddress{Kind: protocol.AddressTailnet, IP: ip.String()})
	}
	byIndex := slices.SortedStableFunc(slices.Values(ifaces), func(a, b Interface) int { return cmp.Compare(a.Index, b.Index) })
	n := 0
	for _, ifc := range byIndex {
		// A VPN client may put an address of its own on the loopback interface; it still leads nowhere but back.
		if ifc.Loopback {
			continue
		}
		for _, ip := range ifc.Addrs {
			// An interface's IPv6 addresses are left out: many are temporary ones that change by the day.
			ip = ip.Unmap()
			if !ip.Is4() || !ip.IsGlobalUnicast() || benchmark.Contains(ip) || own[ip] {
				continue
			}
			out = append(out, protocol.DeviceAddress{Kind: protocol.AddressLAN, IP: ip.String(), Interface: ifc.Name})
			if n++; n == MaxLAN {
				return out
			}
		}
	}
	return out
}

// Local lists the addresses of the device it runs on; should its interfaces not be readable, tailnet is all there is.
func Local(tailnet []netip.Addr) []protocol.DeviceAddress {
	raw, err := net.Interfaces()
	if err != nil {
		return FromInterfaces(tailnet, nil)
	}
	ifaces := make([]Interface, 0, len(raw))
	for _, ifc := range raw {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		list := Interface{Name: ifc.Name, Index: ifc.Index, Loopback: ifc.Flags&net.FlagLoopback != 0, Addrs: make([]netip.Addr, 0, len(addrs))}
		for _, a := range addrs {
			ip, _, err := net.ParseCIDR(a.String())
			if err != nil {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				list.Addrs = append(list.Addrs, netip.AddrFrom4([4]byte(v4)))
			} else if a, ok := netip.AddrFromSlice(ip); ok {
				list.Addrs = append(list.Addrs, a)
			}
		}
		ifaces = append(ifaces, list)
	}
	return FromInterfaces(tailnet, ifaces)
}

// Tailnet keeps only the tailnet addresses, for someone the device is shared with: where it sits on its own network is its owner's business.
func Tailnet(list []protocol.DeviceAddress) []protocol.DeviceAddress {
	var out []protocol.DeviceAddress
	for _, a := range list {
		if a.Kind == protocol.AddressTailnet {
			out = append(out, a)
		}
	}
	return out
}
