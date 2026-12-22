package config

import (
	"slices"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// withResolveDestination puts the rule of the "Resolve destination" setting (on by default) right
// before the first of the rules from userRulesAt on that routes by the destination's IP: the
// region's geoip, the LAN, or the app's routing rules with an IP range or a geoip rule-set. A
// connection that arrives with a domain (from the local proxy, or named by the sniffer) and gets
// that far is then looked up, so that rule and the IP rules after it match it too. The rules before
// it match by name, port, process...: a connection one of them routes is never looked up, and
// dials by its domain as without the setting. Before, the rule came ahead of every rule, so every
// new domain waited for a lookup (through the proxy, for a proxied one) even where a domain rule
// decided its route. Without an IP rule the lookup would change no route and only cost a query,
// so there is none. Through the TUN a connection arrives with an IP, already matched by the IP
// rules, and the rule does nothing to it. The fixed rules before userRulesAt (the app's own
// addresses, the remote DNS servers) match by name too, so they need no lookup.
//
// Every outbound then dials the addresses found, a proxy included: sing-box hands it the IP, not
// the name (the TLS server name stays the domain). The lookup names no server, so the DNS rules
// pick it, the same as the app's own query: a proxied domain is looked up through the remote DNS
// over the proxy, and nothing leaks to the direct DNS. A failed lookup is logged and the
// connection goes on by its domain, as without the setting (hiddify-sing-box route.go).
func withResolveDestination(rules []option.Rule, userRulesAt int, hopt *HiddifyOptions) []option.Rule {
	rule, ok := resolveDestinationRule(hopt)
	if !ok {
		return rules
	}
	first := slices.IndexFunc(rules[userRulesAt:], routesByIP)
	if first < 0 {
		return rules
	}
	return slices.Insert(rules, userRulesAt+first, rule)
}

// resolveDestinationRule is the resolve rule, unless the setting is off or Fake DNS is on: the
// lookup would answer a fake address, which no IP rule matches and the direct outbound cannot
// dial. The strategy is the one the apps' answers get (clientDNSStrategy), so a direct connection
// never dials IPv6 while IPv6 is off.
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

// routesByIP says whether a route rule matches the destination's IP. A rule-set counts when its
// tag says it holds IPs (geoip-*, the convention appRouteRules.add also relies on).
func routesByIP(rule option.Rule) bool {
	if rule.Type == C.RuleTypeLogical {
		return slices.ContainsFunc(rule.LogicalOptions.Rules, routesByIP)
	}
	raw := rule.DefaultOptions.RawDefaultRule
	if len(raw.IPCIDR) > 0 || raw.IPIsPrivate || len(raw.GeoIP) > 0 {
		return true
	}
	return !raw.RuleSetIPCIDRMatchSource && slices.ContainsFunc(raw.RuleSet, func(tag string) bool {
		return strings.HasPrefix(tag, "geoip-")
	})
}
