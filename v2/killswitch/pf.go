package killswitch

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// pfAnchor is where the rule lives in pf (macOS): a child of the com.apple anchor, which the
// system's /etc/pf.conf evaluates with `anchor "com.apple/*"`, so pf.conf is left as it is.
const pfAnchor = "com.apple/hiddify.killswitch"

// pfRules is the rule for pf. Every rule is quick, so the first match ends the evaluation of the
// whole ruleset: the passes let a packet out before the block, and nothing after the anchor lets
// out what the block dropped.
//
// The passes keep state, as pf does by itself: the answers of the server come back in past the user's own rules, and a
// TCP connection passes only when its first packet did, so one of root that was open before the rule does not go on
// outside the tunnel. For loopback and the local network that is too little: the answers to a connection that another
// device opened to this one, and a connection that was open before, would reach the block. So those pass without state too.
//
// pf knows no process, so the core's sockets pass by their owner, root: the service runs as root.
// Other daemons of root (software update, push) then go out directly too while the TUN is down;
// every app of the user and the system's DNS (mDNSResponder) does not.
func pfRules(options Options) string {
	var rules strings.Builder
	rules.WriteString("# Hiddify kill switch: nothing leaves outside the tunnel\n")
	for _, item := range passes(options) {
		for _, line := range pfPass(item, options) {
			fmt.Fprintf(&rules, "%s # %s\n", line, item.name)
			if item.loopback || len(item.remote) > 0 {
				fmt.Fprintf(&rules, "%s no state # %s, connections opened from there or before\n", line, item.name)
			}
		}
	}
	rules.WriteString("block drop out quick all\n")
	return rules.String()
}

func pfPass(item pass, options Options) []string {
	switch {
	case item.loopback:
		return []string{"pass out quick on lo0 all"}
	case item.tunnel:
		var lines []string
		for _, family := range []int{4, 6} {
			for _, network := range tunNetworks(options, family) {
				lines = append(lines, fmt.Sprintf("pass out quick %s from %s to any", pfFamily(family), network))
			}
		}
		return lines
	case item.core:
		// pf matches the owner of TCP and UDP sockets only, which is all the core opens
		return []string{"pass out quick proto { tcp udp } all user root"}
	}
	line := "pass out quick"
	if item.family != 0 {
		line += " " + pfFamily(item.family)
	}
	if item.protocol != 0 {
		line += " proto " + pfProtocol(item.protocol)
	}
	from, to := "any", "any"
	if len(item.remote) > 0 {
		to = pfList(item.remote)
	}
	if item.localPort != 0 {
		from += fmt.Sprintf(" port %d", item.localPort)
	}
	if item.remotePort != 0 {
		to += fmt.Sprintf(" port %d", item.remotePort)
	}
	line += " from " + from + " to " + to
	if len(item.icmpTypes) > 0 {
		types := make([]string, len(item.icmpTypes))
		for index, icmpType := range item.icmpTypes {
			types[index] = fmt.Sprint(icmpType)
		}
		line += " icmp6-type { " + strings.Join(types, " ") + " }"
	}
	return []string{line}
}

func pfFamily(family int) string {
	switch family {
	case 4:
		return "inet"
	case 6:
		return "inet6"
	}
	return ""
}

func pfProtocol(protocol uint8) string {
	switch protocol {
	case protocolTCP:
		return "tcp"
	case protocolUDP:
		return "udp"
	case protocolICMPv6:
		return "icmp6"
	}
	return fmt.Sprint(protocol)
}

func pfList(prefixes []netip.Prefix) string {
	items := make([]string, len(prefixes))
	for index, prefix := range prefixes {
		items[index] = prefix.String()
	}
	return "{ " + strings.Join(items, ", ") + " }"
}

var pfTokenPattern = regexp.MustCompile(`Token\s*:\s*(\d+)`)

// pfToken is the reference `pfctl -E` took, from its output.
func pfToken(output string) string {
	if match := pfTokenPattern.FindStringSubmatch(output); match != nil {
		return match[1]
	}
	return ""
}

// pfStatusEnabled says whether `pfctl -s info` reports pf running.
func pfStatusEnabled(info string) bool {
	for _, line := range strings.Split(info, "\n") {
		if status, found := strings.CutPrefix(strings.TrimSpace(line), "Status:"); found {
			return strings.HasPrefix(strings.TrimSpace(status), "Enabled")
		}
	}
	return false
}
