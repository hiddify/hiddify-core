package killswitch

import (
	"net/netip"
)

// The rule is the same on every system: block everything that leaves, except what a pass lets
// out. Each system writes the passes in its own firewall's terms (wfp.go, nft.go, pf.go), from the
// list here, so they cannot drift apart.

const (
	protocolTCP    = 6
	protocolUDP    = 17
	protocolICMPv6 = 58
)

// lanPrefixes are the local networks AllowLAN lets out: private and link-local unicast, multicast
// and the broadcast address.
var lanPrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("ff00::/8"),
}

// neighbourDiscoveryTypes are the ICMPv6 types of router and neighbour discovery and redirects,
// without which IPv6 does not work on the link at all, the core's connections included.
var neighbourDiscoveryTypes = []uint8{133, 134, 135, 136, 137}

// pass is one thing the rule lets out. Every field set must match; a list matches any of its items.
type pass struct {
	name string
	// family is 4 or 6 for one address family, 0 for both.
	family   int
	loopback bool
	// tunnel is what goes through the TUN: by its addresses or its name (see Options).
	tunnel bool
	// core is the core's own sockets: its program (Windows), its marks (Linux), root (macOS).
	core       bool
	protocol   uint8
	localPort  uint16
	remotePort uint16
	icmpTypes  []uint8
	remote     []netip.Prefix
}

// passes is what the rule lets out for options, in order.
func passes(options Options) []pass {
	list := []pass{
		{name: "loopback", loopback: true},
		{name: "tunnel", tunnel: true},
		{name: "core", core: true},
		{name: "dhcp", family: 4, protocol: protocolUDP, localPort: 68, remotePort: 67},
		{name: "dhcpv6", family: 6, protocol: protocolUDP, localPort: 546, remotePort: 547},
		{name: "neighbour discovery", family: 6, protocol: protocolICMPv6, icmpTypes: neighbourDiscoveryTypes},
	}
	if options.AllowLAN {
		list = append(list,
			pass{name: "local network", family: 4, remote: prefixesOf(lanPrefixes, 4)},
			pass{name: "local network", family: 6, remote: prefixesOf(lanPrefixes, 6)},
		)
	}
	return list
}

// prefixesOf is the prefixes of one address family.
func prefixesOf(prefixes []netip.Prefix, family int) []netip.Prefix {
	var result []netip.Prefix
	for _, prefix := range prefixes {
		if prefix.Addr().Is4() == (family == 4) {
			result = append(result, prefix)
		}
	}
	return result
}

// tunNetworks are the networks of the TUN's addresses: the TUN's own side and the stack's.
func tunNetworks(options Options, family int) []netip.Prefix {
	var result []netip.Prefix
	for _, prefix := range prefixesOf(options.TunAddresses, family) {
		result = append(result, prefix.Masked())
	}
	return result
}
