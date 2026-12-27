package config

import (
	"context"
	"fmt"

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

// withoutSSHServer turns the SSH server of a profile's Tailscale off: it gives the tailnet a shell on
// this device, and the connection needs none. Refused by noPrograms instead, the whole endpoint would
// be, and with it the start: the tailnet's DNS server is on that endpoint.
func withoutSSHServer(end *option.Endpoint) {
	if tailscale, ok := end.Options.(*option.TailscaleEndpointOptions); ok {
		tailscale.SSHServer = nil
	}
}
