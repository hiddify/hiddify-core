package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// allowInsecure of an Xray JSON config was lost on the way through a share link, and a Hysteria2 outbound that has it
// was not read at all, so a server with a self-signed certificate did not connect (hiddify-app #3038).
func TestXrayJSONAllowInsecure(t *testing.T) {
	const id = "2bd2d1f1-5fd5-4dfa-9b0a-5a1b3f6f4f5e"
	outbounds := map[string]string{
		"hysteria": `"protocol":"hysteria","settings":{"version":2,"address":"192.0.2.1","port":443},
			"streamSettings":{"network":"hysteria","hysteriaSettings":{"version":2,"auth":"secret"},`,
		"vless":  `"protocol":"vless","settings":{"vnext":[{"address":"192.0.2.1","port":443,"users":[{"id":"` + id + `","encryption":"none"}]}]},"streamSettings":{"network":"tcp",`,
		"vmess":  `"protocol":"vmess","settings":{"vnext":[{"address":"192.0.2.1","port":443,"users":[{"id":"` + id + `","security":"auto"}]}]},"streamSettings":{"network":"tcp",`,
		"trojan": `"protocol":"trojan","settings":{"servers":[{"address":"192.0.2.1","port":443,"password":"secret"}]},"streamSettings":{"network":"tcp",`,
	}
	pin := strings.Repeat("ab", 32)
	for name, outbound := range outbounds {
		for extra, want := range map[string]bool{
			"":                       false,
			`,"allowInsecure":false`: false,
			`,"allowInsecure":true`:  true,
			`,"allowInsecure":true,"pinnedPeerCertSha256":"` + pin + `"`: true,
		} {
			t.Run(name+extra, func(t *testing.T) {
				content := fmt.Sprintf(`{"outbounds":[{"tag":"proxy",%s"security":"tls","tlsSettings":{"serverName":"example.com","alpn":["h3"]%s}}},{"tag":"direct","protocol":"freedom"}]}`, outbound, extra)
				options, err := parseConfigContent(testContext(t), []byte(content), false, nil, false)
				require.NoError(t, err)
				require.Len(t, options.Outbounds, 1)
				tls := options.Outbounds[0].Options.(option.OutboundTLSOptionsWrapper).TakeOutboundTLSOptions()
				require.Equal(t, "example.com", tls.ServerName)
				require.Equal(t, want, tls.Insecure)
				require.Equal(t, strings.Contains(extra, "pinned"), len(tls.CertificateSHA256) == 1)
			})
		}
	}
}
