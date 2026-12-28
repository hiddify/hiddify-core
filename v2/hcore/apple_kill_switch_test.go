package hcore

import (
	"context"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

type appleTunnel struct {
	libbox.PlatformInterface
	extension, allNetworks bool
}

func (p appleTunnel) UnderNetworkExtension() bool { return p.extension }
func (p appleTunnel) IncludeAllNetworks() bool    { return p.allNetworks }

// The config that runs, by what the tunnel says of its kill switch (hiddify-app#3048).
func TestBuildRunningConfigAppleKillSwitch(t *testing.T) {
	oldOptions, oldPlatform := static.HiddifyOptions.Load(), static.globalPlatformInterface
	t.Cleanup(func() {
		static.HiddifyOptions.Store(oldOptions)
		static.globalPlatformInterface = oldPlatform
	})
	const profile = `{"outbounds":[{"type":"socks","tag":"a","server":"127.0.0.1","server_port":1080}]}`
	for _, c := range []struct {
		platform libbox.PlatformInterface
		want     string
	}{
		{nil, "system"},
		{appleTunnel{extension: true}, "system"},
		{appleTunnel{allNetworks: true}, "system"},
		{appleTunnel{extension: true, allNetworks: true}, ""},
	} {
		static.HiddifyOptions.Store(config.DefaultHiddifyOptions())
		static.HiddifyOptions.Load().EnableTun, static.HiddifyOptions.Load().TUNStack = true, "system"
		static.globalPlatformInterface = c.platform
		ctx := libbox.BaseContext(nil)
		options, _, err := buildRunningConfig(context.WithoutCancel(ctx), &StartRequest{ConfigContent: profile}, static.settings())
		require.NoError(t, err)
		found := false
		for _, inbound := range options.Inbounds {
			if tun, ok := inbound.Options.(*option.TunInboundOptions); ok {
				found = true
				require.Equal(t, c.want, tun.Stack, "%+v", c.platform)
			}
		}
		require.True(t, found)
	}
}
