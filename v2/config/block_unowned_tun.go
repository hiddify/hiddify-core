package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

const (
	unownedTunBlock  = "block"
	unownedTunBypass = "bypass"
)

// unownedTunRule handles a TCP or UDP connection that came in by the TUN and has no owning app
// (hiddify-app#2927): "block" rejects it, "bypass" sends it direct. package_name_regex never
// matches without an owner, so its inverse selects exactly those. ICMP is left out, and DNS is
// already taken by the hijack rule before it.
func unownedTunRule(hopt *HiddifyOptions) (option.Rule, bool) {
	if !hopt.EnableTun {
		return option.Rule{}, false
	}
	var action option.RuleAction
	switch hopt.UnownedTun {
	case unownedTunBlock:
		action = option.RuleAction{
			Action:        C.RuleActionTypeReject,
			RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
		}
	case unownedTunBypass:
		action = option.RuleAction{
			Action:       C.RuleActionTypeRoute,
			RouteOptions: option.RouteActionOptions{Outbound: option.OutboundReference{Tag: OutboundDirectTag}},
		}
	default:
		return option.Rule{}, false
	}
	return option.Rule{
		Type: C.RuleTypeLogical,
		LogicalOptions: option.LogicalRule{
			RawLogicalRule: option.RawLogicalRule{
				Mode: C.LogicalTypeAnd,
				Rules: []option.Rule{
					{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
						Inbound: []string{InboundTUNTag},
						Network: []string{"tcp", "udp"},
					}}},
					{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{
						PackageNameRegex: []string{"^"},
						Invert:           true,
					}}},
				},
			},
			RuleAction: action,
		},
	}, true
}
