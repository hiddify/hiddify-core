package config

import (
	"slices"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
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
	} {
		for _, out := range builtConfig(t, tc.settings, defaultLastProfile).Outbounds {
			if out.Tag == OutboundSelectTag {
				if got := out.Options.(*option.SelectorOutboundOptions).Default; got != tc.want {
					t.Errorf("%s: select starts on %q, want %q", tc.settings, got, tc.want)
				}
			}
		}
	}
}
