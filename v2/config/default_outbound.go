package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

const (
	defaultOutboundDirect = "direct"
	defaultOutboundBlock  = "block"
)

func (hopt *HiddifyOptions) mainDetour() string {
	if hopt.ChainStatus == ChainStatusExtraSecurity {
		return ChainHopTag(ChainStatusExtraSecurity, hopt.ExtraSecurity.Mode)
	}
	return OutboundSelectTag
}

// defaultOutbound is the outbound of the traffic no rule matches (route.final): the main proxy,
// or direct with default-outbound "direct" (hiddify-app#2979). With "block" it stays the main
// proxy: the last route rule refuses the apps' traffic (blockUnmatchedRule), while what the core
// itself sends through the final outbound (the service check, a download over the VPN where the engine
// runs in the app's process) still works; elsewhere the app's downloads come in by its own port
// (appPortRule).
func defaultOutbound(hopt *HiddifyOptions) string {
	if hopt.DefaultOutbound == defaultOutboundDirect {
		return OutboundDirectTag
	}
	return hopt.mainDetour()
}

// appPortRule is the route rule that lets what comes in by the app's own port (InboundAppTag, which asks
// for a secret only the app has) go on to the main proxy. It goes right before blockUnmatchedRule: where
// the engine runs in another process, the app's downloads are traffic no rule matches too, and the
// subscriptions could not be updated while connected.
func appPortRule(hopt *HiddifyOptions) (option.Rule, bool) {
	if !hopt.EnableTun || hopt.AppProxyPort == 0 || hopt.AppProxySecret == "" {
		return option.Rule{}, false
	}
	return option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RawDefaultRule: option.RawDefaultRule{Inbound: []string{InboundAppTag}},
			RuleAction: option.RuleAction{
				Action:       C.RuleActionTypeRoute,
				RouteOptions: option.RouteActionOptions{Outbound: option.OutboundReference{Tag: hopt.mainDetour()}},
			},
		},
	}, true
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
