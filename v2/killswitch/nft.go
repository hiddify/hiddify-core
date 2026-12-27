package killswitch

import (
	"fmt"
	"net/netip"
	"strings"
)

// nftTable is the rule on Linux: an nftables table of its own, whose output and forward chains drop
// what no rule of theirs accepts. A drop in any base chain is final, so other tables (sing-tun's
// auto_redirect, firewalld, Docker) cannot let out what this one drops, and its accepts let
// nothing past theirs.
//
// The output chain sees the interface of a packet's first route. auto_redirect sends an app's
// packet elsewhere in the same hook, which does not change that interface: TCP to its port on
// loopback, and the rest into the TUN by a mark. So the output chain also lets out what goes to
// a loopback address or carries the mark, and the postrouting chain, which sees the interface the
// packet really leaves by, drops what carries the mark and leaves by another one than the TUN:
// after a crash auto_redirect's rules still mark, with no TUN left to route to.
const nftTable = "hiddify-killswitch"

// nftChains are the table's chains, each on the hook of its name, and whether it drops what no
// rule of it accepts.
var nftChains = []struct {
	name string
	drop bool
}{{"output", true}, {"forward", true}, {"postrouting", false}}

// loopbackPrefixes are the addresses that never leave the computer.
var loopbackPrefixes = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
}

// nftRule is one rule of the table, which accepts, or drops with drop set. Every field set must
// match.
type nftRule struct {
	chain        string
	family       int
	inInterface  string
	outInterface string
	// notOutInterfaces are the interfaces the packet must not leave by.
	notOutInterfaces []string
	mark             uint32
	protocol         uint8
	sourcePort       uint16
	destinationPort  uint16
	icmpType         uint8
	destination      netip.Prefix
	drop             bool
	comment          string
}

// nftRules is the table's rules for options. The output chain is this computer's own
// traffic; the forward chain is what it routes for others (a router, containers, VMs), which may
// leave through the TUN or to the local network only; the postrouting chain is both (see nftTable).
func nftRules(options Options) []nftRule {
	var rules []nftRule
	for _, item := range passes(options) {
		rule := nftRule{chain: "output", family: item.family, comment: item.name}
		switch {
		case item.loopback:
			rule.outInterface = "lo"
			rules = append(rules, rule)
			for _, prefix := range loopbackPrefixes {
				rules = append(rules, nftRule{chain: "output", family: familyOf(prefix), destination: prefix, comment: item.name})
			}
		case item.tunnel:
			if options.TunInterface != "" {
				rule.outInterface = options.TunInterface
				rules = append(rules, rule)
				if options.TunnelMark != 0 {
					rules = append(rules, nftRule{chain: "output", mark: options.TunnelMark, comment: item.name})
				}
			}
		case item.core:
			for _, mark := range options.Marks {
				rule.mark = mark
				rules = append(rules, rule)
			}
		case len(item.icmpTypes) > 0:
			rule.protocol = item.protocol
			for _, icmpType := range item.icmpTypes {
				rule.icmpType = icmpType
				rules = append(rules, rule)
			}
		case len(item.remote) > 0:
			for _, prefix := range item.remote {
				rule.destination = prefix
				rules = append(rules, rule)
			}
		default:
			rule.protocol = item.protocol
			rule.sourcePort = item.localPort
			rule.destinationPort = item.remotePort
			rules = append(rules, rule)
		}
	}
	if options.TunInterface != "" {
		rules = append(rules,
			nftRule{chain: "forward", inInterface: options.TunInterface, comment: "tunnel"},
			nftRule{chain: "forward", outInterface: options.TunInterface, comment: "tunnel"},
		)
	}
	if options.AllowLAN {
		for _, prefix := range lanPrefixes {
			rules = append(rules, nftRule{chain: "forward", family: familyOf(prefix), destination: prefix, comment: "local network"})
		}
	}
	if options.TunInterface != "" && options.TunnelMark != 0 {
		rules = append(rules, nftRule{
			chain: "postrouting", mark: options.TunnelMark, notOutInterfaces: []string{options.TunInterface, "lo"},
			drop: true, comment: "tunnel",
		})
	}
	return rules
}

// familyOf is 4 or 6, the address family of prefix.
func familyOf(prefix netip.Prefix) int {
	if prefix.Addr().Is4() {
		return 4
	}
	return 6
}

// String is the rule in nft's syntax, for the logs and the tests.
func (r nftRule) String() string {
	var parts []string
	switch r.family {
	case 4:
		parts = append(parts, "meta nfproto ipv4")
	case 6:
		parts = append(parts, "meta nfproto ipv6")
	}
	if r.inInterface != "" {
		parts = append(parts, fmt.Sprintf("iifname %q", r.inInterface))
	}
	if r.outInterface != "" {
		parts = append(parts, fmt.Sprintf("oifname %q", r.outInterface))
	}
	for _, name := range r.notOutInterfaces {
		parts = append(parts, fmt.Sprintf("oifname != %q", name))
	}
	if r.mark != 0 {
		parts = append(parts, fmt.Sprintf("meta mark 0x%x", r.mark))
	}
	if r.protocol == protocolICMPv6 {
		parts = append(parts, "meta l4proto ipv6-icmp")
	} else if r.protocol != 0 {
		parts = append(parts, "meta l4proto "+pfProtocol(r.protocol))
	}
	if r.sourcePort != 0 {
		parts = append(parts, fmt.Sprintf("th sport %d", r.sourcePort))
	}
	if r.destinationPort != 0 {
		parts = append(parts, fmt.Sprintf("th dport %d", r.destinationPort))
	}
	if r.protocol == protocolICMPv6 {
		parts = append(parts, fmt.Sprintf("icmpv6 type %d", r.icmpType))
	}
	if r.destination.IsValid() {
		if r.destination.Addr().Is4() {
			parts = append(parts, "ip daddr "+r.destination.String())
		} else {
			parts = append(parts, "ip6 daddr "+r.destination.String())
		}
	}
	if r.drop {
		parts = append(parts, "drop")
	} else {
		parts = append(parts, "accept")
	}
	return strings.Join(parts, " ")
}

// nftRuleset is the whole table in nft's syntax, for the logs and the tests.
func nftRuleset(options Options) string {
	var ruleset strings.Builder
	fmt.Fprintf(&ruleset, "table inet %s {\n", nftTable)
	for _, chain := range nftChains {
		policy := "accept"
		if chain.drop {
			policy = "drop"
		}
		fmt.Fprintf(&ruleset, "\tchain %s {\n\t\ttype filter hook %s priority filter; policy %s;\n", chain.name, chain.name, policy)
		for _, rule := range nftRules(options) {
			if rule.chain == chain.name {
				fmt.Fprintf(&ruleset, "\t\t%s comment %q\n", rule, rule.comment)
			}
		}
		ruleset.WriteString("\t}\n")
	}
	ruleset.WriteString("}\n")
	return ruleset.String()
}
