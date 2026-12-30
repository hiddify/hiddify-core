package config

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/group/balancer"
	"github.com/sagernet/sing/common/json/badoption"
)

// The goal-based modes of HiddifyOptions.DefaultProxy, beside lowest and first (hiddify-app
// #2522). Each is a setting of the balance group, which the select group then starts on; the user
// sees the goal, not the strategy:
//   - stable: the fastest member when chosen, kept while it answers, left only when it fails;
//   - spread: three members by the sticky pool, each site and app staying on one of them;
//   - first-alive: the first member in profile order that works (its §default§ one first),
//     kept until it fails;
//   - gaming: the member with the lowest delay plus twice its jitter, which the monitoring then
//     measures; tested every minute unless the user chose another interval (the app's default);
//   - streaming: delay plus jitter, and a member must be faster by 30% to take over;
//   - speed: the member that moves the transfer check's sizes fastest (delay plus the time its
//     transfers took), the check turned on for it, one proxy at a time; a member must be faster
//     by 30% to take over (hiddify-app #2939).
//
// "balance", the old default, is spread; "lowest", or none, starts on the lowest group.
const (
	DefaultProxyBalance    = "balance"
	DefaultProxyStable     = "stable"
	DefaultProxySpread     = "spread"
	DefaultProxyFirstAlive = "first-alive"
	DefaultProxyGaming     = "gaming"
	DefaultProxyStreaming  = "streaming"
	DefaultProxySpeed      = "speed"
)

// startsOnBalance says whether the select group starts on the balance group for the mode.
func startsOnBalance(mode string) bool {
	switch mode {
	case DefaultProxyBalance, DefaultProxyStable, DefaultProxySpread, DefaultProxyFirstAlive, DefaultProxyGaming, DefaultProxyStreaming, DefaultProxySpeed:
		return true
	}
	return false
}

// measuresJitter says whether the mode ranks by jitter, so the monitoring has to measure it.
// Only then: it costs a connection and a few requests per test of every proxy.
func measuresJitter(mode string) bool {
	return mode == DefaultProxyGaming || mode == DefaultProxyStreaming
}

// DefaultTransferCheckEndpoint is the transfer check's endpoint when the user sets none: the
// speed test the core's own speed test uses (hcore speedtest.go).
const DefaultTransferCheckEndpoint = "https://speed.cloudflare.com"

// The transfer check's number of proxies checked and its timeout, set here rather than left to the
// fork's defaults: the four fastest of each group and its selection, 10s each, small enough to run
// after every cycle.
const (
	transferCheckCandidates = 4
	transferCheckTimeout    = 10 * time.Second
)

// The speed goal's transfer check: a download of at least 512 KiB, as a smaller one ends before
// the path's speed shows (a few round trips at any speed), through the six fastest proxies by
// ping of each group and its selection, one at a time so they do not share the device's
// bandwidth. 512 KiB in the 10s timeout is about 0.4 Mbps: a slower proxy fails the check.
//
// After each of them the line is the user's for twice as long as it took. They ran one right after the other,
// after every cycle: on a line of 2 Mbps for 25 seconds, half of it theirs, and a video stopped six times
// at every check (hiddify-app #3178).
const (
	speedTransferMinDownload = 512 << 10
	speedTransferCandidates  = 6
	speedTransferRest        = 2
)

// transferCheck is the monitoring's transfer check for the user's setting (the app's "select by
// real speed test") and the auto select mode; nil when off, or when it moves nothing either way.
// The sizes are the user's: up to 128 KiB each in the app, 0 for a direction not checked; a path
// that throttles a stream after its first kilobytes stalls on them. The speed goal ranks by the
// check's times, so it turns the check on whatever the setting, with a download of at least
// speedTransferMinDownload, and the setting's upload when it is on.
//
// An endpoint that is not an http or https URL (empty, or typed without its scheme) is left out:
// every transfer through it fails, which reads as an endpoint that is down, so the check, turned
// on, would say nothing and nothing would tell the user.
func transferCheck(setting TransferCheckOptions, mode string) *option.TransferCheckOptions {
	upload, download := 0, 0
	if setting.Enable {
		upload, download = max(setting.UploadBytes, 0), max(setting.DownloadBytes, 0)
	}
	speed := mode == DefaultProxySpeed
	if speed {
		download = max(download, speedTransferMinDownload)
	}
	if upload == 0 && download == 0 {
		return nil
	}
	endpoints := make([]string, 0, len(setting.Endpoints))
	for _, endpoint := range setting.Endpoints {
		endpoint = strings.TrimSpace(endpoint)
		if parsed, err := url.Parse(endpoint); err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != "" {
			endpoints = append(endpoints, endpoint)
		}
	}
	if len(endpoints) == 0 {
		endpoints = []string{DefaultTransferCheckEndpoint}
	}
	check := &option.TransferCheckOptions{
		Endpoints:     endpoints,
		UploadBytes:   upload,
		DownloadBytes: download,
		Candidates:    transferCheckCandidates,
		Timeout:       badoption.Duration(transferCheckTimeout),
	}
	if speed {
		check.Candidates = speedTransferCandidates
		check.Concurrency = 1
		check.Rest = speedTransferRest
	}
	return check
}

// balanceGroupOptions are the options of the balance group for the mode, over the members tags.
// With lowest or first the group is still there to pick by hand, as spread. A balancer-strategy a
// subscription sets (round-robin, consistent-hashing, sticky-sessions, ...) is the advanced choice
// and replaces spread's pool.
func balanceGroupOptions(opt *HiddifyOptions, tags []string) *option.BalancerOutboundOptions {
	options := &option.BalancerOutboundOptions{
		Outbounds:                 tags,
		InterruptExistConnections: true,
		FailoverDelay:             BalancerFailoverDelay,
		FailoverMembers:           BalancerFailoverMembers,
		FailoverInvalidAfter:      BalancerFailoverInvalidAfter,
		SiteFailures:              BalancerSiteFailures,
	}
	mode := opt.DefaultProxy
	strategy := subscriptionStrategy(opt.BalancerStrategy)
	if strategy == DefaultProxyFirstAlive {
		// a subscription's first-alive is the mode of that name where a strategy applies
		if mode != DefaultProxyStable && mode != DefaultProxyGaming && mode != DefaultProxyStreaming && mode != DefaultProxySpeed {
			mode = DefaultProxyFirstAlive
		}
		strategy = ""
	}
	switch mode {
	case DefaultProxyStable:
		options.Strategy = balancer.StrategyLowestDelay
		options.Tolerance = BalancerTolerance
		options.ToleranceRatio = 1 // no member is faster by all of the selected one's delay
	case DefaultProxyFirstAlive:
		options.Strategy = balancer.StrategyPool
		options.Pool = 1 // no tolerance: the slot keeps the first member that works
		options.Outbounds = defaultFirst(tags)
	case DefaultProxyGaming:
		options.Strategy = balancer.StrategyLowestDelay
		options.Tolerance = BalancerTolerance
		options.ToleranceRatio = BalancerToleranceRatio
		options.JitterWeight = 2
	case DefaultProxyStreaming:
		options.Strategy = balancer.StrategyLowestDelay
		options.Tolerance = BalancerTolerance
		options.ToleranceRatio = 0.3
		options.JitterWeight = 1
	case DefaultProxySpeed:
		options.Strategy = balancer.StrategyLowestDelay
		options.Tolerance = BalancerTolerance
		options.ToleranceRatio = 0.3 // transfer times swing more than pings: a member must be clearly faster
		options.TransferWeight = 1   // delay plus the time the transfer check took: the fastest carrier wins
	default:
		if strategy != "" {
			options.Strategy = strategy
			options.DelayAcceptableRatio = 2
			// no tolerance: it is lowest-delay's, and the pool reads it too, and with it a faster
			// member outside would take a slot, moving its sticky keys
			break
		}
		// the three slots go to working members, and one is left for another only when that
		// one is faster by half its delay: a slot that moves takes its sites along
		options.Strategy = balancer.StrategyPool
		options.Tolerance = BalancerTolerance
		options.ToleranceRatio = 0.5
	}
	return options
}

// subscriptionStrategy is the balancer-strategy a subscription sets, as the balance group takes
// it: one of the balancer's strategies, first-alive for that mode (as other cores name it, and
// hiddify-app #2502), or "" for none. The value is the subscription's, not ours: a name the
// balancer does not know, from another core's dialect or a typo, is left out rather than stop the
// whole config with "unknown load balance strategy".
func subscriptionStrategy(strategy string) string {
	switch strategy {
	case balancer.StrategyRoundRobin, balancer.StrategyConsistentHashing, balancer.StrategyStickySessions,
		balancer.StrategyLowestDelay, balancer.StrategyPool:
		return strategy
	case "roundRobin":
		return balancer.StrategyRoundRobin
	case "consistentHashing":
		return balancer.StrategyConsistentHashing
	case "stickySessions":
		return balancer.StrategyStickySessions
	case "lowestDelay", "leastPing":
		return balancer.StrategyLowestDelay
	case DefaultProxyFirstAlive, "firstAlive":
		return DefaultProxyFirstAlive
	}
	return ""
}

// defaultFirst puts the profile's §default§ proxy first, for first-alive, as the select group
// starts on it with first.
func defaultFirst(tags []string) []string {
	index := slices.IndexFunc(tags, func(tag string) bool { return strings.Contains(tag, "§default§") })
	if index <= 0 {
		return tags
	}
	ordered := append([]string{tags[index]}, tags[:index]...)
	return append(ordered, tags[index+1:]...)
}
