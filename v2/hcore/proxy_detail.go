package hcore

import (
	"strings"
	"sync/atomic"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/hiddify/redact"
	"github.com/sagernet/sing-box/option"
)

// runningProxyDetails are the details (config.ProxyDetail) of the proxies of the config the
// engine runs, by tag: read from its options, so a proxy keep top leaves at rest, which has no
// real outbound, shows them as well as one in use.
var runningProxyDetails atomic.Pointer[map[string]string]

// runningFieldErrors are the fields of those proxies that could not be read (config.ProxyFieldErrors), by tag.
var runningFieldErrors atomic.Pointer[map[string][]option.FieldError]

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
	fieldErrors := config.ProxyFieldErrors(options)
	identities := proxyIdentities(options)
	return func() {
		runningProxyDetails.Store(&details)
		runningFieldErrors.Store(&fieldErrors)
		runningProxyIdentities.Store(&identities)
	}
}

// fieldErrors are the fields of tag's config that could not be read, for the app.
func fieldErrors(tag string) []*FieldError {
	all := runningFieldErrors.Load()
	if all == nil {
		return nil
	}
	var fields []*FieldError
	for _, field := range (*all)[tag] {
		// an encrypted profile's servers are not told in errors
		fields = append(fields, &FieldError{Name: field.Field, Reason: redact.String(field.Reason)})
	}
	return fields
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
