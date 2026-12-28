package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

const testUUID = "6f9d4a9e-2d1c-4c7e-9a7b-3b2b0b6e1c11"

func testVLESS(tag, more string) string {
	return fmt.Sprintf(`{"type":"vless","tag":"%s","server":"192.0.2.1","server_port":443,"uuid":"%s"%s}`, tag, testUUID, more)
}

// parseAndBuild reads content as an added profile is, and builds and checks the config of it.
func parseAndBuild(t *testing.T, content string, opt *HiddifyOptions) *option.Options {
	t.Helper()
	ctx := libbox.BaseContext(nil)
	stored, err := ParseConfigBytes(ctx, &ReadOptions{Content: content}, false, nil, false)
	require.NoError(t, err)
	if opt == nil {
		opt = DefaultHiddifyOptions()
	}
	built, err := BuildConfig(ctx, opt, &ReadOptions{Content: string(stored)})
	require.NoError(t, err)
	require.NoError(t, libbox.CheckConfigOptions(built))
	return built
}

func detourOf(t *testing.T, options *option.Options, tag string) string {
	t.Helper()
	for _, out := range options.Outbounds {
		if out.Tag == tag {
			return out.Options.(option.DialerOptionsWrapper).TakeDialerOptions().Detour.Tag
		}
	}
	for _, end := range options.Endpoints {
		if end.Tag == tag {
			return end.Options.(option.DialerOptionsWrapper).TakeDialerOptions().Detour.Tag
		}
	}
	t.Fatal("no ", tag)
	return ""
}

// The groups and direct outbounds of a profile are not in the built config, and a detour to one kept the VPN
// from starting.
func TestDetourToAGroupOrDirect(t *testing.T) {
	built := parseAndBuild(t, `{"outbounds":[`+strings.Join([]string{
		testVLESS("a", `,"detour":"auto"`), testVLESS("b", `,"detour":"pick"`), testVLESS("c", `,"detour":"direct"`),
		testVLESS("d", `,"detour":"nested"`), testVLESS("e", `,"detour":"plain"`), testVLESS("g", `,"detour":"stop"`),
		testVLESS("h", `,"detour":"g"`), testVLESS("f1", ""), testVLESS("f2", ""),
		`{"type":"urltest","tag":"auto","outbounds":["f1","f2"]}`,
		`{"type":"selector","tag":"pick","outbounds":["f1","f2"],"default":"f2"}`,
		`{"type":"selector","tag":"nested","outbounds":["auto","f2"]}`,
		`{"type":"direct","tag":"direct"}`, `{"type":"direct","tag":"plain"}`, `{"type":"block","tag":"stop"}`,
		`{"type":"fallback","tag":"fall","outbounds":["auto","direct","stop","f2"]}`,
	}, ",")+`]}`, nil)
	for tag, detour := range map[string]string{"a": "f1", "b": "f2", "c": "", "d": "f1", "e": "", "f1": ""} {
		require.Equal(t, detour, detourOf(t, built, tag), tag)
	}
	// what goes through a block, and through that, has no other way
	require.NotContains(t, selectorItems(built), "g")
	require.NotContains(t, selectorItems(built), "h")
	for _, out := range built.Outbounds {
		if group, ok := out.Options.(*option.FallbackOutboundOptions); ok {
			require.Equal(t, []string{"f1", OutboundDirectTag, "f2"}, group.Outbounds)
		}
	}
}

// "keep chosen" dropped the members of the group a kept proxy goes through.
func TestKeepOnlyProxiesWithADetourToAGroup(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	input, err := ReadSingOptions(ctx, &ReadOptions{Content: `{"outbounds":[` + testVLESS("a", `,"detour":"auto"`) + `,` + testVLESS("f1", "") + `,` + testVLESS("f2", "") +
		`,{"type":"urltest","tag":"auto","outbounds":["f1","f2"]}]}`})
	require.NoError(t, err)
	require.Equal(t, 1, KeepOnlyProxies(ctx, input, map[string]bool{"a": true}))
	built, err := BuildConfig(ctx, DefaultHiddifyOptions(), &ReadOptions{Options: input})
	require.NoError(t, err)
	require.Equal(t, "f1", detourOf(t, built, "a"))
	require.NoError(t, libbox.CheckConfigOptions(built))
}

// A profile's DNS servers are not kept, and a proxy that names one for its address could not be made.
func TestDomainResolverOfAProfile(t *testing.T) {
	content := `{"dns":{"servers":[{"type":"local","tag":"local"}]},"outbounds":[
		{"type":"vless","tag":"a","server":"a.example","server_port":443,"uuid":"` + testUUID + `","domain_resolver":"local"},
		{"type":"bond","tag":"b","outbounds":[{"download_ratio":100,"upload_ratio":100,"outbound":{"type":"socks","server":"b.example","server_port":1,"domain_resolver":{"server":"local"}}}]}]}`
	built := parseAndBuild(t, content, nil)
	// also one stored before
	stored, err := BuildConfig(libbox.BaseContext(nil), DefaultHiddifyOptions(), &ReadOptions{Content: strings.Replace(content, `"dns":{"servers":[{"type":"local","tag":"local"}]},`, "", 1)})
	require.NoError(t, err)
	for _, options := range []*option.Options{built, stored} {
		for _, out := range withLegs(options.Outbounds) {
			if wrapper, ok := out.Options.(option.DialerOptionsWrapper); ok {
				require.Nil(t, wrapper.TakeDialerOptions().DomainResolver, out.Tag)
			}
		}
	}
}

// The engine takes an outbound without a tag; the app's groups had a member that is not there.
func TestUntaggedProxies(t *testing.T) {
	built := parseAndBuild(t, strings.Replace(testVLESS("", ""), `"tag":"",`, "", 1), nil)
	require.Equal(t, []string{"vless"}, selectorItems(built))

	wireguard := func(server string) string {
		return `{"type":"wireguard","address":["10.0.0.2/32"],"private_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=","peers":[{"address":"` + server +
			`","port":1,"public_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=","allowed_ips":["0.0.0.0/0"]}]}`
	}
	built = parseAndBuild(t, `{"outbounds":[`+testVLESS("wireguard", "")+`],"endpoints":[`+wireguard("192.0.2.1")+`,`+wireguard("192.0.2.2")+`]}`, nil)
	var servers, tags []string
	for _, end := range built.Endpoints {
		servers = append(servers, end.Options.(*option.WireGuardEndpointOptions).Peers[0].Address)
		tags = append(tags, end.Tag)
	}
	require.Equal(t, []string{"192.0.2.1", "192.0.2.2"}, servers)
	require.Len(t, slices.Compact(append(tags, "wireguard")), 3)
}

// The legs of a bond are outbounds as the others are: the user's fragment, the engine of their TLS and the
// unblocker hop, which a leg went past.
func TestBondLegsArePatched(t *testing.T) {
	opt := chainTestOptions(t, `{"chain-status":"unblocker","unblocker":{"mode":"psiphon"}}`)
	opt.TLSTricks.EnableFragment, opt.TLSTricks.FragmentSize, opt.TLSTricks.FragmentSleep = true, "1-10", "1-2"
	built := parseAndBuild(t, `{"outbounds":[{"type":"bond","tag":"b","outbounds":[
		{"download_ratio":50,"upload_ratio":50,"outbound":`+testVLESS("leg", `,"tls":{"enabled":true,"server_name":"a.example"}`)+`},
		{"download_ratio":50,"upload_ratio":50,"outbound":`+testVLESS("leg2", `,"detour":"p"`)+`}]},`+testVLESS("p", "")+`]}`, opt)
	for _, out := range built.Outbounds {
		if bond, ok := out.Options.(*option.BondOutboundOptions); ok {
			leg, leg2 := bond.Outbounds[0].Outbound.Options.(*option.VLESSOutboundOptions), bond.Outbounds[1].Outbound.Options.(*option.VLESSOutboundOptions)
			require.Equal(t, ChainHopTag(ChainStatusUnblocker, ChainModePsiphon), leg.Detour.Tag)
			require.True(t, leg.TLSFragment.Enabled)
			require.NotNil(t, leg.TLS.UTLS)
			require.Equal(t, "p", leg2.Detour.Tag)
			return
		}
	}
	t.Fatal("no bond")
}

// "dns.google:53" was read as a URL with the scheme "dns.google", and the VPN did not start.
func TestDNSAddressWithoutAScheme(t *testing.T) {
	for address, want := range map[string]string{
		"dns.google:53": "dns.google", "localhost:5353": "localhost", "8.8.8.8": "8.8.8.8", " 9.9.9.9:53 ": "9.9.9.9",
		"2001:4860:4860::8888": "2001:4860:4860::8888", "[2001:4860:4860::8888]:53": "2001:4860:4860::8888", "udp://1.0.0.1": "1.0.0.1",
	} {
		opt := DefaultHiddifyOptions()
		opt.DirectDnsAddress, opt.RemoteDnsAddress = address, address
		built, err := BuildConfig(libbox.BaseContext(nil), opt, &ReadOptions{Content: oneProxyProfile})
		require.NoError(t, err, address)
		require.NoError(t, libbox.CheckConfigOptions(built), address)
		found := 0
		for _, server := range built.DNS.Servers {
			if slices.Contains([]string{DNSDirectTag, DNSRemoteTag, DNSRemoteNoWarpTag}, server.Tag) {
				require.Equal(t, C.DNSTypeUDP, server.Type)
				require.Equal(t, want, server.Options.(*option.RemoteDNSServerOptions).Server, address)
				found++
			}
		}
		require.Equal(t, 3, found)
	}
	opt := DefaultHiddifyOptions()
	opt.DirectDnsAddress = C.DNSTypeLocal
	built, err := BuildConfig(libbox.BaseContext(nil), opt, &ReadOptions{Content: oneProxyProfile})
	require.NoError(t, err)
	require.NoError(t, libbox.CheckConfigOptions(built))
}

func clashTLSOf(t *testing.T, built *option.Options, tag string) *option.OutboundTLSOptions {
	t.Helper()
	for _, out := range built.Outbounds {
		if out.Tag == tag {
			return out.Options.(option.OutboundTLSOptionsWrapper).TakeOutboundTLSOptions()
		}
	}
	t.Fatal("no ", tag)
	return nil
}

// The pin and the ECH of a Clash proxy were dropped, and a proxy behind a CDN had its address as the TLS name.
func TestClashTLSFields(t *testing.T) {
	pin := strings.Repeat("AB:", 31) + "AB"
	built := parseAndBuild(t, `
proxies:
  - {name: hy, type: hysteria2, server: 192.0.2.1, port: 443, password: p, skip-cert-verify: true, fingerprint: "`+pin+`"}
  - {name: tr, type: trojan, server: 192.0.2.1, port: 443, password: p, sni: a.example, fingerprint: chrome}
  - {name: ec, type: trojan, server: a.example, port: 443, password: p, ech-opts: {enable: true, config: AEn+DQBFKwAgACABWIHUGj4u, query-server-name: q.example}}
  - {name: no, type: trojan, server: a.example, port: 443, password: p, ech-opts: {enable: false, config: AEn+DQBFKwAgACABWIHUGj4u}}
  - {name: ws, type: vmess, server: 192.0.2.4, port: 443, uuid: `+testUUID+`, alterId: 0, cipher: auto, tls: true, network: ws, ws-opts: {headers: {Host: "b.example:443"}}}
  - {name: named, type: vless, server: 192.0.2.4, port: 443, uuid: `+testUUID+`, tls: true, servername: c.example, network: ws, ws-opts: {headers: {host: b.example}}}
  - {name: tcp, type: vmess, server: 192.0.2.4, port: 443, uuid: `+testUUID+`, alterId: 0, cipher: auto, tls: true}
  - {name: plain, type: vmess, server: 192.0.2.4, port: 80, uuid: `+testUUID+`, alterId: 0, cipher: auto, network: ws, ws-opts: {headers: {Host: b.example}}}
`, nil)
	hy := clashTLSOf(t, built, "hy")
	require.True(t, hy.Insecure)
	require.Equal(t, strings.Repeat("\xab", 32), string(hy.CertificateSHA256[0]))
	require.Empty(t, clashTLSOf(t, built, "tr").CertificateSHA256)
	ech := clashTLSOf(t, built, "ec").ECH
	require.True(t, ech.Enabled)
	require.Contains(t, ech.Config[0], "AEn+DQBFKwAgACABWIHUGj4u")
	require.Equal(t, "q.example", ech.QueryServerName)
	require.Nil(t, clashTLSOf(t, built, "no").ECH)
	require.Equal(t, "b.example", clashTLSOf(t, built, "ws").ServerName)
	require.Equal(t, "c.example", clashTLSOf(t, built, "named").ServerName)
	require.Equal(t, "192.0.2.4", clashTLSOf(t, built, "tcp").ServerName)
	if tls := clashTLSOf(t, built, "plain"); tls != nil {
		require.False(t, tls.Enabled)
	}
}

// The text of a "reserved" in base64 was taken as its bytes, four instead of three.
func TestClashWireGuardReserved(t *testing.T) {
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE="
	built := parseAndBuild(t, `
proxies:
  - {name: text, type: wireguard, server: 192.0.2.1, port: 1, ip: 10.0.0.2, private-key: `+key+`, public-key: `+key+`, reserved: "U4An"}
  - {name: list, type: wireguard, server: 192.0.2.1, port: 1, ip: 10.0.0.2, private-key: `+key+`, public-key: `+key+`, reserved: [83, 128, 39]}
  - {name: none, type: wireguard, server: 192.0.2.1, port: 1, ip: 10.0.0.2, private-key: `+key+`, public-key: `+key+`}
  - name: peers
    type: wireguard
    ip: 10.0.0.2
    private-key: `+key+`
    peers:
      - {server: 192.0.2.1, port: 1, public-key: `+key+`, allowed-ips: [0.0.0.0/0], reserved: "U4An"}
`, nil)
	want, _ := base64.StdEncoding.DecodeString("U4An")
	for _, end := range built.Endpoints {
		got, _ := json.Marshal(end.Options.(*option.WireGuardEndpointOptions).Peers[0].Reserved)
		expected, _ := json.Marshal(want)
		if end.Tag == "none" {
			expected = []byte("null")
		}
		require.Equal(t, string(expected), string(got), end.Tag)
	}
	require.Len(t, built.Endpoints, 4)
}
