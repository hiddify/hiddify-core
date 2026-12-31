package config

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
)

const (
	dnsStartupTimeout         = 5 * time.Second
	dnsStartupShutdownTimeout = time.Second
	dnsStartupMonitoringURL   = "%"
)

func TestDialDetourClearsBuiltInDirectTags(t *testing.T) {
	testCases := []struct {
		tag  string
		want string
	}{
		{tag: "", want: ""},
		{tag: OutboundDirectTag, want: ""},
		{tag: OutboundDirectFragmentTag, want: ""},
		{tag: OutboundSelectTag, want: OutboundSelectTag},
	}

	for _, testCase := range testCases {
		if got := dialDetour(testCase.tag); got != testCase.want {
			t.Errorf("dialDetour(%q) = %q, want %q", testCase.tag, got, testCase.want)
		}
	}
}

func TestBuildConfigStartsWithDirectDNSTransports(t *testing.T) {
	testCases := []struct {
		name             string
		directDNSAddress string
		enableFragment   bool
	}{
		{name: "bare address without fragment", directDNSAddress: "1.1.1.1"},
		{name: "bare address with fragment", directDNSAddress: "1.1.1.1", enableFragment: true},
		{name: "UDP address without fragment", directDNSAddress: "udp://1.1.1.1"},
		{name: "UDP address with fragment", directDNSAddress: "udp://1.1.1.1", enableFragment: true},
		{name: "HTTPS address without fragment", directDNSAddress: "https://1.1.1.1/dns-query"},
		{name: "HTTPS address with fragment", directDNSAddress: "https://1.1.1.1/dns-query", enableFragment: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			options := buildDNSStartupConfig(t, testCase.directDNSAddress, testCase.enableFragment)
			if err := startConfig(t, options); err != nil {
				t.Fatalf("start generated config: %v", err)
			}

			assertDNSDetour(t, options, DNSRemoteNoWarpTag, "")
			assertDNSDetour(t, options, DNSDirectTag, "")
			assertDNSDetour(t, options, DNSTricksDirectTag, "")
			assertDirectDNSGroupDetours(t, options, "")
			assertNoDNSDetourTargetsEmptyDirectOutbound(t, options)
			assertTrickDNSFragment(t, options)
			assertDirectFragmentOutbound(t, options)
		})
	}
}

func TestRawDNSDetourToEmptyDirectOutboundIsRejected(t *testing.T) {
	options := buildDNSStartupConfig(t, "https://1.1.1.1/dns-query", false)
	setDNSDetour(t, options, DNSDirectTag, OutboundDirectTag)

	err := startConfig(t, options)
	if err == nil {
		t.Fatal("start raw config: expected empty direct detour rejection")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("start raw config timed out: %v", err)
	}
	if !strings.Contains(err.Error(), "detour to an empty direct outbound makes no sense") {
		t.Fatalf("start raw config: unexpected error: %v", err)
	}
}

func buildDNSStartupConfig(t *testing.T, directDNSAddress string, enableFragment bool) *option.Options {
	t.Helper()

	hiddifyOptions := DefaultHiddifyOptions()
	hiddifyOptions.DirectDnsAddress = directDNSAddress
	hiddifyOptions.TLSTricks.EnableFragment = enableFragment
	hiddifyOptions.EnableClashApi = false
	hiddifyOptions.EnableNTP = false
	hiddifyOptions.LogFile = ""

	input := &option.Options{
		Outbounds: []option.Outbound{
			{
				Type: C.TypeSOCKS,
				Tag:  "test-proxy",
				Options: &option.SOCKSOutboundOptions{
					ServerOptions: option.ServerOptions{
						Server:     "127.0.0.1",
						ServerPort: 9,
					},
				},
			},
		},
	}

	ctx, cancel := context.WithTimeout(include.Context(context.Background()), dnsStartupTimeout)
	defer cancel()
	options, err := BuildConfig(ctx, hiddifyOptions, &ReadOptions{Options: input})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	options.Inbounds = nil
	options.Log = &option.LogOptions{Disabled: true}
	// box.New always creates outbound monitoring. An invalid URL makes URLTest
	// return from url.Parse before it can call any outbound dialer.
	options.Experimental = &option.ExperimentalOptions{
		Monitoring: &option.MonitoringOptions{
			URLs: []string{dnsStartupMonitoringURL},
		},
	}
	return options
}

func startConfig(t *testing.T, options *option.Options) error {
	t.Helper()
	assertIsolatedDNSStartupRuntimeSurface(t, options)

	ctx, cancel := context.WithTimeout(include.Context(context.Background()), dnsStartupTimeout)
	instance, err := box.New(box.Options{
		Context: ctx,
		Options: *options,
	})
	if err != nil {
		cancel()
		t.Fatalf("box.New: %v", err)
	}

	startResult := make(chan error, 1)
	go func() {
		startResult <- instance.Start()
	}()

	select {
	case err = <-startResult:
		closeErr := instance.Close()
		cancel()
		if closeErr != nil && !(err != nil && errors.Is(closeErr, os.ErrClosed)) {
			t.Errorf("box.Close after box.Start returned: %v", closeErr)
		}
		return err
	case <-ctx.Done():
		timeoutErr := ctx.Err()
		cancel()
		shutdownTimer := time.NewTimer(dnsStartupShutdownTimeout)
		defer shutdownTimer.Stop()
		select {
		case startErr := <-startResult:
			closeErr := instance.Close()
			return fmt.Errorf("box.Start timed out after %s: %w (box.Close: %v; box.Start returned after shutdown: %v)", dnsStartupTimeout, timeoutErr, closeErr, startErr)
		case <-shutdownTimer.C:
			go func() {
				<-startResult
				_ = instance.Close()
			}()
			return fmt.Errorf("box.Start timed out after %s: %w (box.Start did not exit within %s; deferred box.Close until box.Start returns)", dnsStartupTimeout, timeoutErr, dnsStartupShutdownTimeout)
		}
	}
}

func assertIsolatedDNSStartupRuntimeSurface(t *testing.T, options *option.Options) {
	t.Helper()
	if len(options.Inbounds) != 0 {
		t.Fatalf("DNS startup test config has %d inbounds", len(options.Inbounds))
	}
	if len(options.Services) != 0 {
		t.Fatalf("DNS startup test config has %d additional services", len(options.Services))
	}
	if len(options.Endpoints) != 0 {
		t.Fatalf("DNS startup test config has %d endpoints", len(options.Endpoints))
	}
	if options.Route != nil && len(options.Route.RuleSet) != 0 {
		t.Fatalf("DNS startup test config has %d route rule sets", len(options.Route.RuleSet))
	}
	if options.NTP != nil && options.NTP.Enabled {
		t.Fatal("DNS startup test config has NTP enabled")
	}
	if options.Log == nil || !options.Log.Disabled || options.Log.Output != "" {
		t.Fatalf("DNS startup test log options are not disabled and output-free: %+v", options.Log)
	}
	if options.Experimental == nil || options.Experimental.Monitoring == nil {
		t.Fatal("DNS startup test config has no isolated monitoring options")
	}
	if options.Experimental.CacheFile != nil || options.Experimental.ClashAPI != nil || options.Experimental.V2RayAPI != nil || options.Experimental.Debug != nil {
		t.Fatalf("DNS startup test config has non-monitoring experimental services: %+v", options.Experimental)
	}
	monitoringURLs := options.Experimental.Monitoring.URLs
	if len(monitoringURLs) != 1 || monitoringURLs[0] != dnsStartupMonitoringURL {
		t.Fatalf("DNS startup test monitoring URLs = %q, want [%q]", monitoringURLs, dnsStartupMonitoringURL)
	}
	if _, err := url.Parse(monitoringURLs[0]); err == nil {
		t.Fatalf("DNS startup test monitoring URL %q can reach an outbound dialer", monitoringURLs[0])
	}
}

func assertDNSDetour(t *testing.T, options *option.Options, tag string, expected string) {
	t.Helper()
	actual := dnsDialerOptions(t, dnsServerByTag(t, options, tag)).Detour
	if actual.Tag != expected {
		t.Errorf("DNS server %q detour = %q, want %q", tag, actual, expected)
	}
}

func assertDirectDNSGroupDetours(t *testing.T, options *option.Options, expected string) {
	t.Helper()
	server := dnsServerByTag(t, options, DNSMultiDirectTag)
	groupOptions, ok := server.Options.(*option.GroupDNSServerOptions)
	if !ok {
		t.Fatalf("DNS server %q options = %T, want *option.GroupDNSServerOptions", server.Tag, server.Options)
	}
	if len(groupOptions.Servers) == 0 {
		t.Fatalf("DNS group %q has no member servers", server.Tag)
	}
	for _, memberTag := range groupOptions.Servers {
		assertDNSDetour(t, options, memberTag, expected)
	}
}

func assertNoDNSDetourTargetsEmptyDirectOutbound(t *testing.T, options *option.Options) {
	t.Helper()

	emptyDirectTags := make(map[string]struct{})
	for _, outbound := range options.Outbounds {
		if outbound.Type != C.TypeDirect {
			continue
		}
		dialerOptions, ok := outbound.Options.(option.DialerOptionsWrapper)
		if !ok {
			t.Fatalf("direct outbound %q options %T do not expose dialer options", outbound.Tag, outbound.Options)
		}
		if reflect.DeepEqual(dialerOptions.TakeDialerOptions(), option.DialerOptions{}) {
			emptyDirectTags[outbound.Tag] = struct{}{}
		}
	}
	if _, found := emptyDirectTags[OutboundDirectTag]; !found {
		t.Errorf("direct outbound %q is not present and semantically empty", OutboundDirectTag)
	}

	if options.DNS == nil {
		t.Fatal("generated config has no DNS options")
	}
	for _, server := range options.DNS.Servers {
		dialerOptions, ok := server.Options.(option.DialerOptionsWrapper)
		if !ok {
			continue
		}
		detour := dialerOptions.TakeDialerOptions().Detour
		if _, targetsEmptyDirect := emptyDirectTags[detour.Tag]; targetsEmptyDirect {
			t.Errorf("DNS server %q detours through semantically empty direct outbound %q", server.Tag, detour)
		}
	}
}

func setDNSDetour(t *testing.T, options *option.Options, tag string, detour string) {
	t.Helper()
	server := dnsServerByTag(t, options, tag)
	dialerOptions := dnsDialerOptions(t, server)
	dialerOptions.Detour = option.OutboundReference{Tag: detour}
	server.Options.(option.DialerOptionsWrapper).ReplaceDialerOptions(dialerOptions)
}

func dnsDialerOptions(t *testing.T, server *option.DNSServerOptions) option.DialerOptions {
	t.Helper()
	dialerOptions, ok := server.Options.(option.DialerOptionsWrapper)
	if !ok {
		t.Fatalf("DNS server %q options %T do not expose dialer options", server.Tag, server.Options)
	}
	return dialerOptions.TakeDialerOptions()
}

func dnsServerByTag(t *testing.T, options *option.Options, tag string) *option.DNSServerOptions {
	t.Helper()
	if options.DNS == nil {
		t.Fatal("generated config has no DNS options")
	}
	for index := range options.DNS.Servers {
		if options.DNS.Servers[index].Tag == tag {
			return &options.DNS.Servers[index]
		}
	}
	t.Fatalf("generated config has no DNS server tagged %q", tag)
	return nil
}

func assertTrickDNSFragment(t *testing.T, options *option.Options) {
	t.Helper()
	server := dnsServerByTag(t, options, DNSTricksDirectTag)
	httpsOptions, ok := server.Options.(*option.RemoteHTTPSDNSServerOptions)
	if !ok {
		t.Fatalf("DNS server %q options = %T, want *option.RemoteHTTPSDNSServerOptions", server.Tag, server.Options)
	}
	if httpsOptions.TLS == nil || !httpsOptions.TLS.Enabled || httpsOptions.TLS.Fragment != C.TLSFragmentRecord {
		t.Fatalf("DNS server %q lost TLS fragmentation: %+v", server.Tag, httpsOptions.TLS)
	}
	if actual := time.Duration(httpsOptions.TLS.FragmentFallbackDelay); actual != 300*time.Millisecond {
		t.Errorf("DNS server %q fragment fallback delay = %s, want 300ms", server.Tag, actual)
	}
}

func assertDirectFragmentOutbound(t *testing.T, options *option.Options) {
	t.Helper()
	for _, outbound := range options.Outbounds {
		if outbound.Tag == OutboundDirectFragmentTag {
			if outbound.Type != C.TypeDirect {
				t.Errorf("outbound %q type = %q, want %q", outbound.Tag, outbound.Type, C.TypeDirect)
			}
			directOptions, ok := outbound.Options.(*option.DirectOutboundOptions)
			if !ok {
				t.Fatalf("outbound %q options = %T, want *option.DirectOutboundOptions", outbound.Tag, outbound.Options)
			}
			if !directOptions.TLSFragment.Enabled {
				t.Errorf("outbound %q TLSFragment.Enabled = false, want true", outbound.Tag)
			}
			return
		}
	}
	t.Fatalf("generated config has no outbound tagged %q", OutboundDirectFragmentTag)
}

func TestProxyRuleDNS(t *testing.T) {
	const settings = `{"chain-status":"off","remote-dns-only":true,"connection-test-urls":["http://127.0.0.1:1"],"route-rule":{"rules":[
 {"enabled":true,"domain_suffix":["one.test"],"proxy_filter":"^proxy-a$","proxy_dns":"https://192.0.2.1:7443/dns-query"},
 {"enabled":true,"domain_suffix":["two.test"],"proxy_filter":"^proxy-b$","proxy_dns":"tcp://[2001:db8::2]:5353"},
 {"enabled":true,"domain_suffix":["missing.test"],"proxy_filter":"^absent$","proxy_dns":"tcp://192.0.2.3"},
 {"enabled":true,"domain_suffix":["other.test"]}]}}`
	o := buildChainConfig(t, settings)
	servers := map[string]string{}
	for _, r := range o.DNS.Rules {
		d := r.DefaultOptions
		if len(d.DomainSuffix) != 1 {
			continue
		}
		name := d.DomainSuffix[0]
		if name == "missing.test" && d.PredefinedOptions.Rcode != nil && *d.PredefinedOptions.Rcode == 5 {
			servers[name] = "refused"
			continue
		}
		servers[name] = d.RouteOptions.Server
	}
	if servers["other.test"] != DNSMultiRemoteTag || servers["missing.test"] != "refused" {
		t.Errorf("unexpected fallback: %v", servers)
	}
	missing := 0
	for _, r := range o.Route.Rules {
		d := r.DefaultOptions
		if len(d.DomainSuffix) == 1 && d.DomainSuffix[0] == "missing.test" {
			missing++
			if d.Action != C.RuleActionTypeReject {
				t.Errorf("unavailable proxy_dns route used %q", d.RouteOptions.Outbound.Tag)
			}
		}
	}
	if missing != 1 {
		t.Fatalf("got %d routes for missing.test", missing)
	}
	assertDNSDetour(t, o, servers["one.test"], "proxy-a")
	assertDNSDetour(t, o, servers["two.test"], "proxy-b")
	a, ok := dnsServerByTag(t, o, servers["one.test"]).Options.(*option.RemoteHTTPSDNSServerOptions)
	if !ok || a.Server != "192.0.2.1" || a.ServerPort != 7443 || a.TLS == nil || !a.TLS.Enabled || a.TLS.Insecure {
		t.Error("expected DoH with certificate verification on the first route")
	}
	b, ok := dnsServerByTag(t, o, servers["two.test"]).Options.(*option.RemoteDNSServerOptions)
	if !ok || b.Server != "2001:db8::2" || b.ServerPort != 5353 {
		t.Error("unexpected second resolver")
	}
}

func TestProxyRuleDNSRejectsAmbiguousSettings(t *testing.T) {
	for _, tc := range []struct{ name, extra, server string }{
		{"bootstrap", "", "https://dns.example/dns-query"},
		{"local", "", "local"},
		{"escaped separator", "", "https://192.0.2.1/a%2Fb"},
		{"empty port", "", "https://192.0.2.1:/dns-query"},
		{"invalid port", "", "tcp://192.0.2.1:65536"},
		{"query", "", "https://192.0.2.1/dns-query?dns=test"},
		{"rule set", `,"rule_set":["geoip-test"]`, "tcp://192.0.2.1"},
		{"port", `,"port_range":["443"]`, "tcp://192.0.2.1"},
		{"process", `,"process_name":["browser"]`, "tcp://192.0.2.1"},
		{"process path", `,"process_path":["/usr/bin/browser"]`, "tcp://192.0.2.1"},
		{"package", `,"package_name":["test.browser"]`, "tcp://192.0.2.1"},
		{"wrong outbound", `,"outbound":"direct"`, "tcp://192.0.2.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := fmt.Sprintf(`{"chain-status":"off","connection-test-urls":["http://127.0.0.1:1"],"route-rule":{"rules":[{"enabled":true,"domain_suffix":["protected.test"],"proxy_filter":"^proxy-a$","proxy_dns":%q%s}]}}`, tc.server, tc.extra)
			_, err := BuildConfig(testContext(t), chainTestOptions(t, settings), &ReadOptions{Content: chainTestProfile})
			if err == nil || !strings.Contains(err.Error(), "proxy_dns") {
				t.Fatalf("expected a proxy_dns error, got %v", err)
			}
		})
	}
}

func TestProxyRuleDNSIdentity(t *testing.T) {
	const settings = `{"chain-status":"off","connection-test-urls":["http://127.0.0.1:1"],"route-rule":{"rules":[
 {"enabled":true,"domain_suffix":["one.test"],"proxy_filter":"^proxy-a$","proxy_dns":"tcp://192.0.2.1"},
 {"enabled":true,"domain_suffix":["two.test"],"proxy_filter":"^proxy-b$","proxy_dns":"tcp://192.0.2.1"},
 {"enabled":true,"domain_suffix":["three.test"],"proxy_filter":"^proxy-a$","proxy_dns":"tcp://192.0.2.1"}]}}`
	tags := func(input string) map[string]string {
		servers := map[string]string{}
		for _, r := range buildChainConfig(t, input).DNS.Rules {
			if s := r.DefaultOptions.DomainSuffix; len(s) == 1 {
				servers[s[0]] = r.DefaultOptions.RouteOptions.Server
			}
		}
		return servers
	}
	initial := tags(settings)
	reordered := tags(strings.Replace(settings, `"enabled":true`, `"enabled":true,"list_order":4`, 1))
	changed := tags(strings.Replace(settings, "192.0.2.1", "192.0.2.2", 1))
	if initial["one.test"] == "" || initial["one.test"] != initial["three.test"] || initial["one.test"] != reordered["one.test"] {
		t.Error("one resolver and proxy should share a stable cache key")
	}
	if initial["two.test"] == "" || changed["one.test"] == "" {
		t.Fatal("missing resolver for a different detour or address")
	}
	if initial["one.test"] == initial["two.test"] || initial["one.test"] == changed["one.test"] {
		t.Error("different detours or resolvers must not share a cache key")
	}
	// Both filters match two proxies. Reordering renumbers selectors, so a
	// cold cache is fine, but neither resolver may reuse the other one's key.
	groups := strings.NewReplacer("^proxy-a$", "^proxy-", "^proxy-b$", "proxy-[ab]").Replace(settings)
	before := tags(groups)
	after := tags(strings.Replace(groups, `"enabled":true`, `"enabled":true,"list_order":4`, 1))
	for _, a := range []map[string]string{before, after} {
		if a["one.test"] == "" || a["two.test"] == "" || a["one.test"] != a["three.test"] {
			t.Fatalf("missing or inconsistent selector resolver: %v", a)
		}
		if a["one.test"] == before["two.test"] || a["one.test"] == after["two.test"] {
			t.Fatal("two selectors shared a resolver cache key")
		}
	}
}

func TestProxyRuleDNSWithExtraSecurity(t *testing.T) {
	o := buildChainConfig(t, `{"chain-status":"extra_security","extra-security":{"mode":"warp"},"connection-test-urls":["http://127.0.0.1:1"],
 "route-rule":{"rules":[{"enabled":true,"domain_suffix":["one.test"],"proxy_filter":"^proxy-a$","proxy_dns":"tcp://192.0.2.1"}]}}`)
	var rejected, refused bool
	for _, r := range o.Route.Rules {
		d := r.DefaultOptions
		if len(d.DomainSuffix) == 1 && d.DomainSuffix[0] == "one.test" {
			rejected = d.Action == C.RuleActionTypeReject
		}
	}
	for _, r := range o.DNS.Rules {
		d := r.DefaultOptions
		if len(d.DomainSuffix) == 1 && d.DomainSuffix[0] == "one.test" {
			refused = d.PredefinedOptions.Rcode != nil && *d.PredefinedOptions.Rcode == 5
		}
	}
	if !rejected || !refused {
		t.Fatalf("reject = %v, refuse = %v", rejected, refused)
	}
}

// The names of the connection tests (www.google.com is in the default list) have a rule of the core's own, whose
// group asks the direct servers too: an app's query must not reach it past a proxy_dns or a refused
// rule, while the core's own lookups, which have no inbound, still do.
func TestExclusiveDNSBeatsTestHosts(t *testing.T) {
	// the first rule that matches www.google.com, as sing-box takes them
	first := func(o *option.Options, client bool) option.DefaultDNSRule {
		for _, r := range o.DNS.Rules {
			d := r.DefaultOptions
			if len(d.Inbound) > 0 && !client {
				continue
			}
			if client && len(d.Inbound) > 0 && len(d.Inbound) != len(o.Inbounds) {
				t.Errorf("the rule covers %v of %d inbounds", d.Inbound, len(o.Inbounds))
			}
			if slices.Contains(d.Domain, "www.google.com") || slices.Contains(d.DomainSuffix, "google.com") {
				return d
			}
		}
		t.Fatal("no DNS rule for www.google.com")
		return option.DefaultDNSRule{}
	}
	const exclusive = `{"enabled":true,"list_order":2,"domain_suffix":["google.com"],"proxy_filter":%q,"proxy_dns":%q}`
	settings := func(strict bool, rules string) string {
		return fmt.Sprintf(`{"chain-status":"off","connection-test-urls":["https://www.google.com/generate_204"],"strict-proxy-filter":%t,"route-rule":{"rules":[%s]}}`, strict, rules)
	}
	for _, tc := range []struct {
		name, settings, want string
	}{
		{"proxy_dns", settings(false, fmt.Sprintf(exclusive, "^proxy-a$", "tcp://192.0.2.1")), "dns-rule-"},
		{"proxy_dns without a proxy", settings(false, fmt.Sprintf(exclusive, "^absent$", "tcp://192.0.2.1")), "refused"},
		{"strict filter", settings(true, fmt.Sprintf(exclusive, "^absent$", "")), "refused"},
		{"an earlier rule wins", settings(false, `{"enabled":true,"list_order":1,"outbound":"direct","domain":["www.google.com"]},`+
			fmt.Sprintf(exclusive, "^proxy-a$", "tcp://192.0.2.1")), DNSMultiDirectTag},
		{"nothing exclusive", settings(false, fmt.Sprintf(exclusive, "^proxy-a$", "")), DNSTestTag},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := buildChainConfig(t, tc.settings)
			got := first(o, true)
			server := got.RouteOptions.Server
			if code := got.PredefinedOptions.Rcode; got.Action == C.RuleActionTypePredefined && code != nil && *code == 5 {
				server = "refused"
			}
			if !strings.HasPrefix(server, tc.want) {
				t.Errorf("an app's query goes to %q, want %q", server, tc.want)
			}
			if server := first(o, false).RouteOptions.Server; server != DNSTestTag {
				t.Errorf("the core's own lookup goes to %q", server)
			}
		})
	}
}
