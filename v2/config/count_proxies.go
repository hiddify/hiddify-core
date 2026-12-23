package config

import (
	"bytes"
	"context"
	"net/netip"
	"strings"
	"sync"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// the parser is not made for reading two profiles at once
var countProxiesAccess sync.Mutex

// CountUsableProxies counts the proxies in the body of a subscription that can be used, for choosing
// between the answers a provider gives to different clients. A body that can not be read has none, and
// neither has one whose entries only carry a message ("app not supported", on 0.0.0.0:1). known is
// false for a body whose proxies can not be counted without the user or another download: a locked or
// encrypted one, or a list of other subscriptions.
func CountUsableProxies(ctx context.Context, content []byte) (count int, known bool) {
	countProxiesAccess.Lock()
	defer countProxiesAccess.Unlock()
	defer DeferPanicToError("count proxies", func(error) { count, known = 0, true })

	unprotected, err := Unprotect(ctx, content)
	if err != nil {
		return 0, false
	}
	for line := range bytes.Lines(unprotected.Content) {
		if isSubscriptionLink(string(bytes.TrimSpace(line))) {
			return 0, false
		}
	}
	options, err := parseOpenedContent(ctx, unprotected.Content, DefaultHiddifyOptions(), false)
	if err != nil {
		return 0, true
	}
	for _, out := range options.Outbounds {
		if isUserProxy(out.Tag, out.Type) && isUsableOutbound(out) {
			count++
		}
	}
	for _, end := range options.Endpoints {
		if isUserProxy(end.Tag, end.Type) && isUsableEndpoint(end) {
			count++
		}
	}
	return count, true
}

func isUsableOutbound(out option.Outbound) bool {
	switch out.Type {
	case C.TypeBalancer, C.TypeFallback, C.TypeHInvalidConfig:
		return false
	}
	if isPlainDirect(out) {
		return false
	}
	if server, ok := out.Options.(option.ServerOptionsWrapper); ok {
		options := server.TakeServerOptions()
		// 0: the type has no port, or more than one (Hysteria2's port hopping)
		return options.ServerPort != 1 && isServerAddress(options.Server)
	}
	return true
}

func isUsableEndpoint(end option.Endpoint) bool {
	if end.Type == C.TypeHInvalidConfig {
		return false
	}
	if wireguard, ok := end.Options.(*option.WireGuardEndpointOptions); ok && len(wireguard.Peers) > 0 {
		peer := wireguard.Peers[0]
		return peer.Port != 1 && isServerAddress(peer.Address)
	}
	return true
}

// isServerAddress tells an address a server can have from those panels give the entries that are only
// a message: this device's own, or none.
func isServerAddress(address string) bool {
	if ip, err := netip.ParseAddr(strings.Trim(address, "[]")); err == nil {
		return !ip.IsUnspecified() && !ip.IsLoopback()
	}
	return !strings.EqualFold(address, "localhost")
}
