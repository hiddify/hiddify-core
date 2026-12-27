package config

import (
	"context"
	stdtls "crypto/tls"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sagernet/sing-box/common/tls"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

func anyTLSOptions(fingerprint string, alpn ...string) *option.OutboundTLSOptions {
	options := &option.OutboundTLSOptions{Enabled: true, ServerName: "example.com", Insecure: true, ALPN: alpn}
	if fingerprint != "" {
		options.UTLS = &option.OutboundUTLSOptions{Enabled: true, Fingerprint: fingerprint}
	}
	return options
}

func chooseAnyTLS(options *option.OutboundTLSOptions, systemEngine string) {
	chooseTLSEngines([]option.Outbound{{Type: C.TypeAnyTLS, Options: &option.AnyTLSOutboundOptions{
		OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: options},
	}}}, systemEngine)
}

// handshake makes a real TLS handshake with a server that has serverALPN.
func handshake(t *testing.T, options *option.OutboundTLSOptions, serverALPN []string) error {
	certServer := httptest.NewTLSServer(nil)
	defer certServer.Close()
	listener, err := stdtls.Listen("tcp", "127.0.0.1:0", &stdtls.Config{
		Certificates: certServer.TLS.Certificates, NextProtos: serverALPN,
	})
	require.NoError(t, err)
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if conn.(*stdtls.Conn).Handshake() == nil {
			_, _ = conn.Read(make([]byte, 1)) // until the client closes
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := tls.NewClient(ctx, log.NewNOPFactory().Logger(), "example.com", *options)
	require.NoError(t, err)
	raw, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	defer raw.Close()
	_, err = tls.ClientHandshake(ctx, raw, client)
	return err
}

func TestAnyTLSWithoutALPNOffersAll(t *testing.T) {
	for _, fingerprint := range []string{"", "firefox", "unsafe"} {
		for _, serverALPN := range [][]string{nil, {"h2", "http/1.1"}, {"http/1.1"}, {"h3"}} {
			options := anyTLSOptions(fingerprint)
			chooseAnyTLS(options, "")
			require.NoError(t, handshake(t, options, serverALPN), "%q %v", fingerprint, serverALPN)
		}
	}
}

func TestAnyTLSKeepsItsALPN(t *testing.T) {
	for _, alpn := range [][]string{{"h3"}, {"h2"}, {"h3", "h2"}, {"custom"}} {
		options := anyTLSOptions("", alpn...)
		chooseAnyTLS(options, "")
		require.Equal(t, alpn, []string(options.ALPN))
		require.True(t, options.UTLS.UsesUTLS(), "Go's own ClientHello")
	}
	h3 := anyTLSOptions("", "h3")
	chooseAnyTLS(h3, "")
	require.NoError(t, handshake(t, h3, []string{"h3"}))
	require.ErrorContains(t, handshake(t, h3, []string{"h2", "http/1.1"}), "no application protocol")
}

func TestAnyTLSALPNLeftAlone(t *testing.T) {
	system := anyTLSOptions("")
	chooseAnyTLS(system, C.TLSEngineWindows)
	require.Equal(t, C.TLSEngineWindows, system.Engine)
	require.Empty(t, system.ALPN)

	reality := anyTLSOptions("chrome")
	reality.Reality = &option.OutboundRealityOptions{Enabled: true}
	chooseAnyTLS(reality, "")
	require.Empty(t, reality.ALPN)

	trojan := anyTLSOptions("")
	trojanH3 := anyTLSOptions("", "h3")
	for _, options := range []*option.OutboundTLSOptions{trojan, trojanH3} {
		chooseTLSEngines([]option.Outbound{{Type: C.TypeTrojan, Options: &option.TrojanOutboundOptions{
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: options},
		}}}, "")
	}
	require.Empty(t, trojan.ALPN)
	require.Nil(t, trojanH3.UTLS)
}

// The ALPN of a Clash subscription reaches the builder.
func TestClashAnyTLSKeepsALPN(t *testing.T) {
	content := "proxies:\n  - {name: a, type: anytls, server: example.com, port: 443, password: p, sni: example.com, alpn: [h3]}\n"
	parsed, err := ParseConfigBytes(libbox.BaseContext(nil), &ReadOptions{Content: content}, false, nil, false)
	require.NoError(t, err)
	require.Regexp(t, `"alpn":\s*(\[\s*)?"h3"`, string(parsed))
}
