package config

import (
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

const testVLESSEncryption = "mlkem768x25519plus.random.0rtt.cHVibGljLWtleQ"

func vlessOutboundsByTag(t *testing.T, content string) map[string]*option.VLESSOutboundOptions {
	t.Helper()
	options, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: content}, false, DefaultHiddifyOptions(), false)
	if err != nil {
		t.Fatal(err)
	}
	outbounds := map[string]*option.VLESSOutboundOptions{}
	for _, outbound := range options.Outbounds {
		if outbound.Type == C.TypeVLESS {
			outbounds[outbound.Tag] = outbound.Options.(*option.VLESSOutboundOptions)
		}
	}
	return outbounds
}

// Clash.Meta's VLESS "encryption" and "network: xhttp", which clash2singbox drops: the proxy became
// plain VLESS over TCP without encryption, which an XHTTP server refuses. And "network: http",
// which clash2singbox made HTTP/2 over TLS.
func TestClashVLESSTransportsAndEncryption(t *testing.T) {
	outbounds := vlessOutboundsByTag(t, `
proxies:
  - name: X
    type: vless
    server: 192.0.2.1
    port: 27613
    udp: true
    uuid: 062c4ff0-1ceb-4ded-9891-ea98859ba21a
    encryption: `+testVLESSEncryption+`
    network: xhttp
    xhttp-opts:
      path: /assets
      host: example.com
      mode: stream-up
      headers: {X-Test: 1}
      x-padding-bytes: 100-1000
      x-padding-obfs-mode: false
      uplink-chunk-size: "4096"
      reuse-settings: {max-connections: 16-32, h-keep-alive-period: 30}
  - name: D
    type: vless
    server: 192.0.2.2
    port: 443
    uuid: 062c4ff0-1ceb-4ded-9891-ea98859ba21a
    encryption: none
    tls: true
    servername: up.example.com
    network: xhttp
    xhttp-opts:
      path: /up
      mode: packet-up
      download-settings:
        server: 192.0.2.3
        port: 8443
        path: /down
        servername: down.example.com
  - name: T
    type: vless
    server: 192.0.2.4
    port: 443
    uuid: 062c4ff0-1ceb-4ded-9891-ea98859ba21a
  - name: H
    type: vless
    server: 192.0.2.5
    port: 443
    uuid: 062c4ff0-1ceb-4ded-9891-ea98859ba21a
    tls: true
    servername: example.com
    reality-opts: {public-key: QskRUIe8PmCbZltgYq9FKT4wEOHV6qLRX51nFF-lIjY, short-id: f0ed3d6b8fdc7b97}
    network: http
    http-opts: {path: [/assets]}
`)
	x := outbounds["X"]
	if x == nil || x.Encryption != testVLESSEncryption {
		t.Fatalf("X encryption: %+v", x)
	}
	if x.Transport == nil || x.Transport.Type != C.V2RayTransportTypeXHTTP {
		t.Fatalf("X transport: %+v", x.Transport)
	}
	xhttp := x.Transport.XHTTPOptions
	if xhttp.Mode != "stream-up" || xhttp.Path != "/assets" || xhttp.Host != "example.com" || xhttp.Headers["X-Test"] != "1" {
		t.Errorf("X xhttp: %+v", xhttp)
	}
	if xhttp.XPaddingBytes.From != 100 || xhttp.XPaddingBytes.To != 1000 || xhttp.UplinkChunkSize.From != 4096 || xhttp.UplinkChunkSize.To != 4096 {
		t.Errorf("X padding %+v, chunk %+v", xhttp.XPaddingBytes, xhttp.UplinkChunkSize)
	}
	if xhttp.Xmux == nil || xhttp.Xmux.MaxConnections.From != 16 || xhttp.Xmux.MaxConnections.To != 32 || xhttp.Xmux.HKeepAlivePeriod != 30 {
		t.Errorf("X xmux: %+v", xhttp.Xmux)
	}

	d := outbounds["D"]
	if d == nil || d.Encryption != "" || d.Transport == nil || d.Transport.Type != C.V2RayTransportTypeXHTTP {
		t.Fatalf("D: %+v", d)
	}
	download := d.Transport.XHTTPOptions.Download
	if download == nil {
		t.Fatal("D: no download")
	}
	if download.Server != "192.0.2.3" || download.ServerPort != 8443 || download.Path != "/down" {
		t.Errorf("D download: %s:%d %s", download.Server, download.ServerPort, download.Path)
	}
	if download.TLS == nil || !download.TLS.Enabled || download.TLS.ServerName != "down.example.com" {
		t.Errorf("D download TLS: %+v", download.TLS)
	}

	// Clash.Meta's "network: http" is HTTP/1.1, also over TLS or REALITY.
	if h := outbounds["H"]; h == nil || h.Transport == nil || h.Transport.Type != C.V2RayTransportTypeHTTP || h.Transport.HTTPOptions.Version != 1 {
		t.Errorf("H transport: %+v", h.Transport)
	}

	if tcp := outbounds["T"]; tcp == nil || tcp.Transport != nil || tcp.Encryption != "" {
		t.Errorf("T: %+v", tcp)
	}
}
