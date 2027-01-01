package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The reasons that ray2sing gives.
const (
	xrayHopLeft     = "a proxy it connects through could not be read"
	xrayHopMissing  = "the proxy it connects through was not found"
	xrayHopLoop     = "it connects through itself"
	xrayHopDownload = "its download connects through another proxy"
	xrayHopTooMany  = "it connects through too many proxies"
)

// maxXrayHops is how many hops ray2sing follows.
const maxXrayHops = 8

func xrayTestOutbound(protocol, tag, server, more string) string {
	settings := fmt.Sprintf(`"vnext":[{"address":%q,"port":443,"users":[{"id":"b831381d-6324-4d53-ad4f-8cda48b30811","encryption":"none"}]}]`, server)
	switch protocol {
	case "trojan", "shadowsocks", "socks":
		settings = fmt.Sprintf(`"servers":[{"address":%q,"port":443,"password":"p","method":"aes-128-gcm"}]`, server)
	case "freedom", "blackhole", "wireguard":
		settings = ""
	}
	return fmt.Sprintf(`{"protocol":%q,"tag":%q,"settings":{%s}%s}`, protocol, tag, settings, more)
}

func dialerProxy(tag string) string {
	return `,"streamSettings":{"network":"raw","sockopt":{"dialerProxy":"` + tag + `"}}`
}

// The hop of an Xray outbound was dropped without a word: it connected straight to its server, which
// saw the user's address.
func TestXrayConnectsThroughItsHop(t *testing.T) {
	config := func(outbounds ...string) string {
		return `{"remarks":"mine","outbounds":[` + strings.Join(outbounds, ",") + `]}`
	}
	hop := xrayTestOutbound("trojan", "hop", "192.0.2.2", "")
	hidden := "hop §hide§ § 0"
	for name, more := range map[string]string{
		"dialerProxy":   dialerProxy("hop"),
		"proxySettings": `,"proxySettings":{"tag":"hop"}`,
	} {
		for _, protocol := range []string{"vless", "vmess", "trojan", "shadowsocks"} {
			t.Run(name+" "+protocol, func(t *testing.T) {
				hops := hopsOf(t, config(xrayTestOutbound(protocol, "proxy", "192.0.2.1", more), hop))
				require.Equal(t, map[string]string{"mine § 1": hidden, hidden: "", "hop § 2": ""}, hops)
			})
		}
	}

	// two hops, the second behind a freedom outbound that is there for its fragments
	hops := hopsOf(t, config(
		xrayTestOutbound("vless", "proxy", "192.0.2.1", dialerProxy("second")),
		xrayTestOutbound("vmess", "second", "192.0.2.3", dialerProxy("fragment")),
		xrayTestOutbound("freedom", "fragment", "", dialerProxy("hop")), hop))
	require.Equal(t, map[string]string{
		"mine § 2": "second §hide§ § 1", "second §hide§ § 1": hidden, hidden: "",
		"second § 4": "hop §hide§ § 3", "hop §hide§ § 3": "", "hop § 5": "",
	}, hops)

	// a freedom alone is no hop: this is how configs fragment the TLS handshake
	hops = hopsOf(t, config(xrayTestOutbound("vless", "proxy", "192.0.2.1", dialerProxy("fragment")), xrayTestOutbound("freedom", "fragment", "", "")))
	require.Equal(t, map[string]string{"mine § 0": ""}, hops)
}

func TestXrayServerWithoutItsHopIsLeftOut(t *testing.T) {
	good := xrayTestOutbound("vless", "good", "192.0.2.1", "")
	for reason, outbounds := range map[string][]string{
		xrayHopMissing: {xrayTestOutbound("vless", "secret", "192.0.2.5", dialerProxy("nowhere"))},
		xrayHopLeft:    {xrayTestOutbound("vless", "secret", "192.0.2.5", dialerProxy("block")), xrayTestOutbound("blackhole", "block", "", "")},
		xrayHopLoop:    {xrayTestOutbound("vless", "secret", "192.0.2.5", dialerProxy("secret"))},
		xrayHopDownload: {xrayTestOutbound("vless", "secret", "192.0.2.5",
			`,"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/","extra":{"downloadSettings":{"address":"192.0.2.6","port":443,"network":"xhttp","sockopt":{"dialerProxy":"good"}}}}}`)},
	} {
		tags, skipped, err := parseSkipping(t, `{"outbounds":[`+strings.Join(append(outbounds, good), ",")+`]}`)
		require.NoError(t, err)
		require.Equal(t, []string{"good § 0"}, tags)
		require.Equal(t, 1, skipped.Count)
		require.Equal(t, "vless: "+reason, skipped.FirstReason)
	}
}

// The download of a hop has a hop of its own, which the link of the hop can not say.
func TestXrayHopWhoseDownloadHasAnotherHop(t *testing.T) {
	good := xrayTestOutbound("vless", "good", "192.0.2.1", "")
	hop := xrayTestOutbound("vless", "hop", "192.0.2.5",
		`,"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/","extra":{"downloadSettings":{"address":"192.0.2.6","port":443,"network":"xhttp","sockopt":{"dialerProxy":"good"}}}}}`)
	tags, skipped, err := parseSkipping(t, `{"outbounds":[`+strings.Join([]string{good, hop, xrayTestOutbound("vless", "exit", "192.0.2.7", dialerProxy("hop"))}, ",")+`]}`)
	require.NoError(t, err)
	require.Equal(t, []string{"good § 0"}, tags)
	require.Equal(t, 2, skipped.Count)
}

func TestXrayVeryLongChainIsLeftOut(t *testing.T) {
	outbounds := []string{xrayTestOutbound("vless", "o0", "192.0.2.1", "")}
	for i := 1; i < 300; i++ {
		outbounds = append(outbounds, xrayTestOutbound("vless", fmt.Sprint("o", i), "192.0.2.1", dialerProxy(fmt.Sprint("o", i-1))))
	}
	tags, skipped, err := parseSkipping(t, `{"outbounds":[`+strings.Join(outbounds, ",")+`]}`)
	require.NoError(t, err)
	require.Len(t, tags, maxXrayHops+1)
	require.Equal(t, 300-maxXrayHops-1, skipped.Count)
}
