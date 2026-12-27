package config

import (
	"strings"
	"testing"

	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// The server's ML-DSA-65 key of an Xray config reaches the outbound.
func TestXrayJSONMldsa65(t *testing.T) {
	key := strings.Repeat("ab_-", 650) + "abc"
	config := `{"outbounds":[{"tag":"proxy","protocol":"vless","settings":{"vnext":[{"address":"1.2.3.4","port":443,"users":[{"id":"9a474e04-39c3-4517-8787-32c54691d76b","encryption":"none"}]}]},
		"streamSettings":{"network":"raw","security":"reality","realitySettings":{"serverName":"example.com","fingerprint":"chrome","publicKey":"jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0","shortId":"01","mldsa65Verify":"` + key + `"}}}]}`
	options, err := parseConfigContent(testContext(t), []byte(config), false, nil, false)
	require.NoError(t, err)
	require.Len(t, options.Outbounds, 1)
	tls := options.Outbounds[0].Options.(option.OutboundTLSOptionsWrapper).TakeOutboundTLSOptions()
	require.Equal(t, key, tls.Reality.Mldsa65Verify)
}
