package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/filemanager"
)

// noPrograms refuses what makes a config start a program or open a shell on this device: the Tor
// outbound (it runs a tor program, with the path, arguments and torrc of the config), the wrappers
// of OpenConnect and Tailscale's ssh_server. A profile comes from somebody else, and on a desktop
// the core may run as root.
type noPrograms struct{}

// harmlessFeatures are what the engine asks about that starts no program. Anything else is refused,
// also what a later engine adds.
var harmlessFeatures = map[string]bool{"NTP `write_to_system`": true}

func (noPrograms) CheckFeature(_ context.Context, feature string) error {
	if harmlessFeatures[feature] {
		return nil
	}
	return fmt.Errorf("%s is refused: a config can not run a program on this device", feature)
}

// WithoutPrograms returns ctx for an engine whose config can not run a program. The proxy that
// needs one is there and shows the reason; it, and what connects through it, carry nothing.
func WithoutPrograms(ctx context.Context) context.Context {
	return service.ContextWith[adapter.SecurityPolicy](ctx, noPrograms{})
}

// KeepInItsPlace takes from a config what reaches into this device:
//
//   - the SSH server of a Tailscale: it gives the tailnet a shell, and the connection needs none. Refused
//     by noPrograms instead, the whole endpoint would be, and with it the start: the tailnet's DNS
//     server is on that endpoint;
//   - the folder of the files the tailnet sends, and that of its state, when it is not one below the
//     core's own: the tailnet is the profile's, so it wrote files of its choice to any folder, as root in
//     the desktop's VPN service, and one read by cron or at sign-in runs what is in it;
//   - the data folder of Psiphon, whose server list is a file the profile names the source of.
func KeepInItsPlace(ctx context.Context, options *option.Options) {
	for _, end := range options.Endpoints {
		if tailscale, ok := end.Options.(*option.TailscaleEndpointOptions); ok {
			tailscale.SSHServer = nil
			tailscale.TaildropDirectory = ""
			tailscale.StateDirectory = ownDirectory(ctx, end.Tag, tailscale.StateDirectory, "tailscale")
		}
	}
	for _, out := range options.Outbounds {
		if psiphon, ok := out.Options.(*option.PsiphonOutboundOptions); ok {
			psiphon.DataDirectory = ownDirectory(ctx, out.Tag, psiphon.DataDirectory, "psiphon")
		}
	}
}

// ownDirectory is directory, relative to the core's own folder, when it is below that, or empty for the
// default; else a name below it, base and a number of its own, as two endpoints must not share one.
func ownDirectory(ctx context.Context, tag string, directory string, base string) string {
	if directory == "" {
		return ""
	}
	if !strings.ContainsAny(directory, "$%") {
		below := directory
		if own := filepath.Dir(filemanager.BasePath(ctx, "x")); filepath.IsAbs(directory) && filepath.IsAbs(own) {
			if relative, err := filepath.Rel(own, directory); err == nil {
				below = relative
			}
		}
		if filepath.IsLocal(below) {
			return below
		}
	}
	sum := sha256.Sum256([]byte(directory))
	replaced := base + "-" + hex.EncodeToString(sum[:4])
	log.Warn("[", tag, "] a profile chooses no folder outside the app's own: ", replaced, " is used, and a sign-in kept in the other one is made again")
	return replaced
}
