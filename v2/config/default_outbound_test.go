package config

import (
	"slices"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

const defaultOutboundTestRules = `"route-rule":{"rules":[
	{"list_order":0,"enabled":true,"name":"site","domain_suffix":["video.example"]},
	{"list_order":1,"enabled":true,"name":"lan","outbound":"direct","ip_cidr":["192.168.0.0/16"]}
]}`

func isCatchAllReject(rule option.Rule) bool {
	return rule.DefaultOptions.Action == C.RuleActionTypeReject && !hasCondition(rule.DefaultOptions.RawDefaultRule) &&
		rule.DefaultOptions.RawDefaultRule.IPVersion == 0
}

// hiddify-app#3079: "block" refuses what no rule matched, after every other rule, at once (no
// drop); the final outbound stays the proxy, which the core's own requests use.
func TestDefaultOutboundBlock(t *testing.T) {
	for name, settings := range map[string]string{
		"app rules":      `{"region":"ir","chain-status":"off","default-outbound":"block",` + defaultOutboundTestRules + `}`,
		"built-in rules": `{"region":"ir","chain-status":"off","default-outbound":"block"}`,
		"block-quic":     `{"region":"ir","chain-status":"off","default-outbound":"block","block-quic":true,` + defaultOutboundTestRules + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			options := buildChainConfig(t, settings)
			at := ruleIndex(options, isCatchAllReject)
			if len(at) != 1 || at[0] != len(options.Route.Rules)-1 {
				t.Fatalf("catch-all reject at %v of %d rules", at, len(options.Route.Rules))
			}
			if !options.Route.Rules[at[0]].DefaultOptions.RejectOptions.NoDrop {
				t.Fatal("the reject turns into a drop, which keeps the apps waiting")
			}
			if options.Route.Final.Tag != OutboundMainDetour {
				t.Fatalf("final is %q", options.Route.Final)
			}
			// the catch-all covers QUIC: only the proxy rule's own QUIC reject may be there
			for _, i := range ruleIndex(options, isQuicReject) {
				if len(options.Route.Rules[i].DefaultOptions.RawDefaultRule.DomainSuffix) == 0 {
					t.Fatalf("needless catch-all QUIC reject at %d", i)
				}
			}
		})
	}
}

// The app's own port goes on to the proxy, so its downloads work while the rest is refused; without the
// port there is no such rule.
func TestDefaultOutboundBlockLetsTheAppOut(t *testing.T) {
	isAppRule := func(rule option.Rule) bool {
		return len(rule.DefaultOptions.Inbound) == 1 && rule.DefaultOptions.Inbound[0] == InboundAppTag
	}
	for settings, want := range map[string]int{
		`"enable-tun":true,"app-proxy-port":23456,"app-proxy-secret":"s"`: 1,
		`"enable-tun":true`:                             0,
		`"app-proxy-port":23456,"app-proxy-secret":"s"`: 0, // the port opens in VPN mode only
	} {
		options := buildChainConfig(t, `{"region":"other","chain-status":"off","default-outbound":"block",`+settings+`}`)
		at := ruleIndex(options, isAppRule)
		if len(at) != want {
			t.Fatalf("%s: app rules at %v", settings, at)
		}
		if want == 0 {
			continue
		}
		if at[0] != len(options.Route.Rules)-2 || options.Route.Rules[at[0]].DefaultOptions.RouteOptions.Outbound.Tag != OutboundMainDetour {
			t.Fatalf("app rule at %d of %d: %+v", at[0], len(options.Route.Rules), options.Route.Rules[at[0]])
		}
		if !slices.ContainsFunc(options.Inbounds, func(in option.Inbound) bool { return in.Tag == InboundAppTag }) {
			t.Fatal("the app's port is not open")
		}
	}
}

// The other choices refuse nothing: unset and "proxy" end at the proxy, "direct" goes out (#2979).
func TestDefaultOutboundProxyAndDirect(t *testing.T) {
	for value, final := range map[string]string{"": OutboundSelectTag, "proxy": OutboundSelectTag, "direct": OutboundDirectTag} {
		options := buildChainConfig(t, `{"region":"ir","chain-status":"off","default-outbound":"`+value+`",`+defaultOutboundTestRules+`}`)
		if at := ruleIndex(options, isCatchAllReject); len(at) != 0 {
			t.Fatalf("%q: catch-all reject at %v", value, at)
		}
		if options.Route.Final.Tag != final {
			t.Fatalf("%q: final is %q", value, options.Route.Final)
		}
	}
}
