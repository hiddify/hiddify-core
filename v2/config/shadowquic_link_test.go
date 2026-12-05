package config

import (
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// An sq:// link in a subscription becomes a ShadowQUIC outbound that the core's sing-box builds.
func TestShadowQUICLinkBuilds(t *testing.T) {
	parsed, err := parseConfigContent(testContext(t), []byte("sq://user:pass@203.0.113.10:8443?sni=www.example.com&alpn=h3#sq-proxy"), false, DefaultHiddifyOptions(), false)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := parsed.MarshalJSONContext(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	options := builtConfig(t, `{}`, string(profile))
	for _, out := range options.Outbounds {
		if out.Type == C.TypeShadowQUIC {
			sq := out.Options.(*option.ShadowQUICOutboundOptions)
			if sq.Username != "user" || sq.ServerName != "www.example.com" || !sq.UDPOverStream {
				t.Fatalf("options %+v", sq)
			}
			return
		}
		if lazy, ok := out.Options.(*option.HLazyOptions); ok && lazy.Type == C.TypeShadowQUIC {
			return
		}
	}
	t.Fatalf("no shadowquic outbound in %+v", options.Outbounds)
}
