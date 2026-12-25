package config

import (
	"errors"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

// A Tailscale endpoint in a profile joins the user's tailnet inside the one VPN the device allows
// (Android has a single VPN slot, so the Tailscale app cannot run beside Hiddify, hiddify-app
// #2839). The tailnet is a network, not a way out: without an exit node the endpoint reaches only
// the tailnet's peers, so it is no proxy for the groups to pick (the lowest group would send the
// whole internet into it). The core routes the tailnet to it instead, by address and by MagicDNS
// name, ahead of every other rule; the rest of the traffic goes on through the proxies.

// DNSTailnetTag is the DNS server that answers the tailnet's MagicDNS names.
const DNSTailnetTag = "dns-tailnet"

// TailnetDomainSuffix holds the MagicDNS names: every tailnet's are <machine>.<tailnet>.ts.net.
var TailnetDomainSuffix = []string{"ts.net"}

var errNoTailscale = errors.New("profile has no usable outbound: Tailscale is not in the iOS version of Hiddify, where it takes too much of the memory of the VPN")

// isTailnet says whether end is a Tailscale endpoint.
func isTailnet(end option.Endpoint) bool {
	return end.Type == C.TypeTailscale
}

// isProxyEndpoint says whether end is a way out the groups may pick: every endpoint but a
// Tailscale one without an exit node.
func isProxyEndpoint(end option.Endpoint) bool {
	if !isTailnet(end) {
		return true
	}
	ts, ok := end.Options.(*option.TailscaleEndpointOptions)
	return ok && ts.ExitNode != ""
}

// tailnetTag is the tag of the profile's first Tailscale endpoint, the one the tailnet is routed
// to, or "" when it has none. A device is in one tailnet at a time, so a second one gets no routes.
// Neither does any in a build without Tailscale: such an endpoint is an invalid proxy there, and the
// other proxies of the profile work, while a MagicDNS server without Tailscale would fail the start.
func tailnetTag(endpoints []option.Endpoint) string {
	if !tailscaleIncluded {
		return ""
	}
	return tailscaleEndpointTag(endpoints)
}

// tailscaleEndpointTag is the tag of the first Tailscale endpoint, "" when there is none.
func tailscaleEndpointTag(endpoints []option.Endpoint) string {
	for _, end := range endpoints {
		if isTailnet(end) {
			return end.Tag
		}
	}
	return ""
}

// forTailnet keeps the tailnet's addresses in the TUN when the profile brings its own Tailscale
// endpoint: it turns TunExcludeVirtualNetworks off, and cuts VirtualNetworkPrefixes out of
// RouteExcludeAddress (the app offers Tailscale's ranges there). Those leave the tailnet to a
// Tailscale app outside the TUN, but here the tailnet is inside it, and an excluded address would
// never reach the endpoint. A list that does not read is left as it is, for the TUN to refuse.
func forTailnet(hopts *HiddifyOptions, input *option.Options) *HiddifyOptions {
	if (!hopts.TunExcludeVirtualNetworks && len(hopts.RouteExcludeAddress) == 0) || tailnetTag(input.Endpoints) == "" {
		return hopts
	}
	copied := *hopts
	copied.TunExcludeVirtualNetworks = false
	if kept, err := routeExcludePrefixes(hopts.RouteExcludeAddress, nil, VirtualNetworkPrefixes...); err == nil {
		copied.RouteExcludeAddress = nil
		for _, prefix := range kept {
			copied.RouteExcludeAddress = append(copied.RouteExcludeAddress, prefix.String())
		}
	}
	return &copied
}

// tailnetDNSServer is the MagicDNS server of the endpoint tag. It answers only the tailnet's
// names: the default resolvers the tailnet pushes would take over the user's DNS.
func tailnetDNSServer(tag string) option.DNSServerOptions {
	return option.DNSServerOptions{
		Tag:     DNSTailnetTag,
		Type:    C.DNSTypeTailscale,
		Options: &option.TailscaleDNSServerOptions{Endpoint: tag},
	}
}

// tailnetDNSRule sends the MagicDNS names to the tailnet's server. It goes before every other DNS
// rule: a public resolver does not know them, and Fake DNS would answer an address the endpoint
// never sees.
func tailnetDNSRule(hopt *HiddifyOptions) option.DefaultDNSRule {
	return option.DefaultDNSRule{
		RawDefaultDNSRule: option.RawDefaultDNSRule{DomainSuffix: TailnetDomainSuffix},
		DNSRuleAction: option.DNSRuleAction{
			Action: C.RuleActionTypeRoute,
			RouteOptions: option.DNSRouteActionOptions{
				Server: DNSTailnetTag,
				AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
					Strategy:   clientDNSStrategy(option.DomainStrategy(C.DomainStrategyAsIS), hopt.IPv6Mode),
					RewriteTTL: &DEFAULT_DNS_TTL,
				},
			},
		},
	}
}

// tailnetRouteRule sends the tailnet's addresses (VirtualNetworkPrefixes: 100.64.0.0/10 with
// MagicDNS 100.100.100.100, and its ULA) and MagicDNS names to the endpoint tag. The endpoint
// looks a name up through the DNS router, whose tailnet rule answers it.
func tailnetRouteRule(tag string) option.Rule {
	return option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RawDefaultRule: option.RawDefaultRule{
				IPCIDR:       tailnetPrefixes(),
				DomainSuffix: TailnetDomainSuffix,
			},
			RuleAction: option.RuleAction{
				Action:       C.RuleActionTypeRoute,
				RouteOptions: option.RouteActionOptions{Outbound: tag},
			},
		},
	}
}

func tailnetPrefixes() badoption.Listable[*badoption.Prefixable] {
	out := make(badoption.Listable[*badoption.Prefixable], 0, len(VirtualNetworkPrefixes))
	for _, prefix := range VirtualNetworkPrefixes {
		out = append(out, (*badoption.Prefixable)(&prefix))
	}
	return out
}
