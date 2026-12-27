package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

const (
	defaultOutboundDirect = "direct"
	defaultOutboundBlock  = "block"
)

// defaultOutbound is the outbound of the traffic no rule matches (route.final): the main proxy,
// or direct with default-outbound "direct" (hiddify-app#2979). With "block" it stays the main
// proxy: the last route rule refuses the apps' traffic (blockUnmatchedRule), while what the core
// itself sends through the final outbound (a download over the VPN, the service check) still
// works. Read it after setOutbounds, which sets OutboundMainDetour.
func defaultOutbound(hopt *HiddifyOptions) string {
	if hopt.DefaultOutbound == defaultOutboundDirect {
		return OutboundDirectTag
	}
	return OutboundMainDetour
}

// blockUnmatchedRule is the route rule that refuses the traffic no rule before it matched, with
// default-outbound "block" (hiddify-app#3079). It has no condition, so it goes after all the
// others. It answers at once and never turns into a silent drop (NoDrop): it refuses every app
// at once, so the flood limit would be passed soon and leave the apps waiting for a timeout.
func blockUnmatchedRule(hopt *HiddifyOptions) (option.Rule, bool) {
	if hopt.DefaultOutbound != defaultOutboundBlock {
		return option.Rule{}, false
	}
	return option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RuleAction: option.RuleAction{
				Action:        C.RuleActionTypeReject,
				RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
			},
		},
	}, true
}
