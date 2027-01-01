package config

import (
	context "context"
	"encoding/base64"
	"fmt"
	"math/rand"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	sync "sync"
	"time"

	C "github.com/sagernet/sing-box/constant"
	sdns "github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	"github.com/sagernet/sing/common/byteformats"
	"github.com/sagernet/sing/common/json/badoption"
)

// A balancer's member takes the selection when faster by more than the larger of the two: a
// share of the selected member's delay (100 ms is left for 60 ms, not for 90 ms), with a floor
// against the jitter of close pings (25 ms is not left for 22 ms). An absolute 100 ms kept a
// 59 ms member over a 25 ms one.
const (
	BalancerTolerance      uint16 = 30
	BalancerToleranceRatio        = 0.2
)

// A connection its server did not open within this is tried through the next best server too: a
// server gone silent held each connection for its handshake's 15 s, and videos stopped (hiddify-app
// #3052). Long enough for a slow network, so a server that works is seldom doubled.
const BalancerFailoverDelay = badoption.Duration(4 * time.Second)

// A connection has this many servers to open through, its own and the next best ones; keep top
// keeps as many running for the automatic groups (keepTopSpare).
const BalancerFailoverMembers = 3

// A server that failed this many connections in a row that the next one then carried is tested again in
// the background with the sites that failed. Only if that test fails do new connections go to the others,
// for a while (10 minutes), whatever its pings say. They do as well when it lost this many of its last
// connections, four times as many, now and then: no test finds a server that carries the others (hiddify-app
// #3128).
const BalancerFailoverInvalidAfter = 5

// A site that failed this many times in a row through its server, which itself works, goes through
// another one for a while: some sites are blocked at one server's exit, and an app tried the same
// server 26 times (hiddify-app #3052). One failure may be chance.
const BalancerSiteFailures = 2

const (
	DNSRemoteTag         = "dns-remote"
	DNSRemoteTagFallback = "dns-remote-fallback"
	DNSLocalTag          = "dns-local"
	DNSStaticTag         = "dns-static"
	DNSDirectTag         = "dns-direct"
	DNSRemoteNoWarpTag   = "dns-remote-no-warp"
	// DNSBlockTag        = "dns-block"
	DNSFakeTag         = "dns-fake"
	DNSTricksDirectTag = "dns-trick-direct"
	// DNSMultiDirectTag  = "dns-multi-direct"
	// DNSMultiRemoteTag  = "dns-multi-remote"
	// sequential groups (selected server, its TCP/TLS variants, then a fallback resolver);
	// all DNS rules and the DNS final use these
	DNSMultiDirectTag = "dns-direct-group"
	DNSMultiRemoteTag = "dns-remote-group"
	// the hosts of the URL tests: the direct and the remote servers asked at once (see setDns)
	DNSTestTag = "dns-test-group"
	// DoH on 443 through the profile alone (past the extra security hop): the remote group's last resort
	DNSRemoteViaProfileTag = "dns-remote-via-profile"
	// DNSHopTag is the user's remote server past the extra security hop, for the hop's own name
	DNSHopTag = "dns-hop"

	OutboundDirectTag = "direct §hide§"
	OutboundBypassTag = "bypass §hide§"
	// OutboundBlockTag          = "block §hide§"
	OutboundSelectTag         = "select"
	OutboundURLTestTag        = "lowest"
	OutboundRoundRobinTag     = "balance"
	OutboundDirectFragmentTag = "direct-fragment §hide§"

	InboundTUNTag   = "tun-in"
	InboundMixedTag = "mixed-in"
	// the LAN sharing port, apart from this device's own (proxyListeners)
	InboundLanSharingTag = "lan-sharing-in"
	InboundTProxy        = "tproxy-in"
	InboundRedirect      = "redirect-in"
	InboundDirectTag     = "dns-in"
)

var (
	// Deprecated: read the built configuration instead. A build no longer changes this default.
	OutboundMainDetour       = OutboundSelectTag
	OutboundWARPConfigDetour = OutboundDirectFragmentTag
	PredefinedOutboundTags   = []string{OutboundDirectTag, OutboundBypassTag, OutboundSelectTag, OutboundURLTestTag, OutboundRoundRobinTag, OutboundDirectFragmentTag, ChainExtraSecurityTag, ChainUnblockerTag}
)

// TODO include selectors
func BuildConfig(ctx context.Context, hopts *HiddifyOptions, inputOpt *ReadOptions) (*option.Options, error) {
	ipv6Only := !hostHasIPv4()
	hopts = forIPv6OnlyHost(hopts, ipv6Only)
	hopts, err := forRouterMode(hopts)
	if err != nil {
		return nil, err
	}

	input, err := ReadSingOptions(ctx, inputOpt)
	if err != nil {
		return nil, err
	}
	hopts = forTailnet(hopts, input)

	var options option.Options
	if hopts.EnableFullConfig {
		options.Inbounds = input.Inbounds
		options.DNS = input.DNS
		options.Route = input.Route
	}

	setExperimental(&options, hopts)
	declareIPv6FromInput(&options, input)

	setLog(&options, hopts)
	setCertificateStore(&options, input, hopts)
	if err := setInbound(&options, hopts); err != nil {
		return nil, err
	}
	staticIPs := make(map[string][]string)
	// staticIPs["api.cloudflareclient.com"] = []string{"104.16.192.82", "2606:4700::6810:1854", getRandomWarpIP()}
	setNTP(&options, hopts)
	if err := setOutbounds(ctx, &options, input, inputOpt.Helpers, hopts, &staticIPs); err != nil {
		return nil, err
	}
	KeepInItsPlace(ctx, &options)
	if err := setDns(&options, hopts, &staticIPs); err != nil {
		return nil, err
	}

	if err := addPanel(&options, hopts); err != nil {
		return nil, err
	}
	if err := setRoutingOptions(&options, hopts); err != nil {
		return nil, err
	}
	if ipv6Only {
		useIPv6Resolvers(&options)
	}

	return &options, nil
}

// declareIPv6FromInput passes the links' IPv6 declarations (ray2sing, a link's ipv6=1 or ipv6=0)
// to the monitoring, which takes them as known from the start.
func declareIPv6FromInput(options *option.Options, input *option.Options) {
	if input == nil || input.Experimental == nil || input.Experimental.Monitoring == nil || len(input.Experimental.Monitoring.IPv6Declared) == 0 {
		return
	}
	if options.Experimental == nil || options.Experimental.Monitoring == nil {
		return
	}
	options.Experimental.Monitoring.IPv6Declared = input.Experimental.Monitoring.IPv6Declared
}

// dialDetour maps the built-in empty direct outbounds to "" (dial directly),
// since sing-box rejects a detour to an empty direct outbound.
func dialDetour(tag string) string {
	if tag == OutboundDirectTag || tag == OutboundDirectFragmentTag {
		return ""
	}
	return tag
}

// setNTP corrects a wrong device clock, which Shadowsocks 2022 and VMess servers refuse.
// In the background: an unreachable time server held up every start by 30 seconds. The
// core dials the servers directly, and keeps the correction in the cache file for the next start.
func setNTP(options *option.Options, hopt *HiddifyOptions) {
	if !hopt.EnableNTP {
		return
	}
	options.NTP = &option.NTPOptions{
		Enabled:       true,
		Background:    true,
		ServerOptions: option.ServerOptions{ServerPort: 123, Server: "time.apple.com"},
		// the address of time.cloudflare.com needs no DNS
		FallbackServers: []string{"time.cloudflare.com", "162.159.200.1", "ntp.aliyun.com"},
		Interval:        badoption.Duration(12 * time.Hour),
	}
}

func getHostnameIfNotIP(inp string) (string, error) {
	if inp == "" {
		return "", fmt.Errorf("empty hostname: %s", inp)
	}
	if net.ParseIP(strings.Trim(inp, "[]")) == nil {
		inp2 := inp
		if !strings.Contains(inp, "://") {
			inp2 = "http://" + inp
		}
		u, err := url.Parse(inp2)
		if err != nil {
			return inp, nil
		}
		if net.ParseIP(strings.Trim(u.Host, "[]")) == nil {
			return u.Host, nil
		}
	}
	return "", fmt.Errorf("not a hostname: %s", inp)
}

func isDNSOutbound(out option.Outbound) bool {
	if out.Type == C.TypeDNS {
		return true
	}
	invalid, ok := out.Options.(*option.HInvalidOptions)
	return ok && invalid.OriginalType == C.TypeDNS // a placeholder, which must not end up as a selectable proxy
}

func setOutbounds(ctx context.Context, options *option.Options, input *option.Options, helpers map[string]bool, opt *HiddifyOptions, staticIPs *map[string][]string) error {
	var outbounds []option.Outbound
	var endpoints []option.Endpoint
	var tags []string
	// balancerTags are the tags the "lowest" and "balance" groups pick from: every selectable one
	// but a plain direct and a message of the panel (isMessageOutbound), which only the select group
	// offers
	var balancerTags []string
	chainPsiphon := chainUsesPsiphon(opt)
	keptPsiphon := ""
	removedPsiphon := map[string]bool{}
	withoutProfileResolvers(input)
	withoutWay := settleDetours(input)
	wantedPsiphon := firstVisiblePsiphon(input.Outbounds, helpers) // empty: the first Psiphon, hidden or not
	for _, out := range input.Outbounds {

		if isLeftOutbound(out) || withoutWay[out.Tag] {
			continue
		}
		// read before patching: the app's own fragment setting would make every direct look
		// fragmented
		plainDirect := isPlainDirect(out)
		outbound, err := patchOutbound(out, *opt, staticIPs)
		if err != nil {
			return err
		}
		out = *outbound

		// Psiphon runs as one instance per process: a Psiphon chain hop replaces every
		// Psiphon of the profile, otherwise only the first one is kept: the first proxy the
		// user sees, so a hidden handshake_via helper does not take its place
		if out.Type == C.TypePsiphon {
			if chainPsiphon || keptPsiphon != "" || (wantedPsiphon != "" && out.Tag != wantedPsiphon) {
				removedPsiphon[out.Tag] = true
				continue
			}
			keptPsiphon = out.Tag
		}
		if !strings.Contains(out.Tag, "§hide§") && !helpers[out.Tag] {
			tags = append(tags, out.Tag)
			if !plainDirect && !isMessageOutbound(out) {
				balancerTags = append(balancerTags, out.Tag)
			}
		}
		outbounds = append(outbounds, out)
	}

	for _, end := range input.Endpoints {
		if contains(PredefinedOutboundTags, end.Tag) {
			continue
		}
		if withoutWay[end.Tag] {
			continue
		}
		out, err := patchEndpoint(&end, *opt, staticIPs)
		if err != nil {
			return err
		}

		// a Tailscale endpoint without an exit node only reaches the tailnet: routed to, not picked
		// (see tailnet.go)
		if isProxyEndpoint(*out) && !strings.Contains(out.Tag, "§hide§") && !helpers[out.Tag] {
			tags = append(tags, out.Tag)
			if !isMessageEndpoint(*out) {
				balancerTags = append(balancerTags, out.Tag)
			}
		}

		endpoints = append(endpoints, *out)
	}
	redirectRemovedPsiphon(outbounds, endpoints, removedPsiphon, keptPsiphon)
	if err := setChainHop(ctx, opt, &outbounds, &endpoints, staticIPs); err != nil {
		return err
	}
	proxies := withLegs(outbounds) // the steps below change the options of each
	psiphonKeepServer(proxies, *opt)
	fitWireGuardInWireGuard(endpoints)
	warpBehindDetour(proxies, endpoints)
	noiseForFixedWarpServer(endpoints)
	checkWarpMasqueData(endpoints)
	openVPNExitNotify(endpoints)
	// before the engine choice: a spoof needs Go's or uTLS's TLS
	patchOutboundsTLSSpoof(proxies, *opt)
	systemEngine := ""
	if opt.UseSystemTLSEngine == nil || *opt.UseSystemTLSEngine {
		systemEngine = usableTLSEngine()
	}
	chooseTLSEngines(proxies, systemEngine)
	if len(opt.ConnectionTestUrls) == 0 {
		opt.ConnectionTestUrls = []string{opt.ConnectionTestUrl, "https://www.google.com/generate_204", "http://captive.apple.com/generate_204", "https://cp.cloudflare.com"}
		if isBlockedConnectionTestUrl(opt.ConnectionTestUrl) {
			opt.ConnectionTestUrls = []string{opt.ConnectionTestUrl}
		}
	}
	// urlTest := option.Outbound{
	// 	Type: C.TypeURLTest,
	// 	Tag:  OutboundURLTestTag,
	// 	Options: &option.URLTestOutboundOptions{
	// 		Outbounds: tags,
	// 		URL:       opt.ConnectionTestUrl,
	// 		URLs:      opt.ConnectionTestUrls,
	// 		Interval:  badoption.Duration(opt.URLTestInterval.Duration()),
	// 		// IdleTimeout: badoption.Duration(opt.URLTestIdleTimeout.Duration()),
	// 		Tolerance:                 1,
	// 		IdleTimeout:               badoption.Duration(opt.URLTestInterval.Duration().Nanoseconds() * 3),
	// 		InterruptExistConnections: true,
	// 	},
	// }
	urlTest := option.Outbound{
		Type: C.TypeBalancer,
		Tag:  OutboundURLTestTag,
		Options: &option.BalancerOutboundOptions{
			Outbounds:            balancerTags,
			Strategy:             "lowest-delay",
			DelayAcceptableRatio: 2,
			// URL:       opt.ConnectionTestUrl,
			// URLs:      opt.ConnectionTestUrls,
			// Interval:  badoption.Duration(opt.URLTestInterval.Duration()),
			// IdleTimeout: badoption.Duration(opt.URLTestIdleTimeout.Duration()),
			Tolerance:            BalancerTolerance,
			ToleranceRatio:       BalancerToleranceRatio,
			FailoverDelay:        BalancerFailoverDelay,
			FailoverMembers:      BalancerFailoverMembers,
			FailoverInvalidAfter: BalancerFailoverInvalidAfter,
			SiteFailures:         BalancerSiteFailures,
			// IdleTimeout:               badoption.Duration(opt.URLTestInterval.Duration().Nanoseconds() * 3),
			InterruptExistConnections: true,
		},
	}

	balancer := option.Outbound{
		Type:    C.TypeBalancer,
		Tag:     OutboundRoundRobinTag,
		Options: balanceGroupOptions(opt, balancerTags), // the user's goal, see auto_mode.go
	}
	if len(tags) == 0 {
		if tailnetTag(endpoints) != "" {
			return fmt.Errorf("profile has no usable outbound: its Tailscale endpoint has no exit_node, so it reaches only the tailnet; add a proxy or set exit_node")
		}
		return fmt.Errorf("profile has no usable outbound")
	}
	defaultSelect := tags[0]
	if len(balancerTags) > 0 {
		defaultSelect = balancerTags[0]
	}

	for _, tag := range tags {
		if strings.Contains(tag, "§default§") {
			defaultSelect = tag // the whole tag: the selector does not start with a default it does not have
			break
		}
	}

	selectorTags := tags
	if len(balancerTags) > 1 {
		outbounds = append([]option.Outbound{balancer, urlTest}, outbounds...)
		selectorTags = append([]string{urlTest.Tag, balancer.Tag}, selectorTags...)
		switch {
		case opt.DefaultProxy == DefaultProxyFirst:
		case startsOnBalance(opt.DefaultProxy):
			defaultSelect = balancer.Tag
		default: // lowest, and none: the fastest proxy (#2522: the round-robin balancer was the default)
			defaultSelect = urlTest.Tag
		}
	}
	selector := option.Outbound{
		Type: C.TypeSelector,
		Tag:  OutboundSelectTag,
		Options: &option.SelectorOutboundOptions{
			Outbounds:                 option.OutboundReferences(selectorTags...),
			Default:                   option.OutboundReference{Tag: defaultSelect},
			InterruptExistConnections: true,
		},
	}
	outbounds = append([]option.Outbound{selector}, outbounds...)

	options.Endpoints = endpoints
	options.Outbounds = append(
		outbounds,
		[]option.Outbound{
			{
				Tag:     OutboundDirectTag,
				Type:    C.TypeDirect,
				Options: &option.DirectOutboundOptions{},
			},
			{
				Tag:  OutboundDirectFragmentTag,
				Type: C.TypeDirect,
				Options: &option.DirectOutboundOptions{
					DialerOptions: option.DialerOptions{
						AbstractDialerOptions: option.AbstractDialerOptions{
							TCPFastOpen: false,
						},
						TLSFragment: opt.TLSTricks.TLSFragment(),
					},
				},
			},
		}...,
	)

	return nil
}

func isBlockedConnectionTestUrl(d string) bool {
	u, err := url.Parse(d)
	if err != nil {
		return false
	}
	return isBlockedDomain(u.Host)
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func setExperimental(options *option.Options, hopt *HiddifyOptions) {
	if len(hopt.ConnectionTestUrls) == 0 {
		hopt.ConnectionTestUrls = []string{hopt.ConnectionTestUrl, "http://captive.apple.com/generate_204", "https://cp.cloudflare.com", "https://google.com/generate_204"}
		if isBlockedConnectionTestUrl(hopt.ConnectionTestUrl) {
			hopt.ConnectionTestUrls = []string{hopt.ConnectionTestUrl}
		}
	}
	if hopt.EnableClashApi {
		if hopt.ClashApiSecret == "" {
			hopt.ClashApiSecret = defaultClashApiSecret()
		}
		options.Experimental = &option.ExperimentalOptions{
			UnifiedDelay: &option.UnifiedDelayOptions{
				Enabled: true,
			},
			ClashAPI: &option.ClashAPIOptions{
				ExternalController: fmt.Sprintf("%s:%d", "127.0.0.1", hopt.ClashApiPort),
				Secret:             hopt.ClashApiSecret,
			},

			CacheFile: &option.CacheFileOptions{
				Enabled: true, // WARP and MASQUE devices are stored by default
				Path:    "data/clash.db",
				// The apps keep the fake IPs they were given for the answer's TTL, across a
				// restart of the core. Kept only in memory, the mappings were gone after one:
				// every connection to an address handed out before failed with "missing fakeip
				// record", and allocation started again from the first address, so an address
				// an app still held could now stand for another domain.
				StoreFakeIP: hopt.EnableFakeDNS,
			},

			Monitoring: &option.MonitoringOptions{
				URLs:      hopt.ConnectionTestUrls,
				IpInfoURL: hopt.IpInfoUrl,
				// each proxy's IPv6 is verified once at its URL test, with the same test URL over
				// IPv6, when the apps get IPv6 at all (see ipv6ForClients)
				VerifyIPv6: ipv6ForClients(hopt.IPv6Mode),
				// gaming and streaming rank by jitter, measured only for them; speed by the transfer check
				MeasureJitter:  measuresJitter(hopt.DefaultProxy),
				TransferCheck:  transferCheck(hopt.TransferCheck, hopt.DefaultProxy),
				Interval:       badoption.Duration(hopt.URLTestInterval.Duration()),
				DebounceWindow: badoption.Duration(time.Millisecond * 500),
				IdleTimeout:    badoption.Duration(hopt.URLTestInterval.Duration().Nanoseconds() * 3),
				// failed connections have a proxy tested at most this often: each used to ask for a ping
				RetestGap: badoption.Duration(30 * time.Second),
				// which proxies worked in the other profiles is kept across a change of profile: enough
				// for several subscriptions, and small enough to save with every pick (hiddify-app #3149)
				Remembered: rememberedResults(C.IsIos),
				// a proxy that answered its last test but whose connections to 5 sites fail within 30s
				// (do not open, or get no answer) is tested with those sites (at most every 30s), and
				// sites not known to work with other proxies too, so the groups leave a dead server in
				// seconds instead of at the next interval; no ping, which a server closing every
				// connection passes (hiddify-app #2991)
				FailureCheck: &option.FailureCheckOptions{
					Failures:    5,
					Window:      badoption.Duration(30 * time.Second),
					MinInterval: badoption.Duration(30 * time.Second),
				},
			},
		}
	}
	setProcs(options)
}

// setProcs lets the core run on as few Go processors as its load needs (one, most of the time)
// instead of one for every CPU core: with spare processors the runtime wakes a thread for each
// packet a goroutine hands to the next, and on a tunnel that is most of the CPU the core uses.
// A download through QUIC, WireGuard or OpenVPN takes about half the CPU with it, at the same
// speed. See adaptive-processors in the hiddify-sing-box docs.
func setProcs(options *option.Options) {
	if options.Experimental == nil {
		options.Experimental = &option.ExperimentalOptions{}
	}
	if options.Experimental.Debug == nil {
		options.Experimental.Debug = &option.DebugOptions{}
	}
	if options.Experimental.Debug.Procs == nil {
		options.Experimental.Debug.Procs = &option.HProcsOptions{Enabled: true}
	}
}

// maxLogSize is the most the core's log files take on the device together: sing-box gives every run
// a file of its own and keeps the last keptLogs of them zipped, for a diagnostics report.
const (
	maxLogSize = 10_000_000
	keptLogs   = 3
)

func setLog(options *option.Options, opt *HiddifyOptions) {
	maxSize := new(byteformats.MemoryBytes)
	common.Must(maxSize.UnmarshalJSON([]byte(strconv.Itoa(maxLogSize))))
	options.Log = &option.LogOptions{
		Level:    opt.LogLevel,
		Output:   opt.LogFile,
		Disabled: false,
		// a report of a night is read next to the app's and the extension's logs, which have times (hiddify-app#3198)
		Timestamp:    true,
		DisableColor: true,

		OutputMaxSize: maxSize,
		OutputKeep:    keptLogs,
	}
}

// iosMaxTunMTU is the largest MTU of an iOS network extension's TUN: above it (4096 less the
// utun headroom) iOS slows the TUN down, and sing-box picks it when none is set.
const iosMaxTunMTU = 4064

// tunMTU is the TUN's MTU for the app's setting. On iOS a larger one gives way to sing-box's 4064,
// as sing-box for Apple runs: the app's default of 9000 was slow there, and each packet buffer of
// the network extension, which iOS holds to 50 MB, was twice as large.
func tunMTU(mtu uint32) uint32 {
	return tunMTUOn(C.IsIos, mtu)
}

func tunMTUOn(ios bool, mtu uint32) uint32 {
	if ios && mtu > iosMaxTunMTU {
		return 0
	}
	return mtu
}

// kernelHasIPv6 says whether the kernel has IPv6 sockets at all (unkernel's has none, nor Linux
// booted with ipv6.disable=1). Unlike isIPv6Supported it does not need IPv6 on loopback.
func kernelHasIPv6() bool {
	if C.IsIos || C.IsDarwin {
		return true
	}
	conn, err := net.ListenPacket("udp6", "[::]:0")
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// isIPv6Supported says whether this host can listen on IPv6 loopback. It opens a socket there:
// resolving "::1" only parses the address, so it said yes on a kernel without IPv6 (unkernel's,
// or Linux booted with ipv6.disable=1), and the ::1 listener then failed the whole start with
// "address family not supported by protocol".
func isIPv6Supported() bool {
	if C.IsIos || C.IsDarwin {
		return true
	}
	listener, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

// dnsStrategy is the strategy of a DNS rule: the explicit setting when there is one, else what
// the IPv6 mode asks. Neither ever becomes ipv4_only or ipv6_only: the core's own lookups then
// favour one family, but a client still gets both A and AAAA, and a config whose server has only
// the other family still routes (hiddify-app #2307, #2420 are about IPv6-first sites on proxies
// without IPv6; the mode used to reach only the local listeners).
func dnsStrategy(explicit, ipv6Mode option.DomainStrategy) option.DomainStrategy {
	strategy := explicit
	if strategy == option.DomainStrategy(C.DomainStrategyAsIS) {
		strategy = ipv6Mode
	}
	switch strategy {
	case option.DomainStrategy(C.DomainStrategyIPv4Only):
		return option.DomainStrategy(C.DomainStrategyPreferIPv4)
	case option.DomainStrategy(C.DomainStrategyIPv6Only):
		return option.DomainStrategy(C.DomainStrategyPreferIPv6)
	}
	return strategy
}

// ipv6ForClients says whether the apps on the device get IPv6 at all: AAAA answers, and IPv6
// connections through the proxy. Off unless the IPv6 mode turns it on (the user, or a
// subscription's ipv6-mode header): most proxies' exits have no IPv6, and a proxy accepts an
// IPv6 connection and then closes it, which a browser shows as a dead site and never retries over
// IPv4 (hiddify-app #2307, #2420). On, IPv6 goes only through a proxy found carrying it: the
// monitoring verifies each proxy once at its URL test (verify_ipv6), the router carries over IPv4
// a connection the proxy cannot (ipv6_fallback) and learns from it, and the DNS and route rules
// (ipv6_by_outbound, ipv6_unavailable_via) keep IPv6 away from a proxy found without. The core's
// own lookups (the proxy's address, the test URLs) use both families either way, by dnsStrategy.
func ipv6ForClients(ipv6Mode option.DomainStrategy) bool {
	switch ipv6Mode {
	case option.DomainStrategy(C.DomainStrategyPreferIPv4), option.DomainStrategy(C.DomainStrategyPreferIPv6), option.DomainStrategy(C.DomainStrategyIPv6Only):
		return true
	}
	return false
}

// ipv6ByOutbound names the outbound whose IPv6, as the monitoring knows it, limits a DNS rule's
// AAAA answers: the detour the rule's traffic takes, when the apps get IPv6 at all.
func ipv6ByOutbound(hopt *HiddifyOptions, detour string) string {
	if !ipv6ForClients(hopt.IPv6Mode) {
		return ""
	}
	return detour
}

// clientDNSStrategy is the strategy of a DNS rule that answers the apps: ipv4_only unless the
// IPv6 mode turns IPv6 on (then the mode's preference, see dnsStrategy), or the explicit setting
// names IPv6 itself, which is kept as asked.
func clientDNSStrategy(explicit, ipv6Mode option.DomainStrategy) option.DomainStrategy {
	switch explicit {
	case option.DomainStrategy(C.DomainStrategyPreferIPv6), option.DomainStrategy(C.DomainStrategyIPv6Only):
		return explicit
	}
	if !ipv6ForClients(ipv6Mode) {
		return option.DomainStrategy(C.DomainStrategyIPv4Only)
	}
	return dnsStrategy(explicit, ipv6Mode)
}

// shouldEnableIPv6 says whether the local listeners also bind IPv6: whenever the host has it. The
// IPv6 mode is a preference between the families, never a switch; it used to leave ::1 unbound.
func shouldEnableIPv6() bool {
	return hostHasIPv6Loopback()
}

// hostHasIPv6Loopback and hostHasIPv6 ask this host; tests set them to build for a host with or
// without IPv6.
var (
	hostHasIPv6Loopback = isIPv6Supported
	hostHasIPv6         = kernelHasIPv6
)

func setInbound(options *option.Options, hopt *HiddifyOptions) error {
	ipv6Enable := shouldEnableIPv6()
	if hopt.EnableTun {
		// Left out of the TUN's routes: sing-tun subtracts them (and with auto_redirect skips them
		// in nftables, for a router's whole network too), and the platform tunnels (Android,
		// Apple's Network Extension) get them as excluded routes.
		routeExclude, err := tunRouteExcludeAddress(hopt)
		if err != nil {
			return err
		}
		opts := option.TunInboundOptions{
			Stack:       TunStack(hopt.TUNStack),
			MTU:         tunMTU(hopt.MTU),
			AutoRoute:   true,
			StrictRoute: hopt.StrictRoute,
			// nftables routing on Linux, with pre-matching through nfqueue: better routing and
			// performance than the TUN alone, and no conflict with Docker bridges. Left out where it
			// cannot run, and after a start it made fail (see AutoRedirectFailed). Router mode
			// always asks for it (see router_mode.go).
			AutoRedirect:        tunAutoRedirect(hopt),
			RouteExcludeAddress: routeExclude,

			// EndpointIndependentNat: true,
			// GSO:                    runtime.GOOS != "windows",

		}
		tunInbound := option.Inbound{
			Type: C.TypeTun,
			Tag:  InboundTUNTag,

			Options: &opts,
		}
		// switch hopt.IPv6Mode {
		// case option.DomainStrategy(C.DomainStrategyIPv4Only):
		// 	opts.Address = []netip.Prefix{
		// 		netip.MustParsePrefix("172.19.0.1/28"),
		// 	}
		// case option.DomainStrategy(dns.DomainStrategyUseIPv6):
		// 	opts.Address = []netip.Prefix{
		// 		netip.MustParsePrefix("fdfe:dcba:9876::1/126"),
		// 	}
		// default:

		// }
		// both families, always (see TunAddresses), unless the kernel has no IPv6 at all: adding
		// the IPv6 address then fails the start, and there is no IPv6 traffic to keep in the tunnel
		opts.Address = append([]netip.Prefix(nil), TunAddresses...)
		if !hostHasIPv6() {
			opts.Address = opts.Address[:0]
			for _, prefix := range TunAddresses {
				if prefix.Addr().Is4() {
					opts.Address = append(opts.Address, prefix)
				}
			}
		}
		setKillSwitchTun(&opts, hopt)

		options.Inbounds = append(options.Inbounds, tunInbound)

	}

	for _, listener := range proxyListeners(hopt, ipv6Enable) {
		addr := badoption.Addr(listener.addr)
		options.Inbounds = append(options.Inbounds, option.Inbound{
			Type: C.TypeMixed,
			Tag:  listener.tag,
			Options: &option.HTTPMixedInboundOptions{
				ListenOptions:  option.ListenOptions{Listen: &addr, ListenPort: listener.port, PrivateSourceOnly: listener.privateOnly},
				Users:          listener.users,
				SetSystemProxy: listener.systemProxy,
			},
		})
	}

	if !transparentPortsOpen(hopt) {
		return nil
	}
	// the transparent ports, on the addresses they always had: every one while shared (a Linux
	// gateway sends the network's traffic to them), this device's own otherwise
	binds := []string{"127.0.0.1"}
	if ipv6Enable {
		binds = append(binds, "::1")
	}
	if hopt.AllowConnectionFromLAN {
		binds = []string{"0.0.0.0"}
		if ipv6Enable {
			binds = []string{"::"}
		}
	}
	for _, bind := range binds {
		addr := badoption.Addr(netip.MustParseAddr(bind))
		listen := option.ListenOptions{Listen: &addr}
		if tproxyAvailable() && portEnabled(hopt.EnableTProxyPort, hopt.TProxyPort, false) {
			listen.ListenPort = hopt.TProxyPort
			options.Inbounds = append(options.Inbounds, option.Inbound{
				Type:    C.TypeTProxy,
				Tag:     InboundTProxy + bind,
				Options: &option.TProxyInboundOptions{ListenOptions: listen},
			})
		}
		if redirectAvailable() && portEnabled(hopt.EnableRedirectPort, hopt.RedirectPort, false) {
			listen.ListenPort = hopt.RedirectPort
			options.Inbounds = append(options.Inbounds, option.Inbound{
				Type:    C.TypeRedirect,
				Tag:     InboundRedirect + bind,
				Options: &option.RedirectInboundOptions{ListenOptions: listen},
			})
		}
		if !C.IsAndroid && !C.IsIos && portEnabled(hopt.EnableDirectPort, hopt.DirectPort, false) {
			listen.ListenPort = hopt.DirectPort
			options.Inbounds = append(options.Inbounds, option.Inbound{
				Type:    C.TypeDirect,
				Tag:     InboundDirectTag + bind,
				Options: &option.DirectInboundOptions{ListenOptions: listen},
			})
		}
	}
	return nil
}

func setRoutingOptions(options *option.Options, hopt *HiddifyOptions) error {
	mainDetour := hopt.mainDetour()
	dnsRules := []option.DefaultDNSRule{}
	routeRules := []option.Rule{}
	rulesets := []option.RuleSet{}

	// if opt.EnableTun && runtime.GOOS == "android" {
	// 	// routeRules = append(
	// 	// 	routeRules,
	// 	// 	option.Rule{
	// 	// 		Type: C.RuleTypeDefault,

	// 	// 		DefaultOptions: option.DefaultRule{
	// 	// 			Inbound:     []string{InboundTUNTag},
	// 	// 			PackageName: []string{"app.hiddify.com"},
	// 	// 			Outbound:    OutboundBypassTag,
	// 	// 		},
	// 	// 	},
	// 	// )
	// }
	// if opt.EnableTun && runtime.GOOS == "windows" {
	// 	// routeRules = append(
	// 	// 	routeRules,
	// 	// 	option.Rule{
	// 	// 		Type: C.RuleTypeDefault,
	// 	// 		DefaultOptions: option.DefaultRule{
	// 	// 			ProcessName: []string{"Hiddify", "Hiddify.exe", "HiddifyCli", "HiddifyCli.exe"},
	// 	// 			Outbound:    OutboundBypassTag,
	// 	// 		},
	// 	// 	},
	// 	// )
	// }

	// dnsRules = append(dnsRules, option.DefaultDNSRule{
	// 	RawDefaultDNSRule: option.RawDefaultDNSRule{},
	// 	DNSRuleAction: option.DNSRuleAction{
	// 		Action: C.RuleActionTypeRoute,
	// 		RouteOptions: option.DNSRouteActionOptions{
	// 			Server:         DNSStaticTag,
	// 			BypassIfFailed: false,
	// 		},
	// 	},
	// },
	// )
	forceDirectRules, err := addForceDirect(options, hopt)
	if err != nil {
		return err
	}

	// the tailnet first: its MagicDNS names are known to its server alone (see tailnet.go)
	tailnet := tailnetTag(options.Endpoints)
	if tailnet != "" {
		dnsRules = append(dnsRules, tailnetDNSRule(hopt))
	}

	// the app's rules, and the groups of their proxy filters, which the IPv6 rejects below need
	appRules, err := buildAppRouteRules(hopt, options)
	if err != nil {
		return err
	}
	// Only a group lets the monitor try a failed name through another member.
	// The comparison switch applies to the whole profile.
	if appRules.protectedGroup && options.Experimental != nil && options.Experimental.Monitoring != nil {
		if check := options.Experimental.Monitoring.FailureCheck; check != nil {
			check.DisableComparison = true
		}
	}
	useAppRules := hopt.RouteRule != nil && hopt.RouteRule.RouteRule != nil
	if useAppRules {
		options.Outbounds = append(options.Outbounds, appRules.outbounds...)
		options.DNS.Servers = append(options.DNS.Servers, appRules.dnsServers...)
		dnsRules = append(dnsRules, appRules.clientDNSRules(options.Inbounds)...)
	}
	dnsRules = append(dnsRules, forceDirectRules...)

	// An IPv6 connection is refused at once, before its handshake, so the app falls back to IPv4
	// instead of being accepted and then closed by the proxy: every one while IPv6 is off for the
	// apps (see ipv6ForClients); otherwise those through a proxy the monitoring has not found
	// carrying IPv6, verified at its URL test or shown by its traffic (ipv6_unavailable_via,
	// hiddify-app #2861), the others going on, carried over IPv4 by the router when the proxy
	// turns out not to carry them. The rule goes before the sniff rule: the TUN judges a
	// TCP connection before its handshake only up to the first rule that needs the stream, and a
	// reject after the handshake is the very "connection closed" the browser gives up on. The TUN
	// keeps ::/0, so nothing leaks around the VPN. The LAN keeps its IPv6 when the LAN is bypassed,
	// and with ipv6_unavailable_via a connection the route rules send direct keeps its native IPv6
	// (hiddify-app #2641). The reject never turns into a silent drop (no_drop): the refusal is
	// what makes the app fall back, and one app retrying a server's IPv6 address (WeChat dials the
	// addresses of its own DNS) would otherwise pass the flood limit and make every IPv6 connection
	// of every app hang until it times out.
	{
		if hopt.BypassLAN && (hopt.RouteRule == nil || hopt.RouteRule.RouteRule == nil) {
			routeRules = append(routeRules, option.Rule{
				Type: C.RuleTypeDefault,
				DefaultOptions: option.DefaultRule{
					RawDefaultRule: option.RawDefaultRule{IPVersion: 6, IPIsPrivate: true},
					RuleAction: option.RuleAction{
						Action:       C.RuleActionTypeRoute,
						RouteOptions: option.RouteActionOptions{Outbound: option.OutboundReference{Tag: OutboundDirectTag}},
					},
				},
			})
		}
		// the main proxy, and each proxy filter's group or proxy the app's rules send to:
		// ipv6_unavailable_via judges by where the later rules route the connection, so one rule
		// per target covers all the rules that use it
		ipv6Via := []string{ipv6ByOutbound(hopt, mainDetour)}
		if ipv6ForClients(hopt.IPv6Mode) {
			ipv6Via = append(ipv6Via, appRules.proxyTargets...)
		}
		for _, via := range ipv6Via {
			routeRules = append(routeRules, option.Rule{
				Type: C.RuleTypeDefault,
				DefaultOptions: option.DefaultRule{
					RawDefaultRule: option.RawDefaultRule{IPVersion: 6, IPv6UnavailableVia: via},
					RuleAction: option.RuleAction{
						Action:        C.RuleActionTypeReject,
						RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
					},
				},
			})
		}
	}
	routeRules = append(routeRules, option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RuleAction: option.RuleAction{
				Action: C.RuleActionTypeSniff,
			},
		},
	})
	routeRules = append(routeRules, option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RawDefaultRule: option.RawDefaultRule{
				Protocol: []string{C.ProtocolDNS},
			},
			RuleAction: option.RuleAction{
				Action: C.RuleActionTypeHijackDNS,
			},
		},
	})
	if rule, ok := unownedTunRule(hopt); ok {
		routeRules = append(routeRules, rule)
	}
	// the tailnet goes to its endpoint ahead of the app's rules, LAN, region and the resolve rule
	// (see withResolveDestination), which would take the CGNAT range or look a MagicDNS name up
	// elsewhere
	if tailnet != "" {
		routeRules = append(routeRules, tailnetRouteRule(tailnet))
	}
	routeRules = append(routeRules, option.Rule{
		Type: C.RuleTypeDefault,

		DefaultOptions: option.DefaultRule{
			RawDefaultRule: option.RawDefaultRule{
				IPCIDR: prefixables([]string{
					"10.10.34.0/24",
					"2001:4188:2:600:10:10:34:0/120",
				}),
			},
			RuleAction: option.RuleAction{
				Action: C.RuleActionTypeRoute,
				RouteOptions: option.RouteActionOptions{
					Outbound: option.OutboundReference{Tag: mainDetour},
				},
			},
		},
	})
	if rule, ok := remoteDNSRouteRule(hopt, mainDetour); ok {
		routeRules = append(routeRules, rule)
	}
	userRulesAt := len(routeRules)
	// {
	// 	Type: C.RuleTypeDefault,
	// 	DefaultOptions: option.DefaultRule{
	// 		ClashMode: "Direct",
	// 		Outbound:  OutboundDirectTag,
	// 	},
	// },
	// {
	// 	Type: C.RuleTypeDefault,
	// 	DefaultOptions: option.DefaultRule{
	// 		ClashMode: "Global",
	// 		Outbound:  OutboundMainProxyTag,
	// 	},
	// },	}

	if useAppRules {
		routeRules = append(routeRules, appRules.routeRules...)
	}
	if !useAppRules && hopt.BypassLAN {
		routeRules = append(
			routeRules,
			option.Rule{
				Type: C.RuleTypeDefault,
				DefaultOptions: option.DefaultRule{
					RawDefaultRule: option.RawDefaultRule{
						IPIsPrivate: true,
					},
					RuleAction: option.RuleAction{
						Action: C.RuleActionTypeRoute,
						RouteOptions: option.RouteActionOptions{
							Outbound: option.OutboundReference{Tag: OutboundDirectTag},
						},
					},
				},
			},
		)
	}

	// for _, rule := range opt.Rules {
	// 	routeRule := rule.MakeRule()
	// 	switch rule.Outbound {
	// 	case "bypass":
	// 		routeRule.Outbound = OutboundBypassTag
	// 	case "block":
	// 		routeRule.Outbound = OutboundBlockTag
	// 	case "proxy":
	// 		routeRule.Outbound = OutboundMainProxyTag
	// 	}

	// 	if routeRule.IsValid() {
	// 		routeRules = append(
	// 			routeRules,
	// 			option.Rule{
	// 				Type:           C.RuleTypeDefault,
	// 				DefaultOptions: routeRule,
	// 			},
	// 		)
	// 	}

	// 	dnsRule := rule.MakeDNSRule()
	// 	switch rule.Outbound {
	// 	case "bypass":
	// 		dnsRule.Server = DNSDirectTag
	// 	case "block":
	// 		dnsRule.Server = DNSBlockTag
	// 		dnsRule.DisableCache = true
	// 	case "proxy":
	// 		if opt.EnableFakeDNS {
	// 			fakeDnsRule := dnsRule
	// 			fakeDnsRule.Server = DNSFakeTag
	// 			fakeDnsRule.Inbound = []string{InboundTUNTag, InboundMixedTag}
	// 			dnsRules = append(dnsRules, fakeDnsRule)
	// 		}
	// 		dnsRule.Server = DNSRemoteTag
	// 	}
	// 	dnsRules = append(dnsRules, dnsRule)
	// }
	rejectRCode := (option.DNSRCode(sdns.RcodeRefused))
	rejectDnsAction := option.DNSRuleAction{
		Action: C.RuleActionTypePredefined,
		PredefinedOptions: option.DNSRouteActionPredefined{
			Rcode: &rejectRCode,
		},
	}
	if useAppRules {
		dnsRules = append(dnsRules, appRules.dnsRules...)
		rulesets = append(rulesets, appRules.ruleSets...)
	}
	if !useAppRules && hopt.BlockAds {
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geosite-ads"},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/block/geosite-category-ads-all.srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geosite-malware"},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/block/geosite-malware.srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geosite-phishing"},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/block/geosite-phishing.srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geosite-cryptominers"},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/block/geosite-cryptominers.srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geoip-phishing"},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/block/geoip-phishing.srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geoip-malware"},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/block/geoip-malware.srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})

		routeRules = append(routeRules, option.Rule{
			Type: C.RuleTypeDefault,
			DefaultOptions: option.DefaultRule{
				RawDefaultRule: option.RawDefaultRule{
					RuleSet: []string{
						"geosite-ads",
						"geosite-malware",
						"geosite-phishing",
						"geosite-cryptominers",
						"geoip-malware",
						"geoip-phishing",
					},
				},
				RuleAction: option.RuleAction{
					Action: C.RuleActionTypeReject,
					RejectOptions: option.RejectActionOptions{
						Method: C.RuleActionRejectMethodDefault,
					},
				},
			},
		})
		dnsRules = append(dnsRules, option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{

				RuleSet: []string{
					"geosite-ads",
					"geosite-malware",
					"geosite-phishing",
					"geosite-cryptominers",
				},
			},
			DNSRuleAction: rejectDnsAction,
		})
	}
	if !useAppRules && hopt.Region != "other" {
		dnsRules = append(dnsRules, option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{
				DomainSuffix: []string{"." + hopt.Region},
			},
			DNSRuleAction: option.DNSRuleAction{
				Action: C.RuleActionTypeRoute,
				RouteOptions: option.DNSRouteActionOptions{
					Server: DNSMultiDirectTag,
					AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
						Strategy:       clientDNSStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
						IPv6ByOutbound: ipv6ByOutbound(hopt, OutboundDirectTag),
						RewriteTTL:     &DEFAULT_DNS_TTL,
						BypassIfFailed: false,
					},
				},
			},
		})
		routeRules = append(routeRules, option.Rule{
			Type: C.RuleTypeDefault,
			DefaultOptions: option.DefaultRule{
				RawDefaultRule: option.RawDefaultRule{
					DomainSuffix: []string{"." + hopt.Region},
				},
				RuleAction: option.RuleAction{
					Action: C.RuleActionTypeRoute,
					RouteOptions: option.RouteActionOptions{
						Outbound: option.OutboundReference{Tag: OutboundDirectTag},
					},
				},
			},
		})

		dnsRules = append(dnsRules, option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{

				RuleSet: []string{
					"geosite-" + hopt.Region,
				},
			},
			DNSRuleAction: option.DNSRuleAction{
				Action: C.RuleActionTypeRoute,
				RouteOptions: option.DNSRouteActionOptions{
					Server: DNSMultiDirectTag,
					AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
						Strategy:       clientDNSStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
						IPv6ByOutbound: ipv6ByOutbound(hopt, OutboundDirectTag),
						RewriteTTL:     &DEFAULT_DNS_TTL,
						BypassIfFailed: false,
					},
				},
			},
		})

		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geoip-" + hopt.Region},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/country/geoip-" + hopt.Region + ".srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})
		rulesets = append(rulesets, option.RuleSet{
			Type:   C.RuleSetTypeRemote,
			Tag:    badoption.Listable[string]{"geosite-" + hopt.Region},
			Format: C.RuleSetFormatBinary,
			RemoteOptions: option.RemoteRuleSet{
				URL:            "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/country/geosite-" + hopt.Region + ".srs",
				UpdateInterval: badoption.Duration(5 * time.Hour * 24),
				DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
			},
		})

		routeRules = append(routeRules, option.Rule{
			Type: C.RuleTypeDefault,
			DefaultOptions: option.DefaultRule{
				RawDefaultRule: option.RawDefaultRule{
					RuleSet: []string{
						"geoip-" + hopt.Region,
						"geosite-" + hopt.Region,
					},
				},
				RuleAction: option.RuleAction{
					Action: C.RuleActionTypeRoute,
					RouteOptions: option.RouteActionOptions{
						Outbound: option.OutboundReference{Tag: OutboundDirectTag},
					},
				},
			},
		})
	}
	// block-quic: after every rule that sends traffic direct, so only the QUIC bound for the proxy
	// is rejected (the app's list rejects its own proxy rules' QUIC, see appRouteRules.add); none
	// when the rest goes direct or is refused whole (default-outbound)
	if rule, ok := blockUnmatchedRule(hopt); ok {
		if appRule, open := appPortRule(hopt); open {
			routeRules = append(routeRules, appRule)
		}
		routeRules = append(routeRules, rule)
	} else if hopt.RouteOptions.BlockQuic && defaultOutbound(hopt) == mainDetour {
		routeRules = append(routeRules, rejectQuicRule(option.RawDefaultRule{Protocol: []string{C.ProtocolQUIC}}))
	}
	routeRules = withResolveDestination(routeRules, userRulesAt, hopt)
	// the tunnels' own connections and the LAN sharing guard first: a connection the user did not want is
	// refused before anything
	guard, err := lanSharingGuardRules(options.Inbounds, hopt)
	if err != nil {
		return err
	}
	guard = append(panelGuardRules(options, hopt), guard...)
	routeRules = append(append(tunnelInboundRules(options.Endpoints), guard...), routeRules...)
	options.Route = &option.RouteOptions{
		Rules:               routeRules,
		Final:               option.OutboundReference{Tag: defaultOutbound(hopt)},
		IPv6Fallback:        ipv6ForClients(hopt.IPv6Mode), // see ipv6ForClients
		AutoDetectInterface: (!C.IsAndroid && !C.IsIos) && (hopt.EnableTun || hopt.EnableTunService),
		DefaultDomainResolver: &option.DomainResolveOptions{
			Server:   DNSMultiDirectTag,
			Strategy: dnsStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
		},
		// OverrideAndroidVPN: hopt.EnableTun && C.IsAndroid,
		RuleSet:     rulesets,
		FindProcess: hopt.FindProcess, // for the connection list; process rules turn the lookup on by themselves
		// GeoIP: &option.GeoIPOptions{
		// 	Path: opt.GeoIPPath,
		// },
		// Geosite: &option.GeositeOptions{
		// 	Path: opt.GeoSitePath,
		// },
	}
	setKillSwitchMark(options, hopt)
	setNetworkBonding(options, hopt)
	// if opt.EnableDNSRouting {
	if hopt.EnableFakeDNS {
		// inbounds := []string{InboundTUNTag}
		// for _, inp := range options.Inbounds {
		// 	if strings.Contains(inp.Tag, InboundDirectTag) || strings.Contains(inp.Tag, InboundRedirect) || strings.Contains(inp.Tag, InboundTProxy) {
		// 		inbounds = append(inbounds, inp.Tag)
		// 	}
		// }
		dnsRules = append(
			dnsRules,
			option.DefaultDNSRule{
				// No query_type matcher: it takes sing-box out of the legacy DNS mode, and the
				// strategy the rules set is fatal outside it (the core stopped at Connecting).
				// The fake IP server answers only A and AAAA and fails the rest, which
				// bypass_if_failed sends on to the remote rule below.
				RawDefaultDNSRule: option.RawDefaultDNSRule{
					// Inbound: inbounds,
				},
				DNSRuleAction: option.DNSRuleAction{
					Action: C.RuleActionTypeRoute,
					RouteOptions: option.DNSRouteActionOptions{
						Server: DNSFakeTag,
						AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
							Strategy:       clientDNSStrategy(hopt.RemoteDnsDomainStrategy, hopt.IPv6Mode),
							IPv6ByOutbound: ipv6ByOutbound(hopt, mainDetour),
							RewriteTTL:     &DEFAULT_DNS_TTL,
							DisableCache:   true,
							BypassIfFailed: true,
						},
					},
				},
			})

	}

	dnsRules = append(dnsRules, option.DefaultDNSRule{
		RawDefaultDNSRule: option.RawDefaultDNSRule{},
		DNSRuleAction: option.DNSRuleAction{
			Action: C.RuleActionTypeRoute,
			RouteOptions: option.DNSRouteActionOptions{
				Server: DNSMultiRemoteTag,
				AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
					// no AAAA for the apps unless the IPv6 mode turns IPv6 on, and then none
					// through a proxy found without IPv6 (hiddify-app #2307, #2420)
					Strategy:       clientDNSStrategy(hopt.RemoteDnsDomainStrategy, hopt.IPv6Mode),
					IPv6ByOutbound: ipv6ByOutbound(hopt, mainDetour),
					RewriteTTL:     &DEFAULT_DNS_TTL,
					BypassIfFailed: false,
				},
			},
		},
	},
	)
	// dnsRules = append(dnsRules, option.DefaultDNSRule{
	// 	RawDefaultDNSRule: option.RawDefaultDNSRule{},
	// 	DNSRuleAction: option.DNSRuleAction{
	// 		Action: C.RuleActionTypeRoute,
	// 		RouteOptions: option.DNSRouteActionOptions{
	// 			Server:         DNSRemoteTagFallback,
	// 			Strategy:       dnsStrategy(hopt.RemoteDnsDomainStrategy, hopt.IPv6Mode),
	// 			RewriteTTL:     &DEFAULT_DNS_TTL,
	// 			BypassIfFailed: false,
	// 		},
	// 	},
	// },
	// )

	// dnsRules = append(dnsRules, option.DefaultDNSRule{

	// 	RawDefaultDNSRule: option.RawDefaultDNSRule{},
	// 	DNSRuleAction: option.DNSRuleAction{
	// 		Action: C.RuleActionTypeRoute,
	// 		RouteOptions: option.DNSRouteActionOptions{
	// 			Server:         DNSTricksDirectTag,
	// 			BypassIfFailed: false,
	// 		},
	// 	},
	// },
	// )
	// dnsRules = append(dnsRules, option.DefaultDNSRule{
	// 	RawDefaultDNSRule: option.RawDefaultDNSRule{},
	// 	DNSRuleAction: option.DNSRuleAction{
	// 		Action: C.RuleActionTypeRoute,
	// 		RouteOptions: option.DNSRouteActionOptions{
	// 			Server:         DNSDirectTag,
	// 			BypassIfFailed: false,
	// 		},
	// 	},
	// },
	// )
	// dnsRules = append(dnsRules, option.DefaultDNSRule{
	// 	RawDefaultDNSRule: option.RawDefaultDNSRule{},
	// 	DNSRuleAction: option.DNSRuleAction{
	// 		Action: C.RuleActionTypeRoute,
	// 		RouteOptions: option.DNSRouteActionOptions{
	// 			Server: DNSLocalTag,
	// 			// BypassIfFailed: false,
	// 		},
	// 	},
	// },
	// )

	for _, dnsRule := range dnsRules {
		if dnsRule.IsValid() {
			options.DNS.Rules = append(
				options.DNS.Rules,
				option.DNSRule{
					Type:           C.RuleTypeDefault,
					DefaultOptions: dnsRule,
				},
			)
		}
	}
	// }
	return nil
}

var (
	ipMaps      = map[string][]string{}
	ipMapsMutex sync.Mutex
)

func getIPs(domains ...string) []string {
	var wg sync.WaitGroup
	resChan := make(chan string, len(domains)*10) // Collect both IPv4 and IPv6
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	for _, d := range domains {
		wg.Add(1)
		go func(domain string) {
			defer wg.Done()
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", domain)
			if err != nil {
				return
			}
			for _, ip := range ips {
				ipStr := ip.String()
				if !isBlockedIP(ipStr) {
					resChan <- ipStr
				}
			}
		}(d)
	}

	go func() {
		wg.Wait()
		close(resChan)
	}()

	var res []string
	for ip := range resChan {
		res = append(res, ip)
	}
	ipMapsMutex.Lock()
	defer ipMapsMutex.Unlock()
	if len(res) == 0 {
		return ipMaps[domains[0]]
	}
	ipMaps[domains[0]] = res

	return res
}

func isBlockedDomain(domain string) bool {
	if strings.HasPrefix("full:", domain) {
		return false
	}
	if strings.Contains(domain, "instagram") || strings.Contains(domain, "facebook") || strings.Contains(domain, "telegram") || strings.Contains(domain, "t.me") {
		return true
	}
	ips := getIPs(domain)
	if len(ips) == 0 {
		// fmt.Println(err)
		return true
	}

	// // Print the IP addresses associated with the domain
	// fmt.Printf("IP addresses for %s:\n", domain)
	// for _, ip := range ips {
	// 	if isBlockedIP(ip) {
	// 		return true
	// 	}
	// }
	return false
}

func isBlockedIP(ip string) bool {
	if strings.HasPrefix(ip, "10.") || strings.HasPrefix(ip, "2001:4188:2:600:10") {
		return true
	}
	return false
}

func removeDuplicateStr(strSlice []string) []string {
	allKeys := make(map[string]bool)
	list := []string{}
	for _, item := range strSlice {
		if _, value := allKeys[item]; !value {
			allKeys[item] = true
			list = append(list, item)
		}
	}
	return list
}

// defaultClashApiSecret is generated once per process, so the same settings build the same
// config (hot reload compares the running config with the new one).
var defaultClashApiSecret = sync.OnceValue(func() string {
	return generateRandomString(16)
})

func generateRandomString(length int) string {
	// Determine the number of bytes needed
	bytesNeeded := (length*6 + 7) / 8

	// Generate random bytes
	randomBytes := make([]byte, bytesNeeded)
	_, err := rand.Read(randomBytes)
	if err != nil {
		return "hiddify"
	}

	// Encode random bytes to base64
	randomString := base64.URLEncoding.EncodeToString(randomBytes)

	// Trim padding characters and return the string
	return randomString[:length]
}

// isPlainDirect reports whether out is a direct outbound with neither a TLS fragment nor a
// finalmask of its own. Its delay is the network's, never a proxy's, so a lowest-delay balancer
// would pick it over every proxy and send the traffic around them; it stays in the select group,
// where it is picked on purpose.
func isPlainDirect(out option.Outbound) bool {
	if out.Type != C.TypeDirect {
		return false
	}
	direct, ok := out.Options.(*option.DirectOutboundOptions)
	if !ok || direct == nil {
		return true
	}
	return !direct.TLSFragment.Enabled && direct.FinalMask.IsEmpty()
}

// rememberedResults is how many results of other profiles' proxies are kept. Each save writes all of them
// again, which took some 4 MB for a moment with 1000: too much beside the 50 MB an iOS VPN may use.
func rememberedResults(ios bool) int {
	if ios {
		return 200
	}
	return 1000
}
