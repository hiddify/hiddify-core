package config

const defaultOutboundDirect = "direct"

// defaultOutbound is the outbound of the traffic no rule matches (route.final): the main proxy,
// or direct with default-outbound "direct" (hiddify-app#2979). Read it after setOutbounds, which
// sets OutboundMainDetour.
func defaultOutbound(hopt *HiddifyOptions) string {
	if hopt.DefaultOutbound == defaultOutboundDirect {
		return OutboundDirectTag
	}
	return OutboundMainDetour
}
