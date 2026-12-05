package config

import (
	"slices"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// isQuicReject reports whether rule rejects QUIC, and answers at once (no drop).
func isQuicReject(rule option.Rule) bool {
	o := rule.DefaultOptions
	return o.Action == C.RuleActionTypeReject && slices.Equal(o.RawDefaultRule.Protocol, []string{C.ProtocolQUIC})
}

func ruleIndex(options *option.Options, match func(option.Rule) bool) []int {
	var at []int
	for i, rule := range options.Route.Rules {
		if match(rule) {
			at = append(at, i)
		}
	}
	return at
}

func isRegionDirect(region string) func(option.Rule) bool {
	return func(rule option.Rule) bool {
		return strings.Join(rule.DefaultOptions.RawDefaultRule.RuleSet, ",") == "geoip-"+region+",geosite-"+region ||
			strings.Join(rule.DefaultOptions.RawDefaultRule.RuleSet, ",") == "geosite-"+region+",geoip-"+region
	}
}

// #2735: without block-quic no QUIC is rejected.
func TestBlockQuicOff(t *testing.T) {
	options := buildChainConfig(t, `{"region":"ir","chain-status":"off"}`)
	if at := ruleIndex(options, isQuicReject); len(at) != 0 {
		t.Fatalf("QUIC rejected without block-quic at %v", at)
	}
}

// #2735: the region's direct traffic keeps its QUIC; only what goes on to the proxy is rejected.
func TestBlockQuicAfterRegionDirect(t *testing.T) {
	options := buildChainConfig(t, `{"region":"ir","chain-status":"off","block-quic":true}`)
	quic := ruleIndex(options, isQuicReject)
	region := ruleIndex(options, isRegionDirect("ir"))
	if len(quic) != 1 || len(region) != 1 || quic[0] < region[0] {
		t.Fatalf("QUIC reject at %v, region direct at %v", quic, region)
	}
	if !options.Route.Rules[quic[0]].DefaultOptions.RejectOptions.NoDrop {
		t.Fatal("a QUIC reject that turns into a drop keeps apps waiting for QUIC")
	}
}

// #2735: with the app's rule list, direct rules come before the reject, and a rule that sends a
// destination through the proxy has its QUIC rejected before it.
func TestBlockQuicWithAppRules(t *testing.T) {
	options := buildChainConfig(t, `{"region":"ir","chain-status":"off","block-quic":true,"route-rule":{"rules":[
		{"list_order":0,"enabled":true,"name":"builtin:bypassRegion","outbound":"direct","rule_set":["`+geoURL+`/country/geosite-{region}.srs","`+geoURL+`/country/geoip-{region}.srs"]},
		{"list_order":1,"enabled":true,"name":"video","domain_suffix":["video.example"]},
		{"list_order":2,"enabled":true,"name":"tcp only","network":"tcp","domain_suffix":["tcp.example"]},
		{"list_order":3,"enabled":true,"name":"bt","protocol":["bittorrent"],"domain_suffix":["bt.example"]}
	]}}`)
	region := ruleIndex(options, isRegionDirect("ir"))
	quic := ruleIndex(options, isQuicReject)
	video := ruleIndex(options, func(rule option.Rule) bool {
		raw := rule.DefaultOptions.RawDefaultRule
		return slices.Equal(raw.DomainSuffix, []string{"video.example"}) && len(raw.Protocol) == 0
	})
	if len(region) != 1 || len(video) != 1 || len(quic) != 2 {
		t.Fatalf("region %v, video %v, QUIC rejects %v", region, video, quic)
	}
	// the video rule's QUIC, right before it and after the region's direct rule
	videoQuic := options.Route.Rules[quic[0]]
	if quic[0] != video[0]-1 || quic[0] < region[0] ||
		!slices.Equal(videoQuic.DefaultOptions.RawDefaultRule.DomainSuffix, []string{"video.example"}) {
		t.Fatalf("video QUIC reject at %d (%+v), video at %d, region at %d", quic[0], videoQuic.DefaultOptions.RawDefaultRule, video[0], region[0])
	}
	// the catch-all one, after every rule of the list
	if catchAll := options.Route.Rules[quic[1]].DefaultOptions.RawDefaultRule; len(catchAll.DomainSuffix) != 0 || quic[1] < video[0] {
		t.Fatalf("catch-all QUIC reject at %d: %+v", quic[1], catchAll)
	}
	// rules that cannot carry QUIC get no reject of their own
	for _, i := range quic {
		suffix := options.Route.Rules[i].DefaultOptions.RawDefaultRule.DomainSuffix
		if slices.Contains(suffix, "tcp.example") || slices.Contains(suffix, "bt.example") {
			t.Fatalf("QUIC reject for a rule without QUIC: %+v", suffix)
		}
	}
}

// #2735: a direct rule of the list sends its QUIC direct; no reject comes before it.
func TestBlockQuicKeepsDirectRuleQuic(t *testing.T) {
	options := buildChainConfig(t, `{"region":"other","chain-status":"off","block-quic":true,"route-rule":{"rules":[
		{"list_order":0,"enabled":true,"name":"lan game","outbound":"direct","domain_suffix":["game.example"]}
	]}}`)
	direct := ruleIndex(options, func(rule option.Rule) bool {
		return slices.Equal(rule.DefaultOptions.RawDefaultRule.DomainSuffix, []string{"game.example"})
	})
	quic := ruleIndex(options, isQuicReject)
	if len(direct) != 1 || len(quic) != 1 || quic[0] < direct[0] {
		t.Fatalf("direct rule at %v, QUIC rejects at %v", direct, quic)
	}
}
