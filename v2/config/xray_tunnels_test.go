package config

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// parseXrayTunnel reads an Xray JSON config with one outbound of protocol.
func parseXrayTunnel(t *testing.T, protocol, settings, stream string) (*option.Options, error) {
	t.Helper()
	if stream != "" {
		stream = `,"streamSettings":{` + stream + `}`
	}
	content := fmt.Sprintf(`{"outbounds":[{"tag":"my server","protocol":%q,"settings":{%s}%s},{"tag":"direct","protocol":"freedom"}]}`, protocol, settings, stream)
	return parseConfigContent(testContext(t), []byte(content), false, nil, false)
}

// WireGuard and MASQUE outbounds of an Xray JSON config were left out (hiddify-core#317).
func TestXrayJSONWireGuard(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(0xf8 + i) // has + and / in base64
	}
	key := base64.StdEncoding.EncodeToString(raw)
	require.Contains(t, key, "+")
	for name, written := range map[string]string{"base64": key, "URL base64": base64.RawURLEncoding.EncodeToString(raw), "hex": hex.EncodeToString(raw)} {
		t.Run(name, func(t *testing.T) {
			options, err := parseXrayTunnel(t, "wireguard", `"secretKey":"`+written+`","address":["172.16.0.2/32","2606:4700::2/128"],"reserved":[1,2,3],"mtu":1280,"wrotation":500,
				"peers":[{"publicKey":"`+written+`","preSharedKey":"`+written+`","endpoint":"[2001:db8::1]:2408","keepAlive":25,"allowedIPs":["0.0.0.0/0"]}]`, "")
			require.NoError(t, err)
			require.Len(t, options.Endpoints, 1)
			endpoint := options.Endpoints[0].Options.(*option.WireGuardEndpointOptions)
			require.Empty(t, endpoint.FieldErrors)
			require.Contains(t, options.Endpoints[0].Tag, "my server")
			require.Equal(t, key, endpoint.PrivateKey)
			require.Len(t, endpoint.Address, 2)
			require.EqualValues(t, 1280, endpoint.MTU)
			require.Equal(t, 500, endpoint.PortRotation)
			require.Len(t, endpoint.Peers, 1)
			peer := endpoint.Peers[0]
			require.Equal(t, key, peer.PublicKey)
			require.Equal(t, key, peer.PreSharedKey)
			require.Equal(t, "2001:db8::1", peer.Address)
			require.EqualValues(t, 2408, peer.Port)
			require.EqualValues(t, []uint8{1, 2, 3}, peer.Reserved)
			require.EqualValues(t, 25, peer.PersistentKeepaliveInterval)
			require.Len(t, peer.AllowedIPs, 1)
			_, err = endpoint.Rotation()
			require.NoError(t, err)
		})
	}

	t.Run("noise", func(t *testing.T) {
		options, err := parseXrayTunnel(t, "wireguard", `"secretKey":"`+key+`","wnoise":"rtp","wnoisecount":"5","peers":[{"publicKey":"`+key+`","endpoint":"192.0.2.1:2408"}]`, "")
		require.NoError(t, err)
		endpoint := options.Endpoints[0].Options.(*option.WireGuardEndpointOptions)
		require.NotNil(t, endpoint.FinalMask)
		require.Len(t, endpoint.FinalMask.UDP, 1)
		require.JSONEq(t, `{"noise":[{"gen":"rtp","count":"5-5","delay":"5-10"}]}`, string(endpoint.FinalMask.UDP[0].Settings))
	})
	t.Run("its own finalmask", func(t *testing.T) {
		const mask = `{"udp":[{"type":"salamander","settings":{"password":"p&q=#"}}]}`
		options, err := parseXrayTunnel(t, "wireguard", `"secretKey":"`+key+`","peers":[{"publicKey":"`+key+`","endpoint":"192.0.2.1:2408"}]`, `"finalmask":`+mask)
		require.NoError(t, err)
		endpoint := options.Endpoints[0].Options.(*option.WireGuardEndpointOptions)
		require.Len(t, endpoint.FinalMask.UDP, 1)
		require.JSONEq(t, `{"password":"p&q=#"}`, string(endpoint.FinalMask.UDP[0].Settings))
	})
	for name, settings := range map[string]string{
		"no key":      `"peers":[{"publicKey":"` + key + `","endpoint":"192.0.2.1:2408"}]`,
		"bad key":     `"secretKey":"abc","peers":[{"publicKey":"` + key + `","endpoint":"192.0.2.1:2408"}]`,
		"no peer":     `"secretKey":"` + key + `"`,
		"two peers":   `"secretKey":"` + key + `","peers":[{"publicKey":"` + key + `","endpoint":"192.0.2.1:1"},{"publicKey":"` + key + `","endpoint":"192.0.2.2:1"}]`,
		"no endpoint": `"secretKey":"` + key + `","peers":[{"publicKey":"` + key + `"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseXrayTunnel(t, "wireguard", settings, "")
			require.ErrorContains(t, err, "wireguard")
			require.NotContains(t, err.Error(), key)
		})
	}
}

func TestXrayJSONMasque(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalECPrivateKey(private)
	require.NoError(t, err)
	pin := hex.EncodeToString(make([]byte, sha256.Size))
	settings := `"privateKey":"` + base64.StdEncoding.EncodeToString(der) + `","endpoint":"192.0.2.1:443","address":["172.16.0.2/32"],"pinnedPeerPublicKeySha256":["` + pin + `"],"wnoise":"stun","transport":`
	const stream = `"security":"tls","tlsSettings":{"serverName":"example.com","fingerprint":"firefox","sniSpoof":{"sni":"a.com"}}`
	for transport, h2 := range map[string]bool{"h2": true, "h3": false} {
		t.Run(transport, func(t *testing.T) {
			options, err := parseXrayTunnel(t, "masque", settings+`"`+transport+`"`, stream)
			require.NoError(t, err)
			require.Len(t, options.Outbounds, 1)
			outbound := options.Outbounds[0].Options.(*option.MASQUEOutboundOptions)
			content, err := json.Marshal(outbound)
			require.NoError(t, err)
			require.Contains(t, string(content), pin)
			// over HTTP/2 it went to Cloudflare's address, and the scanner looked for others of Cloudflare
			require.Equal(t, "192.0.2.1:443", outbound.Device.EndpointH2V4)
			require.Nil(t, outbound.Scanner)
			require.Empty(t, outbound.FieldErrors)
			require.Contains(t, string(content), `"192.0.2.1:443"`)
			require.Equal(t, "example.com", outbound.ServerName)
			require.False(t, outbound.MASQUEOutboundTLSOptions.Insecure)
			require.NotNil(t, outbound.FinalMask)
			if h2 {
				require.Equal(t, "firefox", outbound.MASQUEOutboundTLSOptions.Fingerprint)
				require.Len(t, outbound.FinalMask.TCP, 1)
				require.Equal(t, "ghost", outbound.FinalMask.TCP[0].Type)
			} else {
				require.Empty(t, outbound.MASQUEOutboundTLSOptions.Fingerprint)
				require.Empty(t, outbound.FinalMask.TCP)
				require.Len(t, outbound.FinalMask.UDP, 1)
			}
		})
	}
}

// The MASQUE outbounds of XTLS's own Xray-core (v26.12.31) were left out: only GFW-knocker's form was read.
func TestXrayJSONMasqueOfXTLS(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	public, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	require.NoError(t, err)
	key, peer := base64.StdEncoding.EncodeToString(der), base64.StdEncoding.EncodeToString(public)
	pin := hex.EncodeToString(bytes.Repeat([]byte{7}, sha256.Size))
	stream := func(alpn, masque string) string {
		return `"network":"masque","security":"tls","tlsSettings":{"serverName":"sni.example","pinnedPeerCertSha256":"` + pin + `","fingerprint":"firefox"` + alpn + `},"masqueSettings":{` + masque + `}`
	}
	const settings = `"address":"192.0.2.1","port":8443`

	t.Run("a user and a password", func(t *testing.T) {
		for alpn, version := range map[string]int{``: 3, `,"alpn":["h3"]`: 3, `,"alpn":["h2"]`: 2, `,"alpn":["h3","h2"]`: 3} {
			options, err := parseXrayTunnel(t, "masque", settings, stream(alpn, `"user":"me","pass":"p&s/+=w#rd","path":"/m/*/*/","host":"front.example","headers":{"X-A":"b"}`))
			require.NoError(t, err)
			require.Len(t, options.Endpoints, 1)
			endpoint := options.Endpoints[0].Options.(*option.MASQUEClientEndpointOptions)
			require.Equal(t, "192.0.2.1", endpoint.Server)
			require.EqualValues(t, 8443, endpoint.ServerPort)
			require.Equal(t, "me", endpoint.Username)
			require.Equal(t, "p&s/+=w#rd", endpoint.Password)
			require.Equal(t, "/m/*/*/", endpoint.Path)
			require.Equal(t, version, endpoint.Version, alpn)
			headers := endpoint.Headers.Build()
			require.Equal(t, "front.example", headers.Get("Host"))
			require.Equal(t, "b", headers.Get("X-A"))
			require.Equal(t, "sni.example", endpoint.TLS.ServerName)
			require.False(t, endpoint.TLS.Insecure)
			require.Len(t, endpoint.TLS.CertificateSHA256, 1)
			require.Equal(t, version == 2, endpoint.TLS.UTLS != nil && endpoint.TLS.UTLS.Enabled)
		}
	})
	t.Run("a server of its own by key", func(t *testing.T) {
		for alpn, transport := range map[string]string{``: "h3", `,"alpn":["h2"]`: "h2"} {
			options, err := parseXrayTunnel(t, "masque", settings, stream(alpn, `"warp":{"privateKey":"`+key+`","publicKey":"`+peer+`","address":["172.16.0.2/32"]}`))
			require.NoError(t, err)
			require.Len(t, options.Outbounds, 1)
			outbound := options.Outbounds[0].Options.(*option.MASQUEOutboundOptions)
			require.Equal(t, transport, outbound.VHTTP)
			require.Equal(t, "192.0.2.1:8443", outbound.Device.EndpointV4)
			require.Equal(t, key, outbound.Device.PrivateKey)
			require.Equal(t, peer, outbound.Device.EndpointPublicKey)
			require.Equal(t, "172.16.0.2", outbound.Device.IPv4)
			require.Equal(t, "sni.example", outbound.ServerName)
			require.Nil(t, outbound.Scanner)
		}
	})
	t.Run("WARP", func(t *testing.T) {
		options, err := parseXrayTunnel(t, "masque", `"address":"162.159.198.2","port":443`, `"network":"masque","security":"tls","masqueSettings":{"warp":{"privateKey":"`+key+`","publicKey":"`+peer+`","address":["172.16.0.2/32"]}}`)
		require.NoError(t, err)
		require.Len(t, options.Endpoints, 1)
		require.NotNil(t, options.Endpoints[0].Options.(*option.WARPEndpointOptions).MASQUE)
	})
	for name, test := range map[string][2]string{
		"no TLS":       {settings, `"network":"masque","masqueSettings":{"user":"me","pass":"x"}`},
		"no server":    {`"port":443`, stream("", `"user":"me"`)},
		"WARP, no key": {settings, stream("", `"warp":{"address":["172.16.0.2/32"]}`)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseXrayTunnel(t, "masque", test[0], test[1])
			require.ErrorContains(t, err, "masque: its settings could not be read")
		})
	}
}
