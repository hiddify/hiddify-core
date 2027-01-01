package config

import (
	"slices"
	"testing"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// parseSkipping returns the names of the proxies of content's profile, and what was left out of it.
func parseSkipping(t *testing.T, content string) ([]string, ray2sing.SkippedLinks, error) {
	t.Helper()
	ctx, skipped := WithSkippedLinks(libbox.BaseContext(nil))
	options, err := ParseConfig(ctx, &ReadOptions{Content: content}, false, DefaultHiddifyOptions(), false)
	if err != nil {
		return nil, *skipped, err
	}
	tags := UserProxyTags(options)
	slices.Sort(tags)
	return tags, *skipped, nil
}

const clashGood = `
proxies:
  - {name: good, type: trojan, server: 192.0.2.1, port: 443, password: pass-good}
`

// One proxy that can not be read refused the whole Clash profile, or made it "not Clash" (hiddify-core#287).
func TestClashProxyThatCanNotBeReadIsLeftOutAlone(t *testing.T) {
	for name, test := range map[string]struct{ proxy, reason string }{
		"unknown type":  {`{name: secret, type: snell, server: secret.example.com, port: 1, psk: secret}`, "not supported: snell"},
		"no type":       {`{name: secret, server: secret.example.com, port: 1}`, "not supported: proxy"},
		"port":          {`{name: secret, type: trojan, server: secret.example.com, port: secret, password: secret}`, "trojan: "},
		"field type":    {`{name: secret, type: trojan, server: secret.example.com, port: 1, password: secret, alpn: {secret: 1}}`, "trojan: "},
		"field value":   {`{name: secret, type: vmess, server: secret.example.com, port: 1, uuid: secret, alterId: secret}`, "vmess: "},
		"wireguard":     {`{name: secret, type: wireguard, server: secret.example.com, port: 1, ip: secret, private-key: secret}`, "wireguard: "},
		"plugin":        {`{name: secret, type: ss, server: secret.example.com, port: 1, cipher: aes-128-gcm, password: secret, plugin: secret}`, "ss: "},
		"xhttp":         {`{name: secret, type: vless, server: secret.example.com, port: 1, uuid: secret, network: xhttp, xhttp-opts: {download-settings: {port: secret}}}`, "vless: xhttp download-settings: "},
		"not a mapping": {`secret`, "not supported: proxy"},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "not a mapping" {
				test.reason = "proxy: "
			}
			tags, skipped, err := parseSkipping(t, clashGood+"  - "+test.proxy+"\n")
			require.NoError(t, err)
			require.Equal(t, []string{"good"}, tags)
			require.Equal(t, 1, skipped.Count)
			t.Log(skipped.FirstReason)
			require.Contains(t, skipped.FirstReason, test.reason)
			require.NotContains(t, skipped.FirstReason, "secret")
			require.Regexp(t, `^[ -~…]*$`, skipped.FirstReason)

			_, _, err = parseSkipping(t, "proxies:\n  - "+test.proxy+"\n")
			require.ErrorContains(t, err, "none of the proxies could be read")
			require.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestClashWithEveryProxyReadLeavesNoneOut(t *testing.T) {
	tags, skipped, err := parseSkipping(t, clashGood)
	require.NoError(t, err)
	require.Equal(t, []string{"good"}, tags)
	require.Zero(t, skipped)
}

// Without its hop a proxy would connect straight to its server: it goes with the hop, and so does what
// connects through it, whatever their order.
func TestClashProxyGoesWithTheHopLeftOut(t *testing.T) {
	const wireguard = "type: wireguard, server: 192.0.2.3, port: 1, ip: 10.0.0.2, private-key: k, public-key: k"
	tags, skipped, err := parseSkipping(t, clashGood+`
  - {name: second, `+wireguard+`, dialer-proxy: first}
  - {name: first, `+wireguard+`, dialer-proxy: hop}
  - {name: hop, type: snell, server: 192.0.2.2, port: 1}
  - {name: through good, `+wireguard+`, dialer-proxy: good}
proxy-groups:
  - {name: broken relay, type: relay, proxies: [good, hop]}
  - {name: all, type: select, proxies: [good, hop]}
`)
	require.NoError(t, err)
	require.Equal(t, []string{"good", "through good"}, tags)
	require.Equal(t, 4, skipped.Count)
}

// The name of a proxy left out is repeated by one that is read: references still mean the right one.
func TestClashRepeatedNameOfAProxyLeftOut(t *testing.T) {
	tags, skipped, err := parseSkipping(t, `
proxies:
  - {name: X, type: snell, server: 192.0.2.2, port: 1}
  - {name: X, type: trojan, server: 192.0.2.1, port: 443, password: p}
  - {name: Y, type: wireguard, server: 192.0.2.3, port: 1, ip: 10.0.0.2, private-key: k, dialer-proxy: X}
`)
	require.NoError(t, err)
	require.Equal(t, []string{"X § 2"}, tags)
	require.Equal(t, 2, skipped.Count)
}

const xrayGood = `{"protocol":"vless","tag":"proxy","settings":{"vnext":[{"address":"192.0.2.1","port":443,"users":[{"id":"b831381d-6324-4d53-ad4f-8cda48b30811","encryption":"none"}]}]}}`

// The servers of an Xray config that no link can be written for were dropped silently (hiddify-core#287).
func TestXrayServersWithoutALinkAreTold(t *testing.T) {
	const (
		helpers     = `{"protocol":"freedom","tag":"direct"},{"protocol":"blackhole","tag":"block"},{"protocol":"dns"}`
		unsupported = `{"protocol":"wireguard","tag":"secret","settings":{"secretKey":"secret"}}`
		broken      = `{"protocol":"trojan","tag":"secret","settings":{"servers":"secret"}}`
	)
	config := func(outbounds string) string { return `{"outbounds":[` + outbounds + `]}` }

	tags, skipped, err := parseSkipping(t, config(xrayGood+","+helpers))
	require.NoError(t, err)
	require.Len(t, tags, 1)
	require.Zero(t, skipped)

	tags, skipped, err = parseSkipping(t, config(xrayGood+","+helpers+","+unsupported+","+broken))
	require.NoError(t, err)
	require.Len(t, tags, 1)
	require.Equal(t, ray2sing.SkippedLinks{Count: 2, FirstReason: "wireguard: its settings could not be read", Links: []ray2sing.SkippedLink{
		{Name: "secret", Reason: "wireguard: its settings could not be read"},
		{Name: "secret § 2", Reason: "trojan: its settings could not be read"},
	}}, skipped)

	tags, skipped, err = parseSkipping(t, config(xrayGood+","+broken))
	require.NoError(t, err)
	require.Len(t, tags, 1)
	require.Equal(t, ray2sing.SkippedLinks{Count: 1, FirstReason: "trojan: its settings could not be read", Links: []ray2sing.SkippedLink{
		{Name: "secret", Reason: "trojan: its settings could not be read"},
	}}, skipped)

	// an aggregate config repeats the servers of the others under another tag
	_, skipped, err = parseSkipping(t, "["+config(xrayGood+","+unsupported)+","+config(`{"protocol":"wireguard","tag":"proxy-2","settings":{"secretKey":"secret"}}`)+"]")
	require.NoError(t, err)
	require.Equal(t, 1, skipped.Count)

	_, _, err = parseSkipping(t, config(unsupported+","+helpers))
	require.ErrorContains(t, err, "none of the outbounds could be read, the first: wireguard: its settings could not be read")
}

// Each one left out is listed, with its place among the proxies (hiddify-core#284).
func TestClashProxiesLeftOutAreListed(t *testing.T) {
	_, skipped, err := parseSkipping(t, clashGood+`  - {name: a, type: snell, server: secret.example.com, port: 1, psk: secret}
  - {name: b, type: trojan, server: 192.0.2.2, port: 443, password: x}
  - {name: c, type: trojan, server: 192.0.2.3, port: 443, password: x, dialer-proxy: a}
`)
	require.NoError(t, err)
	require.Equal(t, []ray2sing.SkippedLink{
		{Number: 2, Name: "a", Reason: "not supported: snell"},
		{Number: 4, Name: "c", Reason: "trojan: a proxy it connects through could not be read"},
	}, skipped.Links)
}
