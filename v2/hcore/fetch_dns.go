package hcore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/miekg/dns"
	C "github.com/sagernet/sing-box/constant"
)

// A network that blocks a subscription's server often does it in its own DNS, which answers that
// the name does not exist, or gives the address of its own page (injectedRanges). So the download's own
// ways (direct, fragment) ask an encrypted DNS when the device's finds no address (hiddify-app#3226).

const (
	// fetchDNSTimeout bounds the fallback as a whole: the download still needs its time.
	fetchDNSTimeout = 6 * time.Second
	// fetchDNSNextAfter is how long a server is waited for before the next one is asked as well: a
	// blocked one mostly never answers.
	fetchDNSNextAfter = 1500 * time.Millisecond
)

// fetchDNSServer is a DNS over HTTPS server, reached by its IP: no name to look up first.
type fetchDNSServer struct{ name, url string }

// publicFetchDNSServers are asked in this order. AliDNS is the one that answers in China, where the
// others may be blocked; it comes last, its answers are filtered.
var publicFetchDNSServers = []fetchDNSServer{
	{"Cloudflare", "https://1.1.1.1/dns-query"},
	{"Google", "https://8.8.8.8/dns-query"},
	{"AliDNS", "https://223.5.5.5/dns-query"},
}

// fetchDNSTransport reaches the fallback servers. Swapped by tests.
var fetchDNSTransport http.RoundTripper = chromeTransport{}

// fetchDNSServers are the servers to ask for the names the device's DNS does not find: the user's
// direct DNS first when it is one that can be asked here, then the public ones. None when the
// user chose the device's DNS ("local"): no other is to see the names then. Swapped by tests.
var fetchDNSServers = func() []fetchDNSServer {
	options := static.HiddifyOptions.Load()
	if options == nil {
		return publicFetchDNSServers
	}
	return fetchDNSServersFor(options)
}

func fetchDNSServersFor(options *config.HiddifyOptions) []fetchDNSServer {
	direct := strings.TrimSpace(options.DirectDnsAddress)
	if direct == C.DNSTypeLocal {
		return nil
	}
	var servers []fetchDNSServer
	if u, err := url.Parse(direct); err == nil && u.Scheme == "https" {
		if _, err := netip.ParseAddr(u.Hostname()); err == nil {
			u.Fragment = "" // sing-box options, not the server's
			if u.Path == "" {
				u.Path = "/dns-query"
			}
			servers = append(servers, fetchDNSServer{"direct DNS", u.String()})
		}
	}
	for _, server := range publicFetchDNSServers {
		if len(servers) == 0 || servers[0].url != server.url {
			servers = append(servers, server)
		}
	}
	return servers
}

// isPublicName tells whether a public DNS could know host: not an IP, nor a name of the local network.
func isPublicName(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return false
	}
	for _, suffix := range []string{".local", ".lan", ".internal", ".home.arpa", ".localhost"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

// fetchResolver is the device's DNS. Swapped by tests.
var fetchResolver = net.DefaultResolver

// errInjectedAddress is the dial to an address that a filter gave for the name.
var errInjectedAddress = errors.New("the DNS answered with a filter's address")

// isInjected tells whether addr is one a filter answers with for a blocked name.
func isInjected(addr netip.Addr) bool {
	addr = addr.Unmap()
	return slices.ContainsFunc(injectedRanges, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
}

// dialDirect connects to address as any program of the device would; only when the device's DNS has
// no address for its name, or a filter's alone, are the fallback servers asked.
func dialDirect(ctx context.Context, address string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Resolver: fetchResolver}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	first := dialer
	if isPublicName(host) {
		first.Control = func(_, address string, _ syscall.RawConn) error { // before it connects
			if to, err := netip.ParseAddrPort(address); err == nil && isInjected(to.Addr()) {
				return errInjectedAddress
			}
			return nil
		}
	}
	conn, err := first.DialContext(ctx, "tcp", address)
	var dnsErr *net.DNSError
	injected := errors.Is(err, errInjectedAddress)
	if err == nil || !injected && !errors.As(err, &dnsErr) {
		return conn, err
	}
	addresses, err := lookupFallback(ctx, host, err)
	if err != nil {
		if injected { // nobody knows better: it may be a network that uses these addresses itself
			return dialer.DialContext(ctx, "tcp", address)
		}
		return nil, err
	}
	return dialEach(ctx, addresses, port, func(ctx context.Context, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp", address)
	})
}

// dialEach connects to the first of addresses that answers.
func dialEach(ctx context.Context, addresses []netip.Addr, port string, dial func(ctx context.Context, address string) (net.Conn, error)) (net.Conn, error) {
	var errs []error
	for _, addr := range addresses {
		conn, err := dial(ctx, net.JoinHostPort(addr.Unmap().String(), port))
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

// lookupForFetch looks host up as dialDirect does.
func lookupForFetch(ctx context.Context, host string) ([]netip.Addr, error) {
	addresses, err := fetchResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return lookupFallback(ctx, host, err)
	}
	if isPublicName(host) && !slices.ContainsFunc(addresses, func(addr netip.Addr) bool { return !isInjected(addr) }) {
		if others, err := lookupFallback(ctx, host, errInjectedAddress); err == nil {
			return others, nil
		}
	}
	return addresses, nil
}

// lookupFallback asks the fallback servers for host, which the device's DNS failed to find with
// systemErr. Each next server is asked once the one before failed or is slow. The first that
// answers settles it, also when it says the name does not exist: the answer is encrypted, so no
// network made it up. When none has an address, the error is still a *net.DNSError and tells what
// every server said.
func lookupFallback(ctx context.Context, host string, systemErr error) ([]netip.Addr, error) {
	servers := fetchDNSServers()
	if len(servers) == 0 || !isPublicName(host) || ctx.Err() != nil {
		return nil, systemErr
	}
	ctx, cancel := context.WithTimeout(ctx, fetchDNSTimeout)
	defer cancel()

	type result struct {
		server    fetchDNSServer
		addresses []netip.Addr
		err       error
	}
	results := make(chan result, len(servers))
	asked, answered := 0, 0
	ask := func() {
		server := servers[asked]
		asked++
		go func() {
			addresses, err := lookupDoH(ctx, server.url, host)
			results <- result{server, addresses, err}
		}()
	}
	ask()
	next := time.NewTicker(fetchDNSNextAfter)
	defer next.Stop()
	var failures []string
	for answered < asked {
		select {
		case <-next.C:
			if asked < len(servers) {
				ask()
			}
		case r := <-results:
			answered++
			if r.err == nil {
				// not the name: it may be an encrypted link's
				Log(LogLevel_INFO, LogType_CORE, "download: the device's DNS did not find the server, ", r.server.name, " did")
				return r.addresses, nil
			}
			failures = append(failures, r.server.name+": "+r.err.Error())
			if errors.Is(r.err, errNameNotFound) {
				asked = answered // settled
			} else if asked < len(servers) && ctx.Err() == nil {
				ask()
				next.Reset(fetchDNSNextAfter)
			}
		}
	}
	reason := systemErr.Error()
	var dnsErr *net.DNSError
	if errors.As(systemErr, &dnsErr) {
		reason = dnsErr.Err
	}
	return nil, &net.DNSError{
		Err:        reason + " (device's DNS); " + strings.Join(failures, "; "),
		Name:       host,
		IsNotFound: true,
	}
}

var errNameNotFound = errors.New("no such host")

// lookupDoH asks the DNS over HTTPS server at link for host: its IPv4 addresses, else its IPv6 ones.
// An answer with no public address is refused, as a filter's.
func lookupDoH(ctx context.Context, link string, host string) ([]netip.Addr, error) {
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
		addresses, err := exchangeDoH(ctx, link, host, qtype)
		if err != nil {
			return nil, err
		}
		if len(addresses) > 0 {
			return addresses, checkAddresses(addresses)
		}
	}
	return nil, errNameNotFound
}

func exchangeDoH(ctx context.Context, link string, host string, qtype uint16) ([]netip.Addr, error) {
	query := new(dns.Msg)
	query.SetQuestion(dns.Fqdn(host), qtype)
	query.Id = 0 // RFC 8484
	packed, err := query.Pack()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, link, bytes.NewReader(packed))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/dns-message")
	request.Header.Set("Accept", "application/dns-message")
	response, err := fetchDNSTransport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, dns.MaxMsgSize))
	if err != nil {
		return nil, err
	}
	answer := new(dns.Msg)
	if err := answer.Unpack(body); err != nil {
		return nil, err
	}
	switch answer.Rcode {
	case dns.RcodeSuccess:
	case dns.RcodeNameError:
		return nil, errNameNotFound
	default:
		return nil, errors.New(dns.RcodeToString[answer.Rcode])
	}
	return answerAddresses(answer), nil
}

// answerAddresses are the addresses of the A and AAAA records of answer.
func answerAddresses(answer *dns.Msg) []netip.Addr {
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
	return addresses
}
