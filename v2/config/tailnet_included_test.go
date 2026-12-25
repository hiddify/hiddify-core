package config

import (
	"strings"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// A profile with a Tailscale endpoint: joined where the build has Tailscale; where it has not (iOS),
// the other proxies work as if the endpoint was not there. Run with and without with_tailscale.
func TestTailscaleEndpointWithAndWithoutTailscale(t *testing.T) {
	const endpoint = `"endpoints":[{"type":"tailscale","tag":"ts","auth_key":"none"}]`
	options, err := BuildConfig(testContext(t), chainTestOptions(t, `{}`), &ReadOptions{
		Content: `{"outbounds":[{"type":"socks","tag":"proxy-a","server":"127.0.0.1","server_port":1080}],` + endpoint + `}`,
	})
	require.NoError(t, err)
	hasServer := false
	for _, server := range options.DNS.Servers {
		hasServer = hasServer || server.Tag == DNSTailnetTag
	}
	require.Equal(t, tailscaleIncluded, hasServer)
	routed := false
	for _, rule := range options.Route.Rules {
		routed = routed || rule.DefaultOptions.RouteOptions.Outbound == "ts"
	}
	require.Equal(t, tailscaleIncluded, routed)
	require.NotContains(t, selectorItems(options), "ts")
	require.NoError(t, libbox.CheckConfigOptions(options))

	_, err = BuildConfig(testContext(t), chainTestOptions(t, `{}`), &ReadOptions{Content: `{` + endpoint + `}`})
	require.Error(t, err)
	require.Equal(t, !tailscaleIncluded, strings.Contains(err.Error(), "iOS"), err)
}
