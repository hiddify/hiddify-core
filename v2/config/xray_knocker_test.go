package config

import (
	"fmt"
	"testing"

	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// sniSpoof and tcpReset of GFW-knocker's Xray-core were dropped, and the proxy connected with its real server
// name; they are the masks ghost, decoy222 and tcp-reset (hiddify-core#316).
func TestXrayJSONKnockerMasks(t *testing.T) {
	const (
		id     = "2bd2d1f1-5fd5-4dfa-9b0a-5a1b3f6f4f5e"
		vless  = `"protocol":"vless","settings":{"vnext":[{"address":"192.0.2.1","port":443,"users":[{"id":"` + id + `","encryption":"none"}]}]}`
		vmess  = `"protocol":"vmess","settings":{"vnext":[{"address":"192.0.2.1","port":443,"users":[{"id":"` + id + `","security":"auto"}]}]}`
		trojan = `"protocol":"trojan","settings":{"servers":[{"address":"192.0.2.1","port":443,"password":"secret"}]}`

		ghost     = `"sniSpoof":{"method":"ghost","sni":["a.com","b.com"],"delay":"10-20","strict":true}`
		ghostMask = `ghost{"delay":"10-20","sni":["a.com","b.com"],"strict":true}`
		reset     = `"sockopt":{"tcpReset":{"method":"seq","keepAlive":7}}`
		resetMask = `tcp-reset{"keepAlive":7,"method":"seq"}`
		fragment  = `"finalmask":{"tcp":[{"type":"fragment","settings":{"packets":"1-3","length":"5-10","delay":"1-2"}}]}`
	)
	for _, c := range []struct {
		name, outbound, tls, stream string
		want                        []string
		fieldError                  bool
	}{
		{name: "neither", outbound: vless},
		{name: "ghost vless", outbound: vless, tls: ghost, want: []string{ghostMask}},
		{name: "ghost vmess", outbound: vmess, tls: ghost, want: []string{ghostMask}},
		{name: "ghost trojan", outbound: trojan, tls: ghost, want: []string{ghostMask}},
		{name: "ghost is the default", outbound: vless, tls: `"sniSpoof":{"sni":"a.com"}`, want: []string{`ghost{"sni":"a.com"}`}},
		{name: "decoy", outbound: vless, tls: `"sniSpoof":{"method":"decoy","sni":["a.com","b.com"],"ttl":7,"strict":true}`, want: []string{`decoy222{"mode":"strict.hello.7.a.com"}`}},
		{name: "decoy auto", outbound: vless, tls: `"sniSpoof":{"method":"Decoy","sni":"a.com","ttl":"Auto"}`, want: []string{`decoy222{"mode":"hello.auto.a.com"}`}},
		{name: "newer method", outbound: vless, tls: `"sniSpoof":{"method":"other","sni":"a.com"}`, fieldError: true},
		{name: "decoy without a name", outbound: vless, tls: `"sniSpoof":{"method":"decoy"}`, fieldError: true},
		{name: "http3", outbound: vless, tls: `"alpn":["h3"],` + ghost},
		{name: "reset", outbound: vmess, stream: reset, want: []string{resetMask}},
		{name: "both", outbound: vless, tls: ghost, stream: reset, want: []string{resetMask, ghostMask}},
		{name: "after its own masks", outbound: vless, tls: ghost, stream: fragment, want: []string{`fragment{"packets":"1-3","length":"5-10","delay":"1-2"}`, ghostMask}},
		// what can not be used is told, and takes no other mask along: the real server name would be sent
		{name: "bad reset", outbound: vless, tls: ghost, stream: `"sockopt":{"tcpReset":{"method":"other"}}`, want: []string{ghostMask}, fieldError: true},
		{name: "bad ghost", outbound: vless, tls: `"sniSpoof":{"sni":"a b"}`, stream: reset, want: []string{resetMask}, fieldError: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tls, stream := `"serverName":"example.com"`, ``
			if c.tls != "" {
				tls += "," + c.tls
			}
			if c.stream != "" {
				stream = "," + c.stream
			}
			content := fmt.Sprintf(`{"outbounds":[{"tag":"proxy",%s,"streamSettings":{"network":"tcp","security":"tls","tlsSettings":{%s}%s}},{"tag":"direct","protocol":"freedom"}]}`, c.outbound, tls, stream)
			options, err := parseConfigContent(testContext(t), []byte(content), false, nil, false)
			require.NoError(t, err)
			require.Len(t, options.Outbounds, 1)
			dialer := options.Outbounds[0].Options.(option.DialerOptionsWrapper).TakeDialerOptions()
			var types, settings, wantTypes []string
			if dialer.FinalMask != nil {
				for _, mask := range dialer.FinalMask.TCP {
					types, settings = append(types, mask.Type), append(settings, string(mask.Settings))
				}
			}
			t.Log(types, settings, dialer.FieldErrors)
			for i, want := range c.want {
				maskType, wantSettings := cutMask(want)
				wantTypes = append(wantTypes, maskType)
				if i < len(types) && types[i] == maskType {
					require.JSONEq(t, wantSettings, settings[i])
				}
			}
			require.Equal(t, wantTypes, types)
			require.Equal(t, c.fieldError, len(dialer.FieldErrors) > 0, "%v", dialer.FieldErrors)
		})
	}
}

// cutMask takes type{settings} apart.
func cutMask(mask string) (string, string) {
	for i := range mask {
		if mask[i] == '{' {
			return mask[:i], mask[i:]
		}
	}
	return mask, "{}"
}
