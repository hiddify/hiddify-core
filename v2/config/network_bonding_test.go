package config

import (
	"encoding/json"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

func buildBonding(t *testing.T, settings string) *option.Options {
	t.Helper()
	hopt := DefaultHiddifyOptions()
	if err := json.Unmarshal([]byte(settings), hopt); err != nil {
		t.Fatal(err)
	}
	options, err := BuildConfig(libbox.BaseContext(nil), hopt, &ReadOptions{
		Content: `{"outbounds":[{"type":"vless","tag":"a","server":"203.0.113.1","server_port":443,"uuid":"b831381d-6324-4d53-ad4f-8cda48b30811"}]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = libbox.CheckConfigOptions(options); err != nil {
		t.Fatal(err)
	}
	return options
}

func TestNetworkBonding(t *testing.T) {
	options := buildBonding(t, `{}`)
	if options.Route.DefaultNetworkStrategy != nil || options.Route.AutoDetectInterface {
		t.Fatal("bonding is on without network-bonding")
	}
	options = buildBonding(t, `{"network-bonding":true}`)
	strategy := options.Route.DefaultNetworkStrategy
	if strategy == nil || C.NetworkStrategy(*strategy) != C.NetworkStrategySpread || !options.Route.AutoDetectInterface {
		t.Fatalf("default_network_strategy = %v, auto_detect_interface = %v", strategy, options.Route.AutoDetectInterface)
	}
	direct := 0
	for _, outbound := range options.Outbounds {
		if it, ok := outbound.Options.(*option.DirectOutboundOptions); ok {
			direct++
			if it.NetworkStrategy == nil || C.NetworkStrategy(*it.NetworkStrategy) != C.NetworkStrategyDefault {
				t.Errorf("%s leaves over every network", outbound.Tag)
			}
		}
	}
	if direct == 0 {
		t.Fatal("no direct outbound")
	}
}
