package config

import (
	"os"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/service/filemanager"
	"github.com/stretchr/testify/require"
)

// The tailnet of a profile's Tailscale is the profile's own, and it sent files into any folder the profile
// named: as root in the desktop's VPN service.
func TestAProfileChoosesNoFolderOfTheDevice(t *testing.T) {
	own := t.TempDir()
	ctx := filemanager.WithDefault(libbox.BaseContext(nil), own, t.TempDir(), os.Getuid(), os.Getgid())
	build := func(directory string) (*option.TailscaleEndpointOptions, *option.PsiphonOutboundOptions) {
		options, err := BuildConfig(ctx, DefaultHiddifyOptions(), &ReadOptions{Content: `{"outbounds":[
			{"type":"psiphon","tag":"p","data_directory":"` + directory + `"},
			{"type":"socks","tag":"s","server":"192.0.2.1","server_port":1}],
		"endpoints":[{"type":"tailscale","tag":"t","ssh_server":true,"state_directory":"` + directory + `","taildrop_directory":"` + directory + `"}]}`})
		require.NoError(t, err)
		var psiphon *option.PsiphonOutboundOptions
		for _, out := range options.Outbounds {
			if out.Tag == "p" {
				psiphon = out.Options.(*option.PsiphonOutboundOptions)
			}
		}
		return options.Endpoints[0].Options.(*option.TailscaleEndpointOptions), psiphon
	}
	for _, directory := range []string{"/etc/cron.d", "../../etc", "a/../../b", "$HOME/x"} {
		tailscale, psiphon := build(directory)
		require.Nil(t, tailscale.SSHServer)
		require.Empty(t, tailscale.TaildropDirectory)
		require.Regexp(t, `^tailscale-[0-9a-f]{8}$`, tailscale.StateDirectory, directory)
		require.Regexp(t, `^psiphon-[0-9a-f]{8}$`, psiphon.DataDirectory, directory)
	}
	// one of the core's own keeps the login that is in it
	for _, directory := range []string{"data/work", own + "/data/work"} {
		tailscale, psiphon := build(directory)
		require.Equal(t, "data/work", tailscale.StateDirectory)
		require.Equal(t, "data/work", psiphon.DataDirectory)
		require.Empty(t, tailscale.TaildropDirectory)
	}
}
