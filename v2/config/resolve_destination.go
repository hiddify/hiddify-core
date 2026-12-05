package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// resolveDestinationRule is the route rule behind the "Resolve destination" setting: a connection
// that arrives with a domain (from the local proxy, or named by the sniffer) is looked up before
// the rules after it, so the IP rules (the region's geoip, the LAN) match it too. The destination
// stays the domain: a proxy still gets the name, only the direct outbound dials the addresses. The
// lookup names no server, so the DNS rules pick it, the same as the app's own query, and nothing
// leaks to the direct DNS for a proxied domain. The strategy is the one the apps' answers get
// (clientDNSStrategy), so a direct connection never dials IPv6 while IPv6 is off. With Fake DNS
// there is no rule: the lookup would answer a fake address, which no IP rule matches and the
// direct outbound cannot dial.
func resolveDestinationRule(hopt *HiddifyOptions) (option.Rule, bool) {
	if !hopt.ResolveDestination || hopt.EnableFakeDNS {
		return option.Rule{}, false
	}
	return option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RuleAction: option.RuleAction{
				Action: C.RuleActionTypeResolve,
				ResolveOptions: option.RouteActionResolve{
					Strategy: clientDNSStrategy(option.DomainStrategy(C.DomainStrategyAsIS), hopt.IPv6Mode),
				},
			},
		},
	}, true
}
