package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// setNetworkBonding spreads the proxies' TCP connections over all the device's networks (Wi-Fi,
// mobile data, Ethernet) with hiddify-sing-box's network_strategy "spread". The strategy binds
// sockets to interfaces, so it needs auto_detect_interface, on Android, iOS and in the proxy modes too.
//
// The direct outbounds stay on the default network: a site reached without the proxy would see one
// user come from two addresses, which logs them out of banks and the like. Through the proxy it
// sees the server's address, whatever network carried the connection.
func setNetworkBonding(options *option.Options, hopt *HiddifyOptions) {
	if !hopt.NetworkBonding || options.Route == nil {
		return
	}
	options.Route.AutoDetectInterface = true
	spread := option.NetworkStrategy(C.NetworkStrategySpread)
	options.Route.DefaultNetworkStrategy = &spread
	for _, outbound := range options.Outbounds {
		if direct, isDirect := outbound.Options.(*option.DirectOutboundOptions); isDirect && direct != nil && direct.NetworkStrategy == nil {
			single := option.NetworkStrategy(C.NetworkStrategyDefault)
			direct.NetworkStrategy = &single
		}
	}
}
