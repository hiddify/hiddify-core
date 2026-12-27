package config

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// hopsOf returns what each proxy of content's profile connects through, "" for directly.
func hopsOf(t *testing.T, content string) map[string]string {
	t.Helper()
	options, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: content}, false, DefaultHiddifyOptions(), false)
	require.NoError(t, err)
	hops := map[string]string{}
	add := func(tag string, options any) {
		if dialer, ok := options.(option.DialerOptionsWrapper); ok {
			hops[tag] = dialer.TakeDialerOptions().Detour.Tag
		}
	}
	for _, out := range options.Outbounds {
		if out.Tag != "direct" {
			add(out.Tag, out.Options)
		}
	}
	for _, end := range options.Endpoints {
		add(end.Tag, end.Options)
	}
	return hops
}

// Only WireGuard kept its dialer-proxy: every other type connected straight to its server, which saw
// the user's address.
func TestClashEveryTypeConnectsThroughItsDialerProxy(t *testing.T) {
	for kind, settings := range map[string]string{
		"ss":        "cipher: aes-128-gcm, password: p",
		"vmess":     "uuid: b831381d-6324-4d53-ad4f-8cda48b30811, alterId: 0, cipher: auto",
		"vless":     "uuid: b831381d-6324-4d53-ad4f-8cda48b30811, network: xhttp, xhttp-opts: {path: /}",
		"trojan":    "password: p",
		"socks5":    "username: u",
		"http":      "username: u",
		"hysteria":  "auth-str: p, up: 10, down: 10",
		"hysteria2": "password: p",
		"tuic":      "uuid: b831381d-6324-4d53-ad4f-8cda48b30811, password: p",
		"anytls":    "password: p",
		"wireguard": "ip: 10.0.0.2, private-key: k, public-key: k",
	} {
		t.Run(kind, func(t *testing.T) {
			hops := hopsOf(t, clashGood+`
  - {name: exit, type: `+kind+`, server: 192.0.2.9, port: 1, dialer-proxy: good, `+settings+`}
`)
			require.Equal(t, map[string]string{"good": "", "exit": "good"}, hops)
		})
	}
}

func TestClashHopOfAShadowTLSProxyIsBelowIt(t *testing.T) {
	hops := hopsOf(t, clashGood+`
  - {name: exit, type: ss, server: 192.0.2.9, port: 1, cipher: aes-128-gcm, password: p, dialer-proxy: good, plugin: shadow-tls, plugin-opts: {host: example.com, password: p, version: 3}}
`)
	require.Equal(t, map[string]string{"good": "", "exit": "exit-shadowtls §hide§", "exit-shadowtls §hide§": "good"}, hops)
}

func TestClashDialerProxyOfAGroup(t *testing.T) {
	const exit = "type: trojan, server: 192.0.2.9, port: 1, password: p"
	tags, skipped, err := parseSkipping(t, clashGood+`
  - {name: broken, type: snell, server: 192.0.2.2, port: 1}
  - {name: by group, `+exit+`, dialer-proxy: outer}
  - {name: in its group, `+exit+`, dialer-proxy: mine}
  - {name: past direct, `+exit+`, dialer-proxy: DIRECT}
  - {name: plain, type: direct}
  - {name: past plain, `+exit+`, dialer-proxy: plain}
  - {name: direct group, `+exit+`, dialer-proxy: straight}
  - {name: refused, `+exit+`, dialer-proxy: REJECT}
  - {name: unknown, `+exit+`, dialer-proxy: nowhere}
  - {name: provider, `+exit+`, dialer-proxy: from provider}
  - {name: loop 1, `+exit+`, dialer-proxy: loop 2}
  - {name: loop 2, `+exit+`, dialer-proxy: loop 1}
  - {name: itself, `+exit+`, dialer-proxy: itself}
proxy-groups:
  - {name: outer, type: select, proxies: [inner, by group]}
  - {name: inner, type: url-test, proxies: [outer, broken, good]}
  - {name: mine, type: select, proxies: [in its group, good]}
  - {name: straight, type: select, proxies: [DIRECT, good]}
  - {name: from provider, type: select, use: [x]}
`)
	require.NoError(t, err)
	require.Equal(t, []string{"by group", "direct group", "good", "in its group", "past direct", "past plain"}, tags)
	require.Equal(t, 8, skipped.Count) // broken, the direct one, and each one whose hop is not there
}

// A relay goes through its proxies in order: the first is reached directly, the last is the exit.
func TestClashRelay(t *testing.T) {
	const plain = "type: trojan, server: 192.0.2.9, port: 1, password: p"
	hops := hopsOf(t, clashGood+`
  - {name: middle, `+plain+`}
  - {name: exit, `+plain+`}
  - {name: wg, type: wireguard, server: 192.0.2.3, port: 1, ip: 10.0.0.2, private-key: k, public-key: k}
  - {name: stls, type: ss, server: 192.0.2.9, port: 1, cipher: aes-128-gcm, password: p, plugin: shadow-tls, plugin-opts: {host: example.com, password: p, version: 3}}
proxy-groups:
  - {name: pick, type: select, proxies: [exit, good]}
  - {name: long, type: relay, proxies: [good, DIRECT, middle, pick]}
  - {name: first wg, type: relay, proxies: [wg, exit]}
  - {name: last stls, type: relay, proxies: [good, stls]}
  - {name: one, type: relay, proxies: [good]}
`)
	require.Equal(t, map[string]string{
		"good": "", "middle": "", "exit": "", "wg": "",
		"stls": "stls-shadowtls §hide§", "stls-shadowtls §hide§": "",
		"long 2 §hide§": "good", "long": "long 2 §hide§",
		"first wg":  "wg",
		"last stls": "last stls-shadowtls §hide§", "last stls-shadowtls §hide§": "good",
	}, hops)

	_, skipped, err := parseSkipping(t, clashGood+`
  - {name: wg, type: wireguard, server: 192.0.2.3, port: 1, ip: 10.0.0.2, private-key: k, public-key: k}
  - {name: hopped, `+plain+`, dialer-proxy: good}
proxy-groups:
  - {name: last wg, type: relay, proxies: [good, wg]}
  - {name: other hop, type: relay, proxies: [good, hopped]}
`)
	require.NoError(t, err)
	require.Equal(t, 2, skipped.Count)
	require.Equal(t, "relay: WireGuard can only be the first proxy of a relay", skipped.FirstReason)
}

func TestClashGroupThatIncludesEveryProxy(t *testing.T) {
	const exit = "type: trojan, server: 192.0.2.9, port: 1, password: p"
	for group, hop := range map[string]string{
		"include-all: true": "good",
		"include-all-proxies: true, filter: 'nothing`(?i)^OTHER'":        "other",
		"include-all: true, exclude-filter: ^good":                       "other",
		"include-all: true, exclude-type: Trojan|Direct":                 "other",
		"include-all: true, filter: '^(?!.*good).*$'":                    "other",
		"include-all: true, filter: '('":                                 "",
		"proxies: [other], include-all: true":                            "other",
		"include-all: true, exclude-type: trojan, exclude-filter: other": "",
	} {
		hops := hopsOf(t, clashGood+`
  - {name: other, type: socks5, server: 192.0.2.8, port: 1}
  - {name: exit, `+exit+`, dialer-proxy: G}
proxy-groups:
  - {name: G, type: select, `+group+`}
`)
		got, found := hops["exit"]
		require.Equal(t, hop != "", found, group)
		require.Equal(t, hop, got, group)
	}
}

func TestClashProxyThroughARelay(t *testing.T) {
	const plain = "type: trojan, server: 192.0.2.9, port: 1, password: p"
	hops := hopsOf(t, clashGood+`
  - {name: second, `+plain+`}
  - {name: exit, `+plain+`, dialer-proxy: chain}
proxy-groups:
  - {name: chain, type: relay, proxies: [good, second]}
`)
	require.Equal(t, map[string]string{"good": "", "second": "", "chain": "good", "exit": "chain"}, hops)
}

// Names the app has for its own outbounds: the profile was refused, or did not start.
func TestClashNamesOfTheApp(t *testing.T) {
	const plain = "type: trojan, server: 192.0.2.9, port: 1, password: p"
	for _, name := range []string{"select", "lowest", "balance", "direct", "bypass", "block", "urltest"} {
		for _, content := range []string{
			clashGood + "  - {name: " + name + ", " + plain + "}\n  - {name: exit, " + plain + ", dialer-proxy: " + name + "}\n",
			clashGood + "  - {name: second, " + plain + "}\n  - {name: exit, " + plain + ", dialer-proxy: " + name + "}\nproxy-groups:\n  - {name: " + name + ", type: relay, proxies: [good, second]}\n",
		} {
			hops := hopsOf(t, content)
			require.Equal(t, name+" § 2", hops["exit"], name)
			parsed, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: content}, false, DefaultHiddifyOptions(), false)
			require.NoError(t, err)
			options, err := BuildConfig(libbox.BaseContext(nil), DefaultHiddifyOptions(), &ReadOptions{Options: parsed})
			require.NoError(t, err, name)
			require.NoError(t, libbox.CheckConfigOptions(options), name)
		}
	}
	hops := hopsOf(t, clashGood+`
  - {name: a, type: ss, server: 192.0.2.9, port: 1, cipher: aes-128-gcm, password: p, plugin: shadow-tls, plugin-opts: {host: example.com, password: p, version: 3}}
  - {name: a-shadowtls, `+plain+`}
`)
	require.Contains(t, hops, "a-shadowtls § 2")
}

// Names that the parts of a relay would have.
func TestClashNamesOfTheRelaysParts(t *testing.T) {
	const plain = "type: trojan, server: 192.0.2.9, port: 1, password: p"
	hops := hopsOf(t, clashGood+`
  - {name: stls, type: ss, server: 192.0.2.9, port: 1, cipher: aes-128-gcm, password: p, plugin: shadow-tls, plugin-opts: {host: example.com, password: p, version: 3}}
  - {name: R-shadowtls, `+plain+`}
  - {name: R 2 §hide§, `+plain+`}
  - {name: middle, `+plain+`}
proxy-groups:
  - {name: R, type: relay, proxies: [good, middle, stls]}
`)
	require.Equal(t, "", hops["R-shadowtls"])
	require.Equal(t, "R-shadowtls § 2 §hide§", hops["R"])
	require.Equal(t, "R 2 §hide§ § 2", hops["R-shadowtls § 2 §hide§"])
	require.Equal(t, "good", hops["R 2 §hide§ § 2"])
}

func TestClashManyGroupsThatIncludeEveryProxy(t *testing.T) {
	var proxies, groups strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&proxies, "  - {name: p%d, type: trojan, server: 192.0.2.9, port: 1, password: p, dialer-proxy: G%d}\n", i, i)
		fmt.Fprintf(&groups, "  - {name: G%d, type: select, include-all: true, filter: '(?!p).*%d$'}\n", i, i)
	}
	started := time.Now()
	config, _ := readClashConfig([]byte(clashGood + proxies.String() + "proxy-groups:\n" + groups.String()))
	require.Less(t, time.Since(started), 15*time.Second)
	require.Len(t, config.proxies, 1)
}

// Many proxies through a group of them all: the time grew with the third power of their number.
func TestClashManyProxiesThroughAGroupOfThemAll(t *testing.T) {
	for _, last := range []string{"", "good"} {
		var proxies, members strings.Builder
		for i := range 3000 {
			fmt.Fprintf(&proxies, "  - {name: p%d, type: trojan, server: 192.0.2.9, port: 1, password: p, dialer-proxy: G}\n", i)
			fmt.Fprintf(&members, "p%d, ", i)
		}
		started := time.Now()
		config, _ := readClashConfig([]byte(clashGood + proxies.String() + "proxy-groups:\n  - {name: G, type: select, proxies: [" + members.String() + last + "]}\n"))
		require.Less(t, time.Since(started), 10*time.Second)
		if last == "" {
			require.Len(t, config.proxies, 1)
			continue
		}
		require.Len(t, config.proxies, 3001)
		for _, proxy := range config.proxies[1:] {
			require.Equal(t, "good", proxy.hop)
		}
	}
}

func TestSingboxProxyWithATagOfTheApp(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	for _, tag := range []string{"select", "lowest", "balance"} {
		content := `{"outbounds":[` + ss(tag, "192.0.2.1", 1) + `,` + ssVia("exit", "192.0.2.2", 1, tag) + `]}`
		require.Equal(t, map[string]string{tag + " § 2": "", "exit": tag + " § 2"}, hopsOf(t, content))
		parsed, err := ParseConfig(ctx, &ReadOptions{Content: content}, false, DefaultHiddifyOptions(), false)
		require.NoError(t, err)
		options, err := BuildConfig(ctx, DefaultHiddifyOptions(), &ReadOptions{Options: parsed})
		require.NoError(t, err)
		require.NoError(t, libbox.CheckConfigOptions(options))

		// the app's own config, imported again
		again, err := options.MarshalJSONContext(ctx)
		require.NoError(t, err)
		parsed, err = ParseConfig(ctx, &ReadOptions{Content: string(again)}, false, DefaultHiddifyOptions(), false)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"exit", tag + " § 2"}, UserProxyTags(parsed))
	}
}
