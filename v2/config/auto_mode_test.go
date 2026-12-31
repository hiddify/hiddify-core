package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

func builtConfig(t *testing.T, settings string, profile string) *option.Options {
	t.Helper()
	options, err := BuildConfig(libbox.BaseContext(nil), chainTestOptions(t, settings), &ReadOptions{Content: profile})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	return options
}

func balanceGroup(t *testing.T, options *option.Options) *option.BalancerOutboundOptions {
	t.Helper()
	for _, out := range options.Outbounds {
		if out.Tag == OutboundRoundRobinTag {
			return out.Options.(*option.BalancerOutboundOptions)
		}
	}
	t.Fatal("no balance group")
	return nil
}

const defaultLastProfile = `{"outbounds":[
	{"type":"socks","tag":"first-proxy","server":"127.0.0.1","server_port":1080},
	{"type":"socks","tag":"second-proxy §default§","server":"127.0.0.1","server_port":1081}
]}`

// Each auto mode sets the balance group for its goal (#2522), and only gaming and streaming have
// the monitoring measure jitter.
func TestAutoModeBalanceGroup(t *testing.T) {
	for _, tc := range []struct {
		settings string
		strategy string
		pool     int
		ratio    float64
		jitter   float64
		measure  bool
		firstTag string
	}{
		{`{}`, "pool", 0, 0.5, 0, false, "first-proxy"},
		{`{"default-proxy":"balance"}`, "pool", 0, 0.5, 0, false, "first-proxy"},
		{`{"default-proxy":"spread"}`, "pool", 0, 0.5, 0, false, "first-proxy"},
		{`{"default-proxy":"spread","balancer-strategy":"round-robin"}`, "round-robin", 0, 0, 0, false, "first-proxy"},
		{`{"default-proxy":"spread","balancer-strategy":"roundRobin"}`, "round-robin", 0, 0, 0, false, "first-proxy"},
		{`{"default-proxy":"spread","balancer-strategy":"first-alive"}`, "pool", 1, 0, 0, false, "second-proxy §default§"},
		{`{"balancer-strategy":"firstAlive"}`, "pool", 1, 0, 0, false, "second-proxy §default§"},
		{`{"default-proxy":"spread","balancer-strategy":"least-load"}`, "pool", 0, 0.5, 0, false, "first-proxy"},
		{`{"default-proxy":"stable"}`, "lowest-delay", 0, 1, 0, false, "first-proxy"},
		{`{"default-proxy":"stable","balancer-strategy":"first-alive"}`, "lowest-delay", 0, 1, 0, false, "first-proxy"},
		{`{"default-proxy":"first-alive"}`, "pool", 1, 0, 0, false, "second-proxy §default§"},
		{`{"default-proxy":"gaming"}`, "lowest-delay", 0, BalancerToleranceRatio, 2, true, "first-proxy"},
		{`{"default-proxy":"streaming"}`, "lowest-delay", 0, 0.3, 1, true, "first-proxy"},
		{`{"default-proxy":"speed"}`, "lowest-delay", 0, 0.3, 0, false, "first-proxy"},
	} {
		options := builtConfig(t, tc.settings, defaultLastProfile)
		group := balanceGroup(t, options)
		if group.Strategy != tc.strategy || group.Pool != tc.pool || group.ToleranceRatio != tc.ratio || group.JitterWeight != tc.jitter {
			t.Errorf("%s: balance group %s pool %d ratio %v jitter %v, want %s %d %v %v", tc.settings,
				group.Strategy, group.Pool, group.ToleranceRatio, group.JitterWeight, tc.strategy, tc.pool, tc.ratio, tc.jitter)
		}
		if !slices.Contains(group.Outbounds, tc.firstTag) || group.Outbounds[0] != tc.firstTag {
			t.Errorf("%s: members %v, want %q first", tc.settings, group.Outbounds, tc.firstTag)
		}
		if got := options.Experimental.Monitoring.MeasureJitter; got != tc.measure {
			t.Errorf("%s: measure jitter %v, want %v", tc.settings, got, tc.measure)
		}
	}
}

// The select group starts on the lowest group unless a goal starts it on the balance group; the
// round-robin balancer is no longer what anyone gets by default (#2522).
func TestAutoModeStartsOn(t *testing.T) {
	for _, tc := range []struct {
		settings string
		want     string
	}{
		{`{}`, OutboundURLTestTag},
		{`{"default-proxy":"lowest"}`, OutboundURLTestTag},
		{`{"default-proxy":"unknown"}`, OutboundURLTestTag},
		{`{"default-proxy":"balance"}`, OutboundRoundRobinTag},
		{`{"default-proxy":"stable"}`, OutboundRoundRobinTag},
		{`{"default-proxy":"spread"}`, OutboundRoundRobinTag},
		{`{"default-proxy":"first-alive"}`, OutboundRoundRobinTag},
		{`{"default-proxy":"gaming"}`, OutboundRoundRobinTag},
		{`{"default-proxy":"streaming"}`, OutboundRoundRobinTag},
		{`{"default-proxy":"speed"}`, OutboundRoundRobinTag},
	} {
		for _, out := range builtConfig(t, tc.settings, defaultLastProfile).Outbounds {
			if out.Tag == OutboundSelectTag {
				if got := out.Options.(*option.SelectorOutboundOptions).Default.Tag; got != tc.want {
					t.Errorf("%s: select starts on %q, want %q", tc.settings, got, tc.want)
				}
			}
		}
	}
}

// The speed goal ranks by how fast each proxy moves the transfer check's sizes (hiddify-app
// #2939): its balance group weighs the check's time, and the check is on for it whatever the
// user's switch, with a download large enough to measure, one proxy at a time. Other goals keep
// the user's check as set, and none without it.
func TestAutoModeSpeedTransferCheck(t *testing.T) {
	for _, tc := range []struct {
		settings    string
		weight      float64
		check       bool
		upload      int
		download    int
		candidates  int
		concurrency int
	}{
		{`{"default-proxy":"speed"}`, 1, true, 0, speedTransferMinDownload, speedTransferCandidates, 1},
		{`{"default-proxy":"speed","transfer-check":{"enable":true,"upload-bytes":32768,"download-bytes":32768}}`, 1, true, 32768, speedTransferMinDownload, speedTransferCandidates, 1},
		{`{"default-proxy":"speed","transfer-check":{"enable":false,"upload-bytes":32768,"download-bytes":1048576}}`, 1, true, 0, speedTransferMinDownload, speedTransferCandidates, 1},
		{`{"default-proxy":"speed","transfer-check":{"enable":true,"download-bytes":1048576}}`, 1, true, 0, 1048576, speedTransferCandidates, 1},
		{`{"default-proxy":"stable"}`, 0, false, 0, 0, 0, 0},
		{`{"default-proxy":"stable","transfer-check":{"enable":true,"upload-bytes":32768,"download-bytes":32768}}`, 0, true, 32768, 32768, transferCheckCandidates, 0},
	} {
		options := builtConfig(t, tc.settings, defaultLastProfile)
		if got := balanceGroup(t, options).TransferWeight; got != tc.weight {
			t.Errorf("%s: transfer weight %v, want %v", tc.settings, got, tc.weight)
		}
		check := options.Experimental.Monitoring.TransferCheck
		if (check != nil) != tc.check {
			t.Fatalf("%s: transfer check %v, want on %v", tc.settings, check, tc.check)
		}
		if check == nil {
			continue
		}
		if check.UploadBytes != tc.upload || check.DownloadBytes != tc.download || check.Candidates != tc.candidates || check.Concurrency != tc.concurrency || (check.Rest == speedTransferRest) != (tc.concurrency == 1) {
			t.Errorf("%s: check up %d down %d candidates %d concurrency %d rest %v, want %d %d %d %d", tc.settings,
				check.UploadBytes, check.DownloadBytes, check.Candidates, check.Concurrency, check.Rest, tc.upload, tc.download, tc.candidates, tc.concurrency)
		}
		if len(check.Endpoints) != 1 || check.Endpoints[0] != DefaultTransferCheckEndpoint {
			t.Errorf("%s: endpoints %v", tc.settings, check.Endpoints)
		}
	}
}

// messageProfile is a profile of proxies, each "tag server port".
func messageProfile(proxies ...string) string {
	var rows []string
	for _, proxy := range proxies {
		fields := strings.Fields(proxy)
		rows = append(rows, `{"type":"vless","tag":"`+fields[0]+`","server":"`+fields[1]+`","server_port":`+fields[2]+`,"uuid":"b831381d-6324-4d53-ad4f-8cda48b30811"}`)
	}
	return `{"outbounds":[` + strings.Join(rows, ",") + `]}`
}

// hiddify-app#3145: the traffic and days left, on 127.0.0.1:1 at the top of the subscription, were the first
// member of the automatic groups, which sent it the first connections.
func TestMessageRowsStayOutOfTheAutomaticGroups(t *testing.T) {
	const message, nowhere = "left 127.0.0.1 1", "days 0.0.0.0 443"
	const local, a, b = "local 127.0.0.1 1080", "a 203.0.113.1 443", "b 203.0.113.2 443"
	for name, tc := range map[string]struct {
		profile  string
		auto     []string // the members of the automatic groups; none: there is no such group
		selector []string
		first    string // what the selector starts on
	}{
		"messages first":         {messageProfile(message, nowhere, a, b), []string{"a", "b"}, []string{"lowest", "balance", "left", "days", "a", "b"}, "balance"},
		"a proxy of this device": {messageProfile(message, local, a), []string{"local", "a"}, []string{"lowest", "balance", "left", "local", "a"}, "balance"},
		"one server":             {messageProfile(message, a), nil, []string{"left", "a"}, "a"},
		"messages only":          {messageProfile(message, nowhere), nil, []string{"left", "days"}, "left"},
	} {
		t.Run(name, func(t *testing.T) {
			options := builtConfig(t, `{"default-proxy":"stable","chain-status":"off"}`, tc.profile)
			groups := 0
			for _, out := range options.Outbounds {
				switch group := out.Options.(type) {
				case *option.BalancerOutboundOptions:
					groups++
					require.Equal(t, tc.auto, []string(group.Outbounds), out.Tag)
				case *option.SelectorOutboundOptions:
					require.Equal(t, tc.first, group.Default.Tag)
				}
			}
			require.Equal(t, tc.auto != nil, groups == 2)
			require.Equal(t, tc.selector, selectorItems(options))
		})
	}
}

// A routing rule's group of proxies has them neither, though its filter matches their names.
func TestMessageRowsStayOutOfARulesProxies(t *testing.T) {
	options := builtConfig(t, `{"chain-status":"off","route-rule":{"rules":[{"list_order":0,"enabled":true,"name":"r","outbound":"proxy","proxy_filter":"nl","domain_suffix":["video.example"]}]}}`,
		messageProfile("nl-days 127.0.0.1 1", "nl1 203.0.113.1 443", "nl2 203.0.113.2 443"))
	groups := ruleProxyGroups(options)
	require.Len(t, groups, 1)
	require.Equal(t, []string{"nl1", "nl2"}, groups[0].members)
}

// Nor does the automatic group of a chain hop that takes its proxies from another profile.
func TestMessageRowsStayOutOfAHopsProxies(t *testing.T) {
	for name, tc := range map[string]struct {
		profile string
		auto    int
		first   string
	}{
		"two servers": {messageProfile("left 127.0.0.1 1", "a 203.0.113.1 443", "b 203.0.113.2 443"), 2, ""},
		"one server":  {messageProfile("left 127.0.0.1 1", "a 203.0.113.1 443"), 0, "a"},
	} {
		t.Run(name, func(t *testing.T) {
			var outbounds []option.Outbound
			var endpoints []option.Endpoint
			require.NoError(t, chainProfileHop(testContext(t), chainTestOptions(t, "{}"), ChainProfileOptions{Content: tc.profile}, ChainHopTag(ChainStatusExtraSecurity, ChainModeProfile), "",
				&outbounds, &endpoints, &map[string][]string{}))
			auto := 0
			for _, out := range outbounds {
				switch group := out.Options.(type) {
				case *option.BalancerOutboundOptions:
					auto = len(group.Outbounds)
				case *option.SelectorOutboundOptions:
					if tc.first != "" {
						require.Equal(t, tc.first, ChainTagDisplay(group.Default.Tag))
					}
				}
			}
			require.Equal(t, tc.auto, auto)
		})
	}
}

func TestConcurrentConnectionTestURLs(t *testing.T) {
	// Both addresses are blocked locally. Each build must keep just its own
	// probe and main outbound, even if another profile uses an extra hop.
	for _, tc := range []struct {
		name, address, chain, want string
	}{
		{"plain", "https://10.0.0.1/check", `"chain-status":"off"`, OutboundSelectTag},
		{"chain", "https://10.0.0.2/check", `"chain-status":"extra_security","extra-security":{"mode":"profile","profile":{"content":"{\"outbounds\":[{\"type\":\"socks\",\"tag\":\"hop\",\"server\":\"127.0.0.1\",\"server_port\":1080}]}"}}`, ChainHopTag(ChainStatusExtraSecurity, ChainModeProfile)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for range 5 {
				options := builtConfig(t, `{"enable-clash-api":true,"connection-test-url":"`+tc.address+`",`+tc.chain+`}`, chainTestProfile)
				require.Equal(t, []string{tc.address}, []string(options.Experimental.Monitoring.URLs))
				require.Equal(t, tc.want, options.Route.Final.Tag)
			}
		})
	}
}
