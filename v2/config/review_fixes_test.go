package config

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/encodify"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

func randomPEM(r *rand.Rand, name string, size int) string {
	der := make([]byte, size)
	r.Read(der)
	text := base64.StdEncoding.EncodeToString(der)
	lines := "-----BEGIN " + name + "-----\n"
	for len(text) > 64 {
		lines, text = lines+text[:64]+"\n", text[64:]
	}
	return lines + text + "\n-----END " + name + "-----\n"
}

// 3 of 100 OpenVPN profiles were "locked: enter its password": a line of a certificate looked like a
// locked text.
func TestOrdinaryContentIsNotLocked(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	lookedLocked := 0
	for i := 0; i < 400; i++ {
		profile := "client\ndev tun\nremote 203.0.113.1 1194\n<ca>\n" + randomPEM(r, "CERTIFICATE", 900) + "</ca>\n<cert>\n" +
			randomPEM(r, "CERTIFICATE", 900) + "</cert>\n<key>\n" + randomPEM(r, "PRIVATE KEY", 1200) + "</key>\n"
		if _, err := encodify.Decode(profile); errors.Is(err, encodify.ErrNeedSecret) {
			lookedLocked++
		}
		if u, err := Unprotect(context.Background(), []byte(profile)); err != nil || string(u.Content) != profile {
			t.Fatalf("profile %d: %v", i, err)
		}
	}
	if lookedLocked == 0 {
		t.Fatal("no profile looks locked to encodify: the test shows nothing")
	}
}

// What the shortcuts of looksEncodified do not know is read as a config before a password is asked for.
func TestConfigThatLooksLocked(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 200000; i++ {
		key := make([]byte, 32)
		r.Read(key)
		conf := "# home\n[Interface]\nPrivateKey = " + base64.StdEncoding.EncodeToString(key) + "\nAddress = 10.0.0.2/32\n" +
			"[Peer]\nPublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=\nEndpoint = 203.0.113.1:51820\nAllowedIPs = 0.0.0.0/0\n"
		if _, err := encodify.Decode(conf); !errors.Is(err, encodify.ErrNeedSecret) {
			continue
		}
		if _, err := ParseConfig(ctx, &ReadOptions{Content: conf}, false, nil, false); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("no conf looks locked to encodify: the test shows nothing")
}

func TestLockedTextAsksForItsPassword(t *testing.T) {
	const link = "vless://b831381d-6324-4d53-ad4f-8cda48b30811@203.0.113.1:443?security=tls&sni=example.com#n"
	for _, method := range encodify.Methods {
		if method == encodify.MethodCompressed {
			continue // takes no lock
		}
		for _, lang := range encodify.Langs {
			for _, content := range []string{link, "a", `{"outbounds":[]}`} {
				text, err := encodify.Encode([]byte(content), encodify.Options{Method: method, Lang: lang, Secret: "secret"})
				if err != nil {
					t.Fatal(err)
				}
				ctx := libbox.BaseContext(nil)
				if _, err := Unprotect(ctx, []byte(text)); !errors.Is(err, ErrNeedPassword) {
					t.Errorf("%s %s %q: %v, want ErrNeedPassword", method, lang, content, err)
				}
				u, err := Unprotect(WithSecrets(ctx, Secrets{Password: "secret"}), []byte(text))
				if err != nil || string(u.Content) != content {
					t.Errorf("%s %s %q with its password: %v", method, lang, content, err)
				}
				// and a text without a lock, which may be a link as it is in base64
				text, _ = encodify.Encode([]byte(content), encodify.Options{Method: method, Lang: lang})
				if u, err := Unprotect(ctx, []byte(text)); err != nil || string(u.Content) != content {
					t.Errorf("%s %s %q unlocked: %v", method, lang, content, err)
				}
			}
		}
	}
}

// 8000 vmess links in base64 took over 2 minutes: encodify read them as one number.
func TestLargeBase64Subscription(t *testing.T) {
	var links strings.Builder
	for i := 0; i < 8000; i++ {
		links.WriteString("vmess://" + base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(
			`{"v":"2","ps":"Server %d","add":"203.0.113.1","port":"443","id":"b831381d-6324-4d53-ad4f-8cda48b30811","net":"ws","host":"example.com","path":"/ws","tls":"tls"}`, i))) + "\n")
	}
	text := base64.StdEncoding.EncodeToString([]byte(links.String()))
	start := time.Now()
	if u, err := Unprotect(context.Background(), []byte(text)); err != nil || string(u.Content) != text {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}

func hopConfig(t *testing.T, status, hop string) *option.Options {
	t.Helper()
	opts := chainTestOptions(t, `{"chain-status":"`+status+`"}`)
	hopOptions := ChainHopOptions{Mode: ChainModeProfile, Profile: ChainProfileOptions{Content: hop}}
	opts.ExtraSecurity, opts.Unblocker = hopOptions, hopOptions
	options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
	if err != nil {
		t.Fatal(err)
	}
	return options
}

// Every reference between the proxies of the hop's profile follows their renaming; one to a proxy the
// hop does not take is cleared.
func TestChainProfileReferences(t *testing.T) {
	const hop = `{"outbounds":[
		{"type":"socks","tag":"helper §hide§","server":"203.0.113.1","server_port":1080},
		{"type":"psiphon","tag":"psiphon"},
		{"type":"fallback","tag":"group","outbounds":["layer"]},
		{"type":"socks","tag":"layer","server":"203.0.113.2","server_port":1080},
		{"type":"masque","tag":"masque","handshake_detour":"helper §hide§"},
		{"type":"masque","tag":"masque psiphon","handshake_detour":"psiphon"},
		{"type":"vless","tag":"xhttp","server":"203.0.113.3","server_port":443,"uuid":"b831381d-6324-4d53-ad4f-8cda48b30811","detour":"layer",
			"transport":{"type":"xhttp","mode":"auto","download":{"server":"203.0.113.4","server_port":443,"detour":"layer"}}}
	],"endpoints":[{"type":"warp","tag":"warp","mode":"masque","masque":{"enabled":true,"handshake_detour":"helper §hide§"}}]}`
	for _, status := range []string{ChainStatusExtraSecurity, ChainStatusUnblocker} {
		options := hopConfig(t, status, hop)
		tags := map[string]bool{}
		for _, out := range options.Outbounds {
			tags[out.Tag] = true
		}
		check := func(what, tag string) {
			t.Helper()
			if !tags[tag] {
				t.Errorf("%s: %s names %q, which is not in the config", status, what, tag)
			}
		}
		seen := 0
		for _, out := range options.Outbounds {
			switch o := out.Options.(type) {
			case *option.MASQUEOutboundOptions:
				seen++
				if strings.HasPrefix(out.Tag, "masque psiphon") {
					if o.HandshakeDetour != "" {
						t.Errorf("%s: the handshake still names the Psiphon that was left out: %q", status, o.HandshakeDetour)
					}
					continue
				}
				check("masque", o.HandshakeDetour)
			case *option.VLESSOutboundOptions:
				seen++
				check("download", o.Transport.XHTTPOptions.Download.Detour)
				check("vless", o.Detour.Tag)
			case *option.FallbackOutboundOptions:
				t.Errorf("%s: the hop took the group %q", status, out.Tag)
			}
		}
		for _, end := range options.Endpoints {
			if warp, ok := end.Options.(*option.WARPEndpointOptions); ok {
				seen++
				check("warp", warp.MASQUE.HandshakeDetour)
			}
		}
		if seen != 4 {
			t.Fatalf("%s: %d of the 4 proxies with references are in the config", status, seen)
		}
	}
}

// The filters and the stable tags follow a handshake_detour as they do a detour.
func TestHandshakeDetourIsAReference(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	const profile = `{"outbounds":[{"type":"socks","tag":"helper","server":"203.0.113.1","server_port":1080},
		{"type":"masque","tag":"tunnel","handshake_detour":"helper"},{"type":"socks","tag":"other","server":"203.0.113.2","server_port":1080}]}`
	input, err := ReadSingOptions(ctx, &ReadOptions{Content: profile})
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := StableProxyTags(ctx, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range items {
		if items[i].Tag == "helper" {
			items[i].Tag = "helper before"
		}
	}
	if _, renamed, err := StableProxyTags(ctx, input, items); err != nil || renamed != 1 {
		t.Fatal(renamed, err)
	}
	if got := input.Outbounds[1].Options.(*option.MASQUEOutboundOptions).HandshakeDetour; got != "helper before" {
		t.Errorf("handshake_detour is %q after its helper was renamed", got)
	}
	KeepOnlyProxies(ctx, input, map[string]bool{"tunnel": true})
	if tags := UserProxyTags(input); !slices.Equal(tags, []string{"helper before", "tunnel"}) {
		t.Errorf("kept %q", tags)
	}
}

// The DNS rules of the app's rule list answer AAAA as the built-in ones do.
func TestAppRulesDNSStrategy(t *testing.T) {
	const rules = `,"route-rule":{"rules":[
		{"list_order":0,"enabled":true,"outbound":"direct","domain_suffix":["ir"]},
		{"list_order":1,"enabled":true,"outbound":"proxy","domain_suffix":["example.com"]},
		{"list_order":2,"enabled":true,"outbound":"proxy","domain_suffix":["one.example"],"proxy_filter":"proxy-a"}]}}`
	type answer struct {
		strategy option.DomainStrategy
		via      string
	}
	strategyOf := func(settings string, hostIPv4 bool) map[string]answer {
		had := hostHasIPv4
		hostHasIPv4 = func() bool { return hostIPv4 }
		defer func() { hostHasIPv4 = had }()
		answers := map[string]answer{}
		for _, rule := range buildChainConfig(t, settings+rules).DNS.Rules {
			if suffix := rule.DefaultOptions.DomainSuffix; len(suffix) == 1 {
				route := rule.DefaultOptions.RouteOptions
				answers[suffix[0]] = answer{route.Strategy, route.IPv6ByOutbound}
			}
		}
		return answers
	}
	v4 := option.DomainStrategy(C.DomainStrategyIPv4Only)
	for name, got := range map[string]map[string]answer{
		"ipv6 off":              strategyOf(`{"region":"other","ipv6-mode":"ipv4_only"`, true),
		"ipv6 off, kill switch": strategyOf(`{"region":"other","ipv6-mode":"ipv4_only","enable-tun":true,"kill-switch":true`, true),
		"ipv6 mode not set":     strategyOf(`{"region":"other"`, true),
	} {
		for _, suffix := range []string{"ir", "example.com", "one.example"} {
			if got[suffix] != (answer{v4, ""}) {
				t.Errorf("%s: %s gets %+v, want only IPv4", name, suffix, got[suffix])
			}
		}
	}
	v6 := option.DomainStrategy(C.DomainStrategyPreferIPv6)
	for name, got := range map[string]map[string]answer{
		"ipv6 preferred": strategyOf(`{"region":"other","ipv6-mode":"prefer_ipv6"`, true),
		"ipv6-only host": strategyOf(`{"region":"other","ipv6-mode":"ipv4_only"`, false),
	} {
		for suffix, via := range map[string]string{"ir": OutboundDirectTag, "example.com": OutboundSelectTag, "one.example": "proxy-a"} {
			if got[suffix] != (answer{v6, via}) {
				t.Errorf("%s: %s gets %+v, want %v via %s", name, suffix, got[suffix], v6, via)
			}
		}
	}
	if got := strategyOf(`{"region":"other","ipv6-mode":"ipv4_only","direct-dns-domain-strategy":"prefer_ipv6"`, true)["ir"].strategy; got != v6 {
		t.Errorf("an explicit IPv6 strategy became %v", got)
	}
}

// The selector does not start with a default it does not have.
func TestDefaultMarkIsAMember(t *testing.T) {
	const one = `{"outbounds":[{"type":"socks","tag":"a §default§","server":"203.0.113.1","server_port":1080}]}`
	const two = `{"outbounds":[{"type":"socks","tag":"b","server":"203.0.113.1","server_port":1080},
		{"type":"socks","tag":"a §default§ § 1","server":"203.0.113.1","server_port":1081}]}`
	for _, tc := range []struct{ profile, settings, want string }{
		{one, `{}`, "a §default§"}, {two, `{"default-proxy":"first"}`, "a §default§ § 1"}, {two, `{}`, OutboundURLTestTag},
	} {
		options, err := BuildConfig(libbox.BaseContext(nil), chainTestOptions(t, tc.settings), &ReadOptions{Content: tc.profile})
		if err != nil {
			t.Fatal(err)
		}
		selector := options.Outbounds[0].Options.(*option.SelectorOutboundOptions)
		if selector.Default.Tag != tc.want || !slices.Contains(option.OutboundTags(selector.Outbounds), selector.Default.Tag) {
			t.Errorf("default %q of %q, want %q", selector.Default, selector.Outbounds, tc.want)
		}
	}
}

// An encrypted profile still opens on the way the core reads it.
func TestFieldsConfigOpens(t *testing.T) {
	private, public, err := confenc.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	defer confenc.SetPrivateKeyForTest(private, public)()
	sealed, err := confenc.EncryptFields([]byte(chainTestProfile), confenc.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: string(sealed)}, false, nil, false); err != nil {
		t.Fatal(err)
	}
}

func TestStrictProxyFilter(t *testing.T) {
	for _, tc := range []struct {
		name, filter, want string
		strict             bool
	}{
		{"missing", "absent", "", true},
		{"extra security", "^proxy-a$", "", true},
		{"invalid", "[", "", true},
		{"legacy", "absent", OutboundSelectTag, false},
		{"unfiltered", "", OutboundSelectTag, true},
		{"matched", "^PROXY-A$", "proxy-a", true},
		{"unknown outbound", "absent", OutboundSelectTag, false},
		{"strict unknown outbound", "absent", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := `"chain-status":"off"`
			if tc.name == "extra security" {
				chain = `"chain-status":"extra_security","extra-security":{"mode":"warp"}`
			}
			settings := fmt.Sprintf(`{%s,"connection-test-urls":["http://127.0.0.1:7443"],"strict-proxy-filter":%t,
				"route-rule":{"rules":[{"enabled":true,"outbound":"proxy","domain_suffix":["protected.test"],"proxy_filter":%q}]}}`, chain, tc.strict, tc.filter)
			if strings.HasSuffix(tc.name, "unknown outbound") {
				settings = strings.Replace(settings, `"outbound":"proxy"`, `"outbound":42`, 1)
			}
			o := buildChainConfig(t, settings)
			routes, answers := 0, 0
			for _, r := range o.Route.Rules {
				rule := r.DefaultOptions
				if !slices.Contains(rule.DomainSuffix, "protected.test") {
					continue
				}
				routes++
				if tc.want == "" {
					if rule.Action != C.RuleActionTypeReject {
						t.Errorf("unavailable filter routed to %q", rule.RouteOptions.Outbound.Tag)
					}
				} else if rule.RouteOptions.Outbound.Tag != tc.want {
					t.Errorf("route = %q, want %q", rule.RouteOptions.Outbound.Tag, tc.want)
				}
			}
			for _, r := range o.DNS.Rules {
				rule := r.DefaultOptions
				// the copy for the apps alone is TestExclusiveDNSBeatsTestHosts's
				if !slices.Contains(rule.DomainSuffix, "protected.test") || len(rule.Inbound) > 0 {
					continue
				}
				answers++
				if tc.want == "" {
					code := rule.PredefinedOptions.Rcode
					if rule.Action != C.RuleActionTypePredefined || code == nil || *code != 5 {
						t.Errorf("want REFUSED, got %q via %q", rule.Action, rule.RouteOptions.Server)
					}
				} else if rule.RouteOptions.Server != DNSMultiRemoteTag {
					t.Errorf("DNS = %q", rule.RouteOptions.Server)
				}
			}
			if routes != 1 || answers != 1 {
				t.Fatalf("got %d routes and %d DNS rules", routes, answers)
			}
		})
	}
}

func TestIsolatedFailureChecks(t *testing.T) {
	const dns = "tcp://192.0.2.1:53"
	for _, tc := range []struct {
		name            string
		strict, enabled bool
		filter, dns     string
		isolated        bool
	}{
		{"ordinary group", false, true, "^proxy-", "", false},
		{"strict group", true, true, "^proxy-", "", true},
		{"per-rule DNS group", false, true, "^proxy-", dns, true},
		{"strict single proxy", true, true, "^proxy-a$", "", false},
		{"per-rule DNS single proxy", false, true, "^proxy-a$", dns, false},
		{"no filter", true, true, "", "", false},
		{"no match", true, true, "^missing$", "", false},
		{"disabled rule", true, false, "^proxy-", dns, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := buildChainConfig(t, fmt.Sprintf(`{"chain-status":"off","strict-proxy-filter":%t,"route-rule":{"rules":[{"enabled":%t,"outbound":"proxy","domain_suffix":["protected.test"],"proxy_filter":%q,"proxy_dns":%q}]}}`, tc.strict, tc.enabled, tc.filter, tc.dns))
			check := o.Experimental.Monitoring.FailureCheck
			if check == nil || check.DisableComparison != tc.isolated {
				t.Fatalf("failure check = %+v, want disable_comparison = %t", check, tc.isolated)
			}
		})
	}
}

func TestSingleProxyWithRuleGroupMarker(t *testing.T) {
	profile := strings.Replace(chainTestProfile, "proxy-a", "proxy-a §rule-1§", 1)
	o := builtConfig(t, `{"chain-status":"off","strict-proxy-filter":true,"route-rule":{"rules":[{"enabled":true,"outbound":"proxy","domain_suffix":["protected.test"],"proxy_filter":"^proxy-a"}]}}`, profile)
	if o.Experimental.Monitoring.FailureCheck.DisableComparison {
		t.Fatal("a single proxy with a group marker in its name disabled comparisons")
	}
}
