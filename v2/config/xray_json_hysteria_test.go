package config

import (
	"fmt"
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

func xrayHysteria2Options(t *testing.T, stream string) *option.Hysteria2OutboundOptions {
	t.Helper()
	content := fmt.Sprintf(`{"outbounds":[{"tag":"proxy","protocol":"hysteria","settings":{"version":2,"address":"192.0.2.1","port":443},
		"streamSettings":{"network":"hysteria","security":"tls","tlsSettings":{"serverName":"example.com","alpn":["h3"]},%s}}]}`, stream)
	options, err := parseConfigContent(testContext(t), []byte(content), false, nil, false)
	require.NoError(t, err)
	require.Len(t, options.Outbounds, 1)
	return options.Outbounds[0].Options.(*option.Hysteria2OutboundOptions)
}

// Port hopping and the Brutal bandwidth of an Xray JSON config were lost on the way through a share link, in each
// place that Xray versions keep them (hiddify-app #3038).
func TestXrayJSONHysteriaHopAndBrutal(t *testing.T) {
	const settings = `"hysteriaSettings":{"version":2,"auth":"secret"}`
	for name, stream := range map[string]string{
		"hysteriaSettings": `"hysteriaSettings":{"version":2,"auth":"secret","up":"100 mbps","down":"200 mbps","udphop":{"port":"20000-30000","interval":15}}`,
		"quicParams":       settings + `,"finalmask":{"quicParams":{"congestion":"brutal","brutalUp":"100 mbps","brutalDown":"200 mbps","udpHop":{"ports":"20000-30000","interval":15}}}`,
		"udphop mask":      settings + `,"finalmask":{"quicParams":{"brutalUp":"100 mbps","brutalDown":"200 mbps"},"udp":[{"type":"udphop","settings":{"mode":"intervalLocal,intervalRemote","interval":15,"remotePorts":"20000-30000"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			options := xrayHysteria2Options(t, stream)
			require.Equal(t, "secret", options.Password)
			require.Equal(t, []string{"20000:30000"}, []string(options.ServerPorts))
			require.Equal(t, 15*time.Second, time.Duration(options.HopInterval))
			require.Equal(t, 105, options.UpMbps) // Xray's units are powers of 1024
			require.Equal(t, 210, options.DownMbps)
		})
	}

	options := xrayHysteria2Options(t, `"hysteriaSettings":{"version":2,"auth":"secret","up":"0","down":"0"}`)
	require.Empty(t, options.ServerPorts)
	require.Zero(t, options.UpMbps)
}

// A Hysteria2 outbound whose masks a standard link has no field for was not read at all: they go in fm=.
func TestXrayJSONHysteriaMasks(t *testing.T) {
	const settings = `"hysteriaSettings":{"version":2,"auth":"secret"},"finalmask":`
	options := xrayHysteria2Options(t, settings+`{"udp":[{"type":"salamander","settings":{"password":"abcdef"}}]}`)
	require.Equal(t, "abcdef", options.Obfs.Password)
	require.Nil(t, options.FinalMask)

	options = xrayHysteria2Options(t, settings+`{"quicParams":{"brutalUp":"100 mbps"},"udp":[{"type":"salamander","settings":{"password":"abcdef"}},{"type":"udphop","settings":{"mode":"intervalRemote","interval":"5-10","remotePorts":"20000-30000"}}]}`)
	require.Nil(t, options.Obfs)
	require.Empty(t, options.ServerPorts)
	require.Len(t, options.FinalMask.UDP, 2)
	require.Equal(t, 105, options.UpMbps)
}

// One TLS setting that Hysteria2 has no use for made the whole outbound unreadable. One that names the trusted
// certificates still does: the server would be checked against others.
func TestXrayJSONHysteriaTLSSettings(t *testing.T) {
	parse := func(field string) error {
		_, err := parseConfigContent(testContext(t), []byte(`{"outbounds":[{"tag":"proxy","protocol":"hysteria","settings":{"version":2,"address":"192.0.2.1","port":443},
			"streamSettings":{"network":"hysteria","security":"tls","hysteriaSettings":{"version":2,"auth":"secret"},"tlsSettings":{"serverName":"example.com",`+field+`}}}]}`), false, nil, false)
		return err
	}
	for _, field := range []string{
		`"minVersion":"1.3","maxVersion":"1.3"`, `"cipherSuites":"TLS_AES_128_GCM_SHA256"`, `"curvePreferences":["X25519"]`,
		`"enableSessionResumption":true`, `"rejectUnknownSni":true`, `"certificates":[]`,
	} {
		require.NoError(t, parse(field), field)
	}
	require.Error(t, parse(`"disableSystemRoot":true`))
}
