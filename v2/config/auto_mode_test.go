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
		if check.UploadBytes != tc.upload || check.DownloadBytes != tc.download || check.Candidates != tc.candidates || check.Concurrency != tc.concurrency {
			t.Errorf("%s: check up %d down %d candidates %d concurrency %d, want %d %d %d %d", tc.settings,
				check.UploadBytes, check.DownloadBytes, check.Candidates, check.Concurrency, tc.upload, tc.download, tc.candidates, tc.concurrency)
		}
		if len(check.Endpoints) != 1 || check.Endpoints[0] != DefaultTransferCheckEndpoint {
			t.Errorf("%s: endpoints %v", tc.settings, check.Endpoints)
		}
	}
}
