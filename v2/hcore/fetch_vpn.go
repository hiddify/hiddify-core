package hcore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/miekg/dns"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// vpnDNSServer is where the "vpn" way looks names up: the TUN's DNS server, so the query goes into
// the VPN and the connection answers it. Swapped by tests.
var vpnDNSServer = func() string {
	return net.JoinHostPort(config.TunDNSAddress().String(), "53")
}

// vpnTransport makes the transport of the "vpn" way, for when the running connection is a VPN of
// this device (FetchUrlRequest.vpn): the direct way's, on a connection through the VPN, which needs
// no local port.
//
//   - When the engine runs in this process (Android, whose VPN leaves the app out), the connection is
//     dialed through the engine's default outbound, the name sent with it.
//   - Else the app is inside the VPN, which carries the connection; only the name is looked up
//     differently: by a DNS query sent into the VPN, not by the device's own DNS, which may not
//     answer while the VPN is up (hiddify-app#2905).
var vpnTransport = func() (http.RoundTripper, error) {
	transport, _ := fetchURLTransport.(chromeTransport)
	if engine := static.Box(); engine != nil {
		out := engine.Outbound().Default()
		if out == nil {
			return nil, errors.New("vpn: the connection has no default outbound")
		}
		transport.dial = func(ctx context.Context, address string) (net.Conn, error) {
			return out.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(address))
		}
		return transport, nil
	}
	dialer := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	server := vpnDNSServer()
	transport.dial = func(ctx context.Context, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := lookupThroughVPN(ctx, server, host)
		if err != nil {
			return nil, err
		}
		var errs []error
		for _, addr := range addresses {
			conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(addr.String(), port))
			if err == nil {
				return conn, nil
			}
			errs = append(errs, err)
			if ctx.Err() != nil {
				break
			}
		}
		return nil, errors.Join(errs...)
	}
	return transport, nil
}

// lookupThroughVPN looks host up at server (the VPN's DNS): its IPv4 addresses, else its IPv6 ones.
// An IP is its own address.
func lookupThroughVPN(ctx context.Context, server string, host string) ([]netip.Addr, error) {
	if addr, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{addr}, nil
	}
	client := &dns.Client{Net: "udp", Timeout: 5 * time.Second}
	var errs []error
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
		query := new(dns.Msg)
		query.SetQuestion(dns.Fqdn(host), qtype)
		answer, _, err := client.ExchangeContext(ctx, query, server)
		if err != nil {
			errs = append(errs, err)
			if ctx.Err() != nil {
				break
			}
			continue
		}
		if answer.Rcode != dns.RcodeSuccess {
			errs = append(errs, fmt.Errorf("%s: %s", dns.TypeToString[qtype], dns.RcodeToString[answer.Rcode]))
			continue
		}
		var addresses []netip.Addr
		for _, record := range answer.Answer {
			switch r := record.(type) {
			case *dns.A:
				if addr, ok := netip.AddrFromSlice(r.A.To4()); ok {
					addresses = append(addresses, addr)
				}
			case *dns.AAAA:
				if addr, ok := netip.AddrFromSlice(r.AAAA); ok {
					addresses = append(addresses, addr)
				}
			}
		}
		if len(addresses) > 0 {
			return addresses, nil
		}
	}
	if len(errs) == 0 {
		errs = append(errs, errors.New("no address"))
	}
	// a *net.DNSError, so the failure is told as the name not found
	return nil, &net.DNSError{Err: "through the VPN: " + errors.Join(errs...).Error(), Name: host, IsNotFound: true}
}
