package config

import (
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// ProxyDetail is what a proxy's options say beyond its protocol, as the app shows it after the
// protocol's name: the transport, then the security, "TCP · REALITY", "XHTTP · TLS", "WS". It is
// "" for a protocol that has no transport of its own to choose (Shadowsocks, Hysteria2, WARP, ...)
// and for anything that is not a proxy. Two configs of the same protocol that a filter treats
// differently differ here: a REALITY one and a TLS one, a TCP one and an XHTTP one.
func ProxyDetail(options any) string {
	if transport, tls, ok := proxyStream(options); ok {
		return joinDetail(transportName(transport), securityName(tls))
	}
	return ""
}

// ProxyTransport is the transport of a proxy that has one of its own to choose, as the app keeps
// it in keep-top-transports: transportName in lower case, "tcp", "ws", "grpc", "xhttp", ... It is
// "" for any other proxy, as for ProxyDetail.
func ProxyTransport(options any) string {
	if transport, _, ok := proxyStream(options); ok {
		return strings.ToLower(transportName(transport))
	}
	return ""
}

// ProxySecurity is the security of a proxy that has one of its own to choose, as the app keeps it
// in keep-top-security: "reality", "tls", or "none" for one without TLS. It is "" for any other
// proxy, as for ProxyTransport.
func ProxySecurity(options any) string {
	if _, tls, ok := proxyStream(options); ok {
		if name := securityName(tls); name != "" {
			return strings.ToLower(name)
		}
		return "none"
	}
	return ""
}

// ProxyPort is the port of the server a proxy connects to, as the app keeps it in keep-top-ports. It
// is 0 for a proxy with no single one: port hopping (Hysteria), a WireGuard of several peers, or a
// protocol that finds its server itself (WARP, Psiphon).
func ProxyPort(options any) int {
	switch o := options.(type) {
	case *option.HysteriaOutboundOptions:
		if len(o.ServerPorts) > 0 {
			return 0
		}
	case *option.Hysteria2OutboundOptions:
		if len(o.ServerPorts) > 0 {
			return 0
		}
	case *option.WireGuardEndpointOptions:
		if len(o.Peers) == 1 {
			return int(o.Peers[0].Port)
		}
		return 0
	case *option.AwgEndpointOptions:
		if len(o.Peers) == 1 {
			return int(o.Peers[0].Port)
		}
		return 0
	case *option.LegacyWireGuardOutboundOptions:
		if o.Server == "" && len(o.Peers) == 1 {
			return int(o.Peers[0].ServerPort)
		}
	}
	if server, ok := options.(option.ServerOptionsWrapper); ok {
		return int(server.TakeServerOptions().ServerPort)
	}
	return 0
}

// proxyStream is the V2Ray transport and the TLS of a proxy of a protocol that has them to choose;
// ok is false for any other.
func proxyStream(options any) (transport *option.V2RayTransportOptions, tls *option.OutboundTLSOptions, ok bool) {
	switch o := options.(type) {
	case *option.VLESSOutboundOptions:
		return o.Transport, o.TLS, true
	case *option.VMessOutboundOptions:
		return o.Transport, o.TLS, true
	case *option.TrojanOutboundOptions:
		return o.Transport, o.TLS, true
	}
	return nil, nil, false
}

// ProxyDetails are the details (ProxyDetail) of the outbounds and endpoints of options that have
// one, by tag.
func ProxyDetails(options *option.Options) map[string]string {
	details := make(map[string]string)
	if options == nil {
		return details
	}
	for _, out := range options.Outbounds {
		if detail := ProxyDetail(out.Options); detail != "" {
			details[out.Tag] = detail
		}
	}
	for _, end := range options.Endpoints {
		if detail := ProxyDetail(end.Options); detail != "" {
			details[end.Tag] = detail
		}
	}
	return details
}

// ProxyFieldErrors are the fields that could not be read of the links or configs the outbounds and
// endpoints of options were made from, by tag. Those proxies run without them.
func ProxyFieldErrors(options *option.Options) map[string][]option.FieldError {
	errors := make(map[string][]option.FieldError)
	if options == nil {
		return errors
	}
	add := func(tag string, proxy any) {
		if wrapper, ok := proxy.(option.DialerOptionsWrapper); ok {
			if fields := wrapper.TakeDialerOptions().FieldErrors; len(fields) > 0 {
				errors[tag] = fields
			}
		}
	}
	for _, out := range options.Outbounds {
		add(out.Tag, out.Options)
	}
	for _, end := range options.Endpoints {
		add(end.Tag, end.Options)
	}
	return errors
}

// transportName is how the app names a V2Ray transport; none is plain TCP.
func transportName(transport *option.V2RayTransportOptions) string {
	if transport == nil {
		return "TCP"
	}
	switch transport.Type {
	case "", C.V2RayTransportTypeRaw:
		return "TCP"
	case C.V2RayTransportTypeWebsocket:
		return "WS"
	case C.V2RayTransportTypeGRPC:
		return "gRPC"
	case C.V2RayTransportTypeHTTP:
		return "HTTP"
	case C.V2RayTransportTypeHTTPUpgrade:
		return "HTTPUpgrade"
	case C.V2RayTransportTypeXHTTP:
		return "XHTTP"
	case C.V2RayTransportTypeQUIC:
		return "QUIC"
	case C.V2RayTransportTypeKCP, C.V2RayTransportTypeKCPAlias:
		return "mKCP"
	case C.V2RayTransportTypeXDrive:
		return "XDrive"
	}
	return transport.Type
}

// securityName is REALITY, TLS, or nothing for a proxy without TLS.
func securityName(tls *option.OutboundTLSOptions) string {
	switch {
	case tls == nil || !tls.Enabled:
		return ""
	case tls.Reality != nil && tls.Reality.Enabled:
		return "REALITY"
	}
	return "TLS"
}

func joinDetail(parts ...string) string {
	detail := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if detail != "" {
			detail += " · "
		}
		detail += part
	}
	return detail
}
