package hcore

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	sbdns "github.com/sagernet/sing-box/dns"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"

	mDNS "github.com/miekg/dns"
)

// routeTestTimeout bounds the DNS queries of one test; the DNS servers have their own timeouts.
const routeTestTimeout = 15 * time.Second

func (s *CoreService) TestRoute(ctx context.Context, req *RouteTestRequest) (*RouteTestResponse, error) {
	return static.TestRoute(ctx, req), nil
}

// routeTarget is what the user asked about: a domain, an address, or a domain at an address the
// program already knows, a port and a network.
type routeTarget struct {
	domain  string
	address netip.Addr
	port    uint16
	network string
}

// parseRouteTarget reads a domain, an address, host:port or a URL. The port of the request is
// used when the target has none, then the URL scheme's, then 443.
func parseRouteTarget(req *RouteTestRequest) (routeTarget, error) {
	target := routeTarget{network: N.NetworkTCP}
	switch strings.ToLower(strings.TrimSpace(req.GetNetwork())) {
	case "", N.NetworkTCP:
	case N.NetworkUDP:
		target.network = N.NetworkUDP
	default:
		return target, E.New("network must be tcp or udp")
	}
	text := strings.TrimSpace(req.GetTarget())
	var port uint16
	if req.GetPort() > 0 {
		if req.GetPort() > 65535 {
			return target, E.New("port out of range")
		}
		port = uint16(req.GetPort())
	}
	if address := strings.TrimSpace(req.GetAddress()); address != "" {
		parsed, err := parseRouteAddress(address)
		if err != nil {
			return target, E.New("not an IP address: ", address)
		}
		target.address = parsed
		if text == "" {
			// an address alone is the target
			text = parsed.String()
		}
	}
	host := text
	if strings.Contains(text, "://") {
		parsed, err := url.Parse(text)
		if err != nil || parsed.Hostname() == "" {
			return target, E.New("not a URL: ", text)
		}
		host = parsed.Hostname()
		if parsed.Port() != "" {
			number, err := strconv.ParseUint(parsed.Port(), 10, 16)
			if err != nil {
				return target, E.New("bad port in ", text)
			}
			port = uint16(number)
		} else if port == 0 {
			switch strings.ToLower(parsed.Scheme) {
			case "http", "ws":
				port = 80
			}
		}
	} else if splitHost, splitPort, err := net.SplitHostPort(text); err == nil {
		number, err := strconv.ParseUint(splitPort, 10, 16)
		if err != nil {
			return target, E.New("bad port in ", text)
		}
		host, port = splitHost, uint16(number)
	} else {
		host = strings.TrimSuffix(strings.TrimPrefix(text, "["), "]")
	}
	if port == 0 {
		port = 443
	}
	target.port = port
	if address, err := parseRouteAddress(host); err == nil {
		if target.address.IsValid() && target.address != address {
			return target, E.New("two IP addresses: ", address, " and ", target.address)
		}
		target.address = address
		return target, nil
	}
	domain := strings.ToLower(strings.TrimSuffix(host, "."))
	if domain == "" || strings.ContainsAny(domain, " /\\@") {
		return target, E.New("not a domain or an IP address: ", text)
	}
	if _, ok := mDNS.IsDomainName(domain); !ok {
		return target, E.New("not a domain or an IP address: ", text)
	}
	target.domain = domain
	return target, nil
}

// parseRouteAddress reads an IP address, an IPv6 one with or without its brackets.
func parseRouteAddress(text string) (netip.Addr, error) {
	address, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(text, "["), "]"))
	return address.Unmap(), err
}

// probeProtocol is what the sniffer would find in such a connection, for the rules by protocol (the
// DNS hijack, Block QUIC): there is no traffic to read, so what is usual for the port and network.
// A name is found only in TLS, HTTP or QUIC. Empty when nothing is usual.
func probeProtocol(target routeTarget) string {
	switch {
	case target.port == 53:
		return C.ProtocolDNS
	case target.network == N.NetworkUDP:
		// to another port it is a game or a call far more often, which no rule for QUIC stops
		if target.port == 443 {
			return C.ProtocolQUIC
		}
	case target.port == 80:
		return C.ProtocolHTTP
	case target.domain != "" || target.port == 443:
		return C.ProtocolTLS
	}
	return ""
}

// probeProcess is the program a tested connection comes from, as the router would find it for a
// real one, so the rules by app match: process (a name, a path or an Android package name) as both
// its path, which process_name matches by its last element and process_path whole, and its
// package. No user, so no user rule matches. Nil for none: the router then finds no program, as
// for a connection with no local source.
func probeProcess(process string) *adapter.ConnectionOwner {
	process = strings.TrimSpace(process)
	if process == "" {
		return nil
	}
	return &adapter.ConnectionOwner{
		UserId:       -1,
		ProcessPaths: []string{process},
		PackageNames: []string{process},
	}
}

// probeInbound is the inbound a program's connection comes in on: the TUN when there is one,
// else the local proxy.
func probeInbound(inbounds []adapter.Inbound) adapter.Inbound {
	var mixed adapter.Inbound
	for _, inbound := range inbounds {
		switch inbound.Type() {
		case C.TypeTun:
			return inbound
		case C.TypeMixed, C.TypeSOCKS, C.TypeHTTP:
			if mixed == nil {
				mixed = inbound
			}
		}
	}
	if mixed == nil && len(inbounds) > 0 {
		return inbounds[0]
	}
	return mixed
}

// TestRoute tells where a program's connection to the target would go, without opening it. For
// a domain it first asks DNS as the program would (a query the TUN hijacks), then routes the
// connection to the answer with the domain the sniffer would find. A request that names the address
// too asks no DNS: the program is taken to know it already.
func (h *HiddifyInstance) TestRoute(ctx context.Context, req *RouteTestRequest) *RouteTestResponse {
	response := &RouteTestResponse{RuleIndex: -1}
	target, err := parseRouteTarget(req)
	if err != nil {
		response.Error = err.Error()
		return response
	}
	response.Domain = target.domain
	box, boxCtx := h.running()
	if box == nil && req.GetConfigPath() != "" {
		h.testRouteOffline(ctx, req, target, response)
		return response
	}
	if box == nil {
		response.Error = "service not started"
		return response
	}
	prober, ok := box.Router().(adapter.RouteProber)
	if !ok {
		response.Error = "this core cannot test routes"
		return response
	}
	inbound := probeInbound(box.Inbound().Inbounds())
	metadata := adapter.InboundContext{Network: target.network, Protocol: probeProtocol(target), ProcessInfo: probeProcess(req.GetProcess())}
	if inbound != nil {
		metadata.Inbound = inbound.Tag()
		metadata.InboundType = inbound.Type()
		response.Inbound = inbound.Tag()
	}
	// the box's context has its services; the request's only bounds the time
	requestCtx := ctx
	ctx, cancel := context.WithTimeout(boxCtx, routeTestTimeout)
	defer cancel()
	defer context.AfterFunc(requestCtx, cancel)()
	ctx, trace := adapter.ContextWithDNSTrace(ctx)

	destination := M.SocksaddrFrom(target.address, target.port)
	if target.address.IsValid() {
		// tested as it is, beside a domain too
	} else if metadata.InboundType != C.TypeTun {
		// a program behind the local proxy sends the domain itself and asks no DNS; a resolve
		// rule of the route may still ask
		destination = M.Socksaddr{Fqdn: target.domain, Port: target.port}
	} else {
		addresses, dnsErr := h.probeDNS(ctx, metadata, target.domain)
		for _, address := range addresses {
			response.Addresses = append(response.Addresses, address.String())
		}
		if dnsErr != nil {
			response.DnsError = dnsErr.Error()
		}
		if len(addresses) > 0 {
			destination = M.SocksaddrFrom(addresses[0], target.port)
		} else {
			destination = M.Socksaddr{Fqdn: target.domain, Port: target.port}
		}
	}
	if target.domain != "" {
		// the sniffer finds the domain in the TLS or HTTP request
		metadata.Domain = target.domain
	}
	metadata.Destination = destination
	response.setRoute(prober.ProbeRoute(ctx, metadata), destination)
	for _, rule := range trace.Rules() {
		response.DnsRules = append(response.DnsRules, &RouteTestDnsRule{Index: int32(rule.Index), Rule: rule.Rule, Action: rule.Action})
	}
	for _, server := range trace.Servers() {
		response.DnsServers = append(response.DnsServers, &RouteTestDnsServer{Tag: server.Tag, Type: server.Type})
	}
	return response
}

// setRoute fills in what the route rules answered for a connection to destination.
func (response *RouteTestResponse) setRoute(probe adapter.RouteProbe, destination M.Socksaddr) {
	response.Destination = destination.String()
	response.RuleIndex = int32(probe.RuleIndex)
	if probe.Rule != nil {
		response.Rule = probe.Rule.String()
		response.Action = probe.Rule.Action().String()
	}
	response.Outbound = probe.Outbound
	response.Chain = probe.Chain
	if probe.Err != nil {
		response.Error = probe.Err.Error()
	}
}

// probeDNS asks the DNS router for the domain's A and AAAA records as a program's query that the
// TUN hijacks would: through the DNS rules, fake IP allowed.
func (h *HiddifyInstance) probeDNS(ctx context.Context, inbound adapter.InboundContext, domain string) ([]netip.Addr, error) {
	dnsRouter := service.FromContext[adapter.DNSRouter](ctx)
	if dnsRouter == nil {
		return nil, E.New("no DNS router")
	}
	metadata := adapter.InboundContext{
		Inbound:     inbound.Inbound,
		InboundType: inbound.InboundType,
		ProcessInfo: inbound.ProcessInfo, // the program asks itself, as Chrome and Firefox do
		Network:     N.NetworkUDP,
		Destination: M.Socksaddr{Addr: netip.AddrFrom4([4]byte{172, 19, 0, 2}), Port: 53},
		Protocol:    C.ProtocolDNS,
	}
	var (
		addresses []netip.Addr
		errs      []error
	)
	for _, queryType := range []uint16{mDNS.TypeA, mDNS.TypeAAAA} {
		message := new(mDNS.Msg)
		message.SetQuestion(mDNS.Fqdn(domain), queryType)
		queryMetadata := metadata
		response, err := dnsRouter.Exchange(adapter.WithContext(ctx, &queryMetadata), message, adapter.DNSQueryOptions{})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if response.Rcode != mDNS.RcodeSuccess {
			errs = append(errs, sbdns.RcodeError(response.Rcode))
			continue
		}
		addresses = append(addresses, sbdns.MessageToAddresses(response)...)
	}
	if len(addresses) > 0 {
		return addresses, nil
	}
	if len(errs) > 0 {
		return nil, E.Errors(errs...)
	}
	return nil, E.New("no address for ", domain)
}
