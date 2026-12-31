package config

import (
	"strings"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// A proxy a subscription lists again is read once (hiddify-app#3197).
func TestReadProfileDropsRepeatedProxies(t *testing.T) {
	const vless = "vless://b831381d-6324-4d53-ad4f-8cda48b30811@203.0.113.1:443?type=ws&security=tls&sni=example.com"
	const trojan = "trojan://p@203.0.113.2:443?type=tcp"
	const wg = `{"type":"wireguard","tag":"wg","address":["10.0.0.2/32"],"private_key":"YNXtAzepDqRv9H52osJVDQnznT5AM11eCK3ESpwSt04=","peers":[{"address":"203.0.113.1","port":51820,"public_key":"Z1XXLsKYkYxuiYjJIkRvtIKFepCYHTgON+GwPq7SOV4=","allowed_ips":["0.0.0.0/0"]}]}`
	const clash = "  - {name: a, type: ss, server: 203.0.113.1, port: 8388, cipher: aes-256-gcm, password: p}\n"
	for name, tc := range map[string]struct {
		content string
		tags    []string
	}{
		"links":                {strings.Join([]string{vless + "#a", trojan + "#b", vless + "#a", trojan + "#b"}, "\n"), []string{"a § 0", "b § 1"}},
		"another name":         {vless + "#a\n" + vless + "#b", []string{"a § 0", "b § 1"}},
		"another server":       {trojan + "#a\n" + strings.Replace(trojan, "113.2", "113.3", 1) + "#a", []string{"a § 0", "a § 1"}},
		"another password":     {trojan + "#a\n" + strings.Replace(trojan, "p@", "q@", 1) + "#a", []string{"a § 0", "a § 1"}},
		"a clash config":       {"proxies:\n" + clash + clash, []string{"a"}},
		"endpoints":            {`{"endpoints":[` + wg + "," + wg + `]}`, []string{"wg"}},
		"another way to it":    {`{"outbounds":[` + ss("f", "203.0.113.1", 1080) + "," + ss("a", "203.0.113.2", 443) + "," + ssVia("a", "203.0.113.2", 443, "f") + `]}`, []string{"f", "a", "a § 2"}},
		"the default one also": {`{"outbounds":[` + ss("a", "203.0.113.2", 443) + "," + ss("a §default§", "203.0.113.2", 443) + `]}`, []string{"a", "a §default§"}},
	} {
		options, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: tc.content}, false, nil, false)
		require.NoError(t, err, name)
		require.Equal(t, tc.tags, UserProxyTags(options), name)
	}
}

// What referred to a repeated proxy refers to the first one: a proxy that dials through it, so that a
// repeated chain goes as a whole, and the groups, which list it once. A hidden hop another proxy uses stays.
func TestDropRepeatedProxiesFollowsReferences(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	options := parseOptions(t, ctx, `{"outbounds":[`+strings.Join([]string{
		ss("hop §hide§", "203.0.113.1", 443), ssVia("exit", "203.0.113.2", 443, "hop §hide§"),
		ss("hop §hide§ § 2", "203.0.113.1", 443), ssVia("exit § 2", "203.0.113.2", 443, "hop §hide§ § 2"),
		ss("hop §hide§ § 3", "203.0.113.1", 443), ssVia("exit § 3", "203.0.113.2", 443, "hop §hide§ § 3"),
		ss("front", "203.0.113.4", 443), ss("front § 2", "203.0.113.4", 443),
		ssVia("other", "203.0.113.3", 443, "hop §hide§ § 2"), ssVia("last", "203.0.113.5", 443, "front § 2"),
		`{"type":"selector","tag":"g","outbounds":["exit","exit § 2","exit § 3","other","last"],"default":"exit § 2"}`,
	}, ",")+`],"route":{"final":"exit § 2"}}`)
	require.NoError(t, dropRepeatedProxies(ctx, options))

	require.Equal(t, []string{"hop §hide§", "exit", "hop §hide§ § 2", "front", "other", "last", "g"}, tagsOf(options))
	detour := func(i int) string {
		return options.Outbounds[i].Options.(option.DialerOptionsWrapper).TakeDialerOptions().Detour.Tag
	}
	require.Equal(t, "hop §hide§ § 2", detour(4))
	require.Equal(t, "front", detour(5))
	selector := options.Outbounds[6].Options.(*option.SelectorOutboundOptions)
	require.Equal(t, []string{"exit", "other", "last"}, option.OutboundTags(selector.Outbounds))
	require.Equal(t, "exit", selector.Default.Tag)
	require.Equal(t, "exit", options.Route.Final.Tag)
}
