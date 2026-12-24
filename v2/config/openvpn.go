package config

import "github.com/sagernet/sing-box/option"

// openVPNExitNotify has every OpenVPN client tell its server over UDP that it leaves, as a profile
// seldom asks for. A server that is not told keeps the session for about two minutes, and one that
// allows an account a single session refuses the next login meanwhile, as with a wrong password:
// after a hot reload or a quick reconnect the app asked for a password that was right
// (hiddify-app#3060). A profile that sets explicit_exit_notify keeps its own value, and over TCP it
// does nothing.
func openVPNExitNotify(endpoints []option.Endpoint) {
	for _, endpoint := range endpoints {
		client, isClient := endpoint.Options.(*option.OpenVPNClientEndpointOptions)
		if isClient && client.ExplicitExitNotify == 0 && client.TLS != nil {
			client.ExplicitExitNotify = 1
		}
	}
}
