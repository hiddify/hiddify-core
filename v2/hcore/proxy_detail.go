package hcore

import (
	"strings"
	"sync/atomic"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// runningProxyDetails are the details (config.ProxyDetail) of the proxies of the config the
// engine runs, by tag: read from its options, so a proxy keep top leaves at rest, which has no
// real outbound, shows them as well as one in use.
var runningProxyDetails atomic.Pointer[map[string]string]

// rememberProxyDetails keeps the details, and the identities its speeds are kept by
// (proxyIdentities), of the config the engine runs now: after a start, or a hot reload,
// that applied it.
func rememberProxyDetails(options *option.Options) {
	proxyDetailsToRemember(options)()
}

// proxyDetailsToRemember reads them from options, which may go then, and returns what remembers them
// once the engine runs.
func proxyDetailsToRemember(options *option.Options) func() {
	details := config.ProxyDetails(options)
	identities := proxyIdentities(options)
	return func() {
		runningProxyDetails.Store(&details)
		runningProxyIdentities.Store(&identities)
	}
}

// displayTypeWithDetail is the type the app shows for outbound: the display type, with the
// proxy's transport and security after its protocol's name, "VLESS · XHTTP · REALITY", before
// anything the display type adds (why it failed).
func displayTypeWithDetail(outbound adapter.Outbound) string {
	display := adapter.DisplayType(outbound)
	details := runningProxyDetails.Load()
	if details == nil {
		return display
	}
	detail := (*details)[outbound.Tag()]
	if detail == "" {
		return display
	}
	name := C.ProxyDisplayName(outbound.Type())
	if !strings.HasPrefix(display, name) {
		return display
	}
	return name + " · " + detail + display[len(name):]
}
