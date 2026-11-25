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
const nftTable = "hiddify-killswitch"

// nftRule is one accept rule of the table. Every field set must match.
type nftRule struct {
	chain           string
	family          int
	inInterface     string
	outInterface    string
	mark            uint32
	protocol        uint8
	sourcePort      uint16
	destinationPort uint16
	icmpType        uint8
	destination     netip.Prefix
	comment         string
}

// nftRules is the table's accept rules for options. The output chain is this computer's own
// traffic; the forward chain is what it routes for others (a router, containers, VMs), which may
// leave through the TUN or to the local network only.
func nftRules(options Options) []nftRule {
	var rules []nftRule
	for _, item := range passes(options) {
		rule := nftRule{chain: "output", family: item.family, comment: item.name}
		switch {
		case item.loopback:
			rule.outInterface = "lo"
			rules = append(rules, rule)
		case item.tunnel:
			if options.TunInterface != "" {
				rule.outInterface = options.TunInterface
				rules = append(rules, rule)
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
			family := 6
			if prefix.Addr().Is4() {
				family = 4
			}
			rules = append(rules, nftRule{chain: "forward", family: family, destination: prefix, comment: "local network"})
		}
	}
	return rules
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
	parts = append(parts, "accept")
	return strings.Join(parts, " ")
}

// nftRuleset is the whole table in nft's syntax, for the logs and the tests.
func nftRuleset(options Options) string {
	var ruleset strings.Builder
	fmt.Fprintf(&ruleset, "table inet %s {\n", nftTable)
	for _, chain := range []string{"output", "forward"} {
		fmt.Fprintf(&ruleset, "\tchain %s {\n\t\ttype filter hook %s priority filter; policy drop;\n", chain, chain)
		for _, rule := range nftRules(options) {
			if rule.chain == chain {
				fmt.Fprintf(&ruleset, "\t\t%s comment %q\n", rule, rule.comment)
			}
		}
		ruleset.WriteString("\t}\n")
	}
	ruleset.WriteString("}\n")
	return ruleset.String()
}
