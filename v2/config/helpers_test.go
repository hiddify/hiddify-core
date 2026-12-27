package config

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

// Helpers that the committed tests use and that were only in test files git ignores.

const geoURL = "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set"

const chainTestProfile = `{"outbounds":[
	{"type":"socks","tag":"proxy-a","server":"127.0.0.1","server_port":1080},
	{"type":"socks","tag":"proxy-b","server":"127.0.0.1","server_port":1081}
]}`

const oneProxyProfile = `{"outbounds":[{"type":"socks","tag":"proxy-a","server":"127.0.0.1","server_port":1080}]}`

func testContext(t *testing.T) context.Context {
	t.Helper()
	return libbox.BaseContext(nil)
}

// settings in the shape the app sends (SingboxConfigOption.toJson)
func chainTestOptions(t *testing.T, settings string) *HiddifyOptions {
	t.Helper()
	opts := DefaultHiddifyOptions()
	if err := json.Unmarshal([]byte(settings), opts); err != nil {
		t.Fatalf("settings: %v", err)
	}
	return opts
}

func buildChainConfig(t *testing.T, settings string) *option.Options {
	t.Helper()
	options, err := BuildConfig(libbox.BaseContext(nil), chainTestOptions(t, settings), &ReadOptions{Content: chainTestProfile})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	return options
}

func selectorItems(options *option.Options) []string {
	for _, out := range options.Outbounds {
		if out.Tag == OutboundSelectTag {
			return option.OutboundTags(out.Options.(*option.SelectorOutboundOptions).Outbounds)
		}
	}
	return nil
}
