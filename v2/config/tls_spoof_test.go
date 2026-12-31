package config

import (
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func embedOf(t *testing.T, options *option.Options, tag string) (string, *option.OutboundTLSOptions) {
	t.Helper()
	for _, out := range options.Outbounds {
		if out.Tag != tag {
			continue
		}
		dialer := out.Options.(option.DialerOptionsWrapper).TakeDialerOptions()
		mask := ""
		if dialer.FinalMask != nil {
			for _, item := range dialer.FinalMask.TCP {
				mask += item.Type + string(item.Settings)
			}
		}
		return mask, out.Options.(option.OutboundTLSOptionsWrapper).TakeOutboundTLSOptions()
	}
	t.Fatalf("no outbound %q", tag)
	return "", nil
}

func TestEmbedSpoof(t *testing.T) {
	const (
		tricks = `{"spoof-sni":"1.allowed.example","spoof-method":"embed","spoof-ttl":9}`
		want   = `decoy222{"mode":"embed.1.1.allowed.example"}`
		id     = `"uuid":"` + fragmentUUID + `"`
		server = `"tag":"p","server":"192.0.2.1","server_port":443`
		tls    = `"tls":{"enabled":true,"server_name":"example.com"}`
	)
	for _, c := range []struct {
		name, tricks, outbound, want string
	}{
		{"vless", tricks, `{"type":"vless",` + server + `,` + id + `,` + tls + `}`, want},
		{"vmess ws", tricks, `{"type":"vmess",` + server + `,` + id + `,` + tls + `,"transport":{"type":"ws"}}`, want},
		{"trojan", tricks, `{"type":"trojan",` + server + `,"password":"x",` + tls + `}`, want},
		{"firefox fingerprint", tricks, `{"type":"trojan",` + server + `,"password":"x","tls":{"enabled":true,"server_name":"example.com","utls":{"enabled":true,"fingerprint":"firefox"}}}`, want},
		{"no name", `{"spoof-method":"embed"}`, `{"type":"trojan",` + server + `,"password":"x",` + tls + `}`, ""},
		{"a name the mask refuses", `{"spoof-sni":"a_b.example","spoof-method":"embed"}`, `{"type":"trojan",` + server + `,"password":"x",` + tls + `}`, ""},
		{"no uTLS", tricks, `{"type":"trojan",` + server + `,"password":"x","tls":{"enabled":true,"server_name":"example.com","utls":{"enabled":true,"fingerprint":"unsafe"}}}`, ""},
		{"go engine", tricks, `{"type":"trojan",` + server + `,"password":"x","tls":{"enabled":true,"engine":"go","server_name":"example.com"}}`, ""},
		{"record fragment", tricks, `{"type":"trojan",` + server + `,"password":"x","tls":{"enabled":true,"server_name":"example.com","record_fragment":true}}`, ""},
		{"fast open", tricks, `{"type":"trojan",` + server + `,"password":"x","tcp_fast_open":true,` + tls + `}`, ""},
		{"same name", tricks, `{"type":"trojan",` + server + `,"password":"x","tls":{"enabled":true,"server_name":"1.allowed.example"}}`, ""},
		{"quic", tricks, `{"type":"vless",` + server + `,` + id + `,` + tls + `,"transport":{"type":"quic"}}`, ""},
		{"reality", tricks, `{"type":"vless",` + server + `,` + id + `,"tls":{"enabled":true,"server_name":"example.com","utls":{"enabled":true,"fingerprint":"chrome"},"reality":{"enabled":true,"public_key":"jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0","short_id":"01"}}}`, ""},
		{"behind a detour", tricks, `{"type":"trojan",` + server + `,"password":"x","detour":"q",` + tls + `},{"type":"socks","tag":"q","server":"192.0.2.2","server_port":1080}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			mask, tls := embedOf(t, buildFragmentConfig(t, c.tricks, c.outbound), "p")
			if mask != c.want {
				t.Fatalf("masks %q, want %q", mask, c.want)
			}
			if tls.Spoof != "" || tls.SpoofMethod != "" || tls.SpoofTTL != 0 {
				t.Fatalf("sing-box's own spoof is set: %q %q %d", tls.Spoof, tls.SpoofMethod, tls.SpoofTTL)
			}
			if c.want != "" && !tls.UTLS.UsesUTLS() {
				t.Fatal("the embedded fake needs uTLS")
			}
		})
	}

	t.Run("not with the fragment", func(t *testing.T) {
		options := buildFragmentConfig(t, `{"enable-fragment":true,"spoof-sni":"allowed.example","spoof-method":"embed"}`, `{"type":"trojan",`+server+`,"password":"x",`+tls+`}`)
		if mask, _ := embedOf(t, options, "p"); mask != "" {
			t.Fatalf("masks %q", mask)
		}
	})
	t.Run("the system's TLS is not used", func(t *testing.T) {
		tls := &option.OutboundTLSOptions{Enabled: true, ServerName: "example.com"}
		out := option.Outbound{Type: C.TypeTrojan, Options: &option.TrojanOutboundOptions{OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: tls}}}
		patchOutboundsTLSSpoof([]option.Outbound{out}, HiddifyOptions{TLSTricks: TLSTricks{SpoofSNI: "allowed.example", SpoofMethod: "embed"}})
		chooseTLSEngines([]option.Outbound{out}, C.TLSEngineApple)
		if tls.Engine != "" || !tls.UTLS.UsesUTLS() {
			t.Fatalf("engine %q", tls.Engine)
		}
	})
}
