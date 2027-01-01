package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

// tunnelInboundRules refuse the connections that come in through a tunnel of the profile. The other side of a
// WireGuard, OpenVPN or other tunnel can open one to this device's address in it, which the engine takes to
// 127.0.0.1, or to any other address: the rules after these ones sent it on, to this device's own services and,
// with the LAN bypassed, to the home network. Nothing the user does needs one, the answers to the user's own
// connections are not among them. They go before every other rule.
//
// Tailscale can be asked to carry the traffic of the user's other devices, by advertise_exit_node and
// advertise_routes. What such an endpoint advertises goes on; this device itself, and the private networks it
// does not advertise, stay closed.
func tunnelInboundRules(endpoints []option.Endpoint) []option.Rule {
	reject := option.RuleAction{
		Action:        C.RuleActionTypeReject,
		RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
	}
	var closed badoption.Listable[string]
	var rules []option.Rule
	for _, end := range endpoints {
		if end.Tag == EndpointPanelIKEv2Tag { // the panel's users reach the proxy (panelGuardRules)
			continue
		}
		tailscale, ok := end.Options.(*option.TailscaleEndpointOptions)
		if !ok || !tailscale.AdvertiseExitNode && len(tailscale.AdvertiseRoutes) == 0 {
			closed = append(closed, end.Tag)
			continue
		}
		from := option.RawDefaultRule{Inbound: badoption.Listable[string]{end.Tag}}
		device, private := from, from
		device.IPCIDR = prefixList(loopbackPrefixes())
		private.IPIsPrivate = true
		rules = append(rules, option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: device, RuleAction: reject}})
		if len(tailscale.AdvertiseRoutes) == 0 {
			rules = append(rules, option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: private, RuleAction: reject}})
			continue
		}
		advertised := option.DefaultRule{RawDefaultRule: option.RawDefaultRule{IPCIDR: prefixList(tailscale.AdvertiseRoutes), Invert: true}}
		rules = append(rules, option.Rule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalRule{
			RawLogicalRule: option.RawLogicalRule{Mode: C.LogicalTypeAnd, Rules: []option.Rule{
				{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: private}},
				{Type: C.RuleTypeDefault, DefaultOptions: advertised},
			}},
			RuleAction: reject,
		}})
	}
	if len(closed) > 0 {
		rules = append([]option.Rule{{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{
			RawDefaultRule: option.RawDefaultRule{Inbound: closed}, RuleAction: reject,
		}}}, rules...)
	}
	return rules
}
