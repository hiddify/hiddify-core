package hcore

import (
	"net"

	"github.com/sagernet/sing-box/option"
)

// clashAPIAddress is where the settings put the Clash API and where the running core has it.
// Used by the operations only (static.lock held).
var clashAPIAddress struct{ asked, used string }

// freeClashAPIPort moves the Clash API to a free port when another program holds its own. Its port
// is a fixed one, and sing-box fails the whole start when it cannot listen there, so the second
// Hiddify of a machine never connected: the one in Android's work profile shares the loopback ports
// with the personal one (hiddify-app#3025). The connection does not need that port.
//
// A hot reload keeps the running core's address: the port is held by this core itself, and a
// changed one cannot be hot reloaded.
func freeClashAPIPort(options *option.Options, running bool) {
	if options.Experimental == nil || options.Experimental.ClashAPI == nil {
		return
	}
	api := options.Experimental.ClashAPI
	asked := api.ExternalController
	if asked == "" {
		return
	}
	if running {
		if asked == clashAPIAddress.asked {
			api.ExternalController = clashAPIAddress.used
		}
		return
	}
	clashAPIAddress.asked, clashAPIAddress.used = asked, asked
	listener, err := net.Listen("tcp", asked)
	if err == nil {
		listener.Close()
		return
	}
	host, _, splitErr := net.SplitHostPort(asked)
	if splitErr != nil {
		return // not an address: the start says so
	}
	free, freeErr := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if freeErr != nil {
		return // not about the port: the start reports it
	}
	used := free.Addr().String()
	free.Close()
	Log(LogLevel_WARNING, LogType_CORE, "Clash API: cannot listen on ", asked, " (", err.Error(), "), using ", used)
	api.ExternalController = used
	clashAPIAddress.used = used
}
