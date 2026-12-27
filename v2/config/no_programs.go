package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/service"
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

// KeepInItsPlace is keepInItsPlace and keepOutboundInItsPlace for a config that is not built, a raw one.
func KeepInItsPlace(options *option.Options) {
	for i := range options.Endpoints {
		keepInItsPlace(&options.Endpoints[i])
	}
	for i := range options.Outbounds {
		keepOutboundInItsPlace(&options.Outbounds[i])
	}
}

// keepInItsPlace takes from a profile's endpoint what reaches into this device:
//
//   - the SSH server of a Tailscale: it gives the tailnet a shell, and the connection needs none. Refused
//     by noPrograms instead, the whole endpoint would be, and with it the start: the tailnet's DNS
//     server is on that endpoint;
//   - the folder of the files the tailnet sends, and that of its state, when it is not one below the
//     core's own: the tailnet is the profile's, so it wrote files of its choice to any folder, as root in
//     the desktop's VPN service, and one read by cron or at sign-in runs what is in it.
func keepInItsPlace(end *option.Endpoint) {
	if tailscale, ok := end.Options.(*option.TailscaleEndpointOptions); ok {
		tailscale.SSHServer = nil
		tailscale.TaildropDirectory = ""
		tailscale.StateDirectory = ownDirectory(tailscale.StateDirectory, "tailscale")
	}
}

// keepOutboundInItsPlace is keepInItsPlace for an outbound: the data folder of Psiphon, whose server list
// is a file the profile names the source of.
func keepOutboundInItsPlace(out *option.Outbound) {
	if psiphon, ok := out.Options.(*option.PsiphonOutboundOptions); ok {
		psiphon.DataDirectory = ownDirectory(psiphon.DataDirectory, "psiphon")
	}
}

// ownDirectory is directory when it is below the core's own folder, or empty for the default; else a name
// below it, base and a number of its own, as two endpoints must not share one.
func ownDirectory(directory string, base string) string {
	if directory == "" || filepath.IsLocal(directory) && !strings.ContainsAny(directory, "$%") {
		return directory
	}
	sum := sha256.Sum256([]byte(directory))
	return base + "-" + hex.EncodeToString(sum[:4])
}
