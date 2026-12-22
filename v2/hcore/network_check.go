package hcore

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/quic-go/quic-go"
	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/dns/dnsmessage"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/hiddify/redact"
)

// networkCheckTargetTimeout bounds each server a check tries; the checks run side by side, so the
// whole run ends within about this long.
const networkCheckTargetTimeout = 6 * time.Second

// NetworkCheck tests what the network lets through, from the device and without any proxy, and
// suggests the kind of protocol that can get out. The whole report is sent at the start and again
// after each check answers.
func (s *CoreService) NetworkCheck(_ *hcommon.Empty, stream grpc.ServerStreamingServer[NetworkCheckReport]) error {
	return runNetworkChecks(stream.Context(), defaultNetworkProbes(), stream.Send)
}

// networkProbe is one check: the servers it tries, side by side, and how it tries one. try returns
// nil when the server answered as it should, a *wrongAnswer when it answered in a wrong way.
type networkProbe struct {
	id      NetworkCheckId
	targets []string
	try     func(ctx context.Context, target string) error
}

// wrongAnswer is a server that answered, but not as it should: a login page, an injected DNS
// answer, a certificate that is not the site's. Something on the way answered for it.
type wrongAnswer struct{ detail string }

func (e *wrongAnswer) Error() string { return e.detail }

func wrongf(format string, args ...any) error { return &wrongAnswer{fmt.Sprintf(format, args...)} }

func defaultNetworkProbes() []networkProbe {
	return []networkProbe{
		{
			id:      NetworkCheckId_NETWORK_CHECK_HTTP,
			targets: []string{"http://cp.cloudflare.com/generate_204", "http://connectivitycheck.gstatic.com/generate_204"},
			try:     tryHTTP204,
		},
		{
			// a random name under sslip.io, which answers with the address in the name: no cache
			// has it, so the device's resolver has to reach sslip.io's own servers, as a DNS
			// tunnel's queries reach the tunnel's server
			id:      NetworkCheckId_NETWORK_CHECK_SYSTEM_DNS,
			targets: []string{"www.google.com", randomLabel() + "-8-8-4-4.sslip.io"},
			try:     trySystemDNS,
		},
		{
			id:      NetworkCheckId_NETWORK_CHECK_UDP_DNS,
			targets: []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"},
			try: func(ctx context.Context, target string) error {
				return tryUDPDNS(ctx, net.JoinHostPort(target, "53"), "www.google.com")
			},
		},
		{
			id:      NetworkCheckId_NETWORK_CHECK_TLS,
			targets: []string{"www.google.com", "www.cloudflare.com", "www.microsoft.com"},
			try: func(ctx context.Context, target string) error {
				return tryTLS(ctx, target, net.JoinHostPort(target, "443"), nil)
			},
		},
		{
			id:      NetworkCheckId_NETWORK_CHECK_QUIC,
			targets: []string{"www.google.com", "cloudflare.com"},
			try: func(ctx context.Context, target string) error {
				return tryQUIC(ctx, target, net.JoinHostPort(target, "443"), nil)
			},
		},
		{
			id:      NetworkCheckId_NETWORK_CHECK_IPV6,
			targets: []string{"2606:4700:4700::1111", "2001:4860:4860::8888"},
			try: func(ctx context.Context, target string) error {
				return tryTCP(ctx, net.JoinHostPort(target, "443"))
			},
		},
	}
}

// runNetworkChecks runs every probe and all its targets side by side.
func runNetworkChecks(ctx context.Context, probes []networkProbe, send func(*NetworkCheckReport) error) error {
	report := &NetworkCheckReport{}
	for _, probe := range probes {
		result := &NetworkCheckResult{Id: probe.id, Status: NetworkCheckStatus_NETWORK_CHECK_STATUS_CHECKING}
		for _, target := range probe.targets {
			result.Targets = append(result.Targets, &NetworkCheckTarget{Name: target, Status: NetworkCheckStatus_NETWORK_CHECK_STATUS_CHECKING})
		}
		report.Results = append(report.Results, result)
	}
	report.Done = len(probes) == 0
	if report.Done {
		report.Suggestion = networkSuggestion(report.Results)
	}
	if err := send(proto.Clone(report).(*NetworkCheckReport)); err != nil || report.Done {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type answer struct {
		probe, target int
		err           error
		took          time.Duration
	}
	total := 0
	answers := make(chan answer)
	for i, probe := range probes {
		for j, target := range probe.targets {
			total++
			go func() {
				tryCtx, tryCancel := context.WithTimeout(ctx, networkCheckTargetTimeout)
				defer tryCancel()
				start := time.Now()
				err := probe.try(tryCtx, target)
				select {
				case answers <- answer{i, j, err, time.Since(start)}:
				case <-ctx.Done():
				}
			}()
		}
	}
	for ; total > 0; total-- {
		var a answer
		select {
		case a = <-answers:
		case <-ctx.Done():
			return ctx.Err()
		}
		result := report.Results[a.probe]
		target := result.Targets[a.target]
		target.DurationMs = a.took.Milliseconds()
		target.Status, target.Detail = targetStatus(a.err)
		result.Status = combinedStatus(result.Targets)
		report.Done = total == 1
		if report.Done {
			report.Suggestion = networkSuggestion(report.Results)
		}
		if err := send(proto.Clone(report).(*NetworkCheckReport)); err != nil {
			return err
		}
	}
	return nil
}

func targetStatus(err error) (NetworkCheckStatus, string) {
	var wrong *wrongAnswer
	switch {
	case err == nil:
		return NetworkCheckStatus_NETWORK_CHECK_STATUS_OK, ""
	case errors.As(err, &wrong):
		return NetworkCheckStatus_NETWORK_CHECK_STATUS_PARTIAL, redact.String(err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return NetworkCheckStatus_NETWORK_CHECK_STATUS_FAILED, "no answer in time"
	}
	return NetworkCheckStatus_NETWORK_CHECK_STATUS_FAILED, redact.String(err.Error())
}

// combinedStatus is OK when every target answered as it should, FAILED when none answered, and
// PARTIAL between; CHECKING while one is still to answer.
func combinedStatus(targets []*NetworkCheckTarget) NetworkCheckStatus {
	ok, failed := 0, 0
	for _, target := range targets {
		switch target.Status {
		case NetworkCheckStatus_NETWORK_CHECK_STATUS_CHECKING:
			return NetworkCheckStatus_NETWORK_CHECK_STATUS_CHECKING
		case NetworkCheckStatus_NETWORK_CHECK_STATUS_OK:
			ok++
		case NetworkCheckStatus_NETWORK_CHECK_STATUS_FAILED:
			failed++
		}
	}
	switch {
	case ok == len(targets):
		return NetworkCheckStatus_NETWORK_CHECK_STATUS_OK
	case failed == len(targets):
		return NetworkCheckStatus_NETWORK_CHECK_STATUS_FAILED
	}
	return NetworkCheckStatus_NETWORK_CHECK_STATUS_PARTIAL
}

// networkSuggestion picks, from the finished checks, the kind of protocol most likely to get out:
// TLS first (most proxies), then what is left when TLS is blocked.
func networkSuggestion(results []*NetworkCheckResult) NetworkSuggestion {
	byID := map[NetworkCheckId]*NetworkCheckResult{}
	for _, result := range results {
		byID[result.Id] = result
	}
	anyOK := func(id NetworkCheckId) bool {
		result := byID[id]
		if result == nil {
			return false
		}
		for _, target := range result.Targets {
			if target.Status == NetworkCheckStatus_NETWORK_CHECK_STATUS_OK {
				return true
			}
		}
		return false
	}
	is := func(id NetworkCheckId, status NetworkCheckStatus) bool {
		return byID[id] != nil && byID[id].Status == status
	}
	switch {
	case is(NetworkCheckId_NETWORK_CHECK_TLS, NetworkCheckStatus_NETWORK_CHECK_STATUS_OK):
		return NetworkSuggestion_NETWORK_SUGGESTION_OPEN
	case anyOK(NetworkCheckId_NETWORK_CHECK_TLS):
		return NetworkSuggestion_NETWORK_SUGGESTION_TLS
	// plain HTTP gets an answer, but not the server's, and no TLS site answers: a login page
	case is(NetworkCheckId_NETWORK_CHECK_HTTP, NetworkCheckStatus_NETWORK_CHECK_STATUS_PARTIAL) && !anyOK(NetworkCheckId_NETWORK_CHECK_HTTP):
		return NetworkSuggestion_NETWORK_SUGGESTION_CAPTIVE
	case anyOK(NetworkCheckId_NETWORK_CHECK_QUIC):
		return NetworkSuggestion_NETWORK_SUGGESTION_UDP
	case anyOK(NetworkCheckId_NETWORK_CHECK_HTTP):
		return NetworkSuggestion_NETWORK_SUGGESTION_PLAIN
	case anyOK(NetworkCheckId_NETWORK_CHECK_SYSTEM_DNS) || anyOK(NetworkCheckId_NETWORK_CHECK_UDP_DNS):
		return NetworkSuggestion_NETWORK_SUGGESTION_DNS_TUNNEL
	}
	return NetworkSuggestion_NETWORK_SUGGESTION_OFFLINE
}

func randomLabel() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "hc" + hex.EncodeToString(b)
}

// tryHTTP204 asks link for a 204, the answer of connectivity check servers.
func tryHTTP204(ctx context.Context, link string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0")
	response, err := (&http.Client{
		Transport:     chromeTransport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}).Do(request)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusNoContent {
		if location := response.Header.Get("Location"); location != "" {
			return wrongf("answered %d, to %s", response.StatusCode, location)
		}
		return wrongf("answered %d instead of 204", response.StatusCode)
	}
	return nil
}

// injectedRanges are answers a filter injects for a blocked name instead of its address.
var injectedRanges = []netip.Prefix{
	netip.MustParsePrefix("10.10.34.0/24"),
	netip.MustParsePrefix("2001:4188:2:600:10:10:34:0/120"),
}

// checkAddresses is nil when an address is a public one, a *wrongAnswer when every one is
// injected, private or unspecified.
func checkAddresses(addresses []netip.Addr) error {
	if len(addresses) == 0 {
		return wrongf("no address in the answer")
	}
	for _, address := range addresses {
		address = address.Unmap()
		bad := address.IsPrivate() || address.IsUnspecified() || address.IsLoopback() || address.IsLinkLocalUnicast()
		for _, prefix := range injectedRanges {
			bad = bad || prefix.Contains(address)
		}
		if !bad {
			return nil
		}
	}
	return wrongf("answered %s, not the name's address", addresses[0])
}

func trySystemDNS(ctx context.Context, name string) error {
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", name)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			return errors.New(dnsErr.Err)
		}
		return err
	}
	return checkAddresses(addresses)
}

// tryUDPDNS asks server for the A records of name in one UDP packet, and reads the first answer:
// an injected one comes before the real one.
func tryUDPDNS(ctx context.Context, server, name string) error {
	question, err := dnsmessage.NewName(name + ".")
	if err != nil {
		return err
	}
	var idBytes [2]byte
	_, _ = rand.Read(idBytes[:])
	id := uint16(idBytes[0])<<8 | uint16(idBytes[1])
	query, err := (&dnsmessage.Message{
		Header:    dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: question, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
	}).Pack()
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", server)
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if _, err := conn.Write(query); err != nil {
		return err
	}
	buffer := make([]byte, 1500)
	for {
		n, err := conn.Read(buffer)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		var answer dnsmessage.Message
		if answer.Unpack(buffer[:n]) != nil || answer.ID != id || !answer.Response {
			continue // not the answer to this query
		}
		if answer.RCode != dnsmessage.RCodeSuccess {
			return wrongf("answered %s", strings.TrimPrefix(answer.RCode.String(), "RCode"))
		}
		var addresses []netip.Addr
		for _, record := range answer.Answers {
			if a, ok := record.Body.(*dnsmessage.AResource); ok {
				addresses = append(addresses, netip.AddrFrom4(a.A))
			}
		}
		return checkAddresses(addresses)
	}
}

// tryTLS makes a TLS handshake with the ClientHello of Chrome; roots nil is the system's with the
// bundled ones. A certificate that is not the site's is a wrong answer.
func tryTLS(ctx context.Context, serverName, address string, roots *x509.CertPool) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	if roots == nil {
		roots = systemAndBundledRoots()
	}
	tlsConn := utls.UClient(conn, &utls.Config{ServerName: serverName, RootCAs: roots}, utls.HelloChrome_Auto)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		if isCertificateError(err) {
			return wrongf("a certificate that is not the site's: %v", err)
		}
		return handshakeFailure(err)
	}
	return nil
}

func handshakeFailure(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("the connection was cut during the handshake")
	}
	return err
}

// tryQUIC makes a QUIC handshake for HTTP/3.
func tryQUIC(ctx context.Context, serverName, address string, roots *x509.CertPool) error {
	if roots == nil {
		roots = systemAndBundledRoots()
	}
	conn, err := quic.DialAddr(ctx, address, &tls.Config{ServerName: serverName, RootCAs: roots, NextProtos: []string{"h3"}}, &quic.Config{HandshakeIdleTimeout: networkCheckTargetTimeout})
	if err != nil {
		if isCertificateError(err) {
			return wrongf("a certificate that is not the site's: %v", err)
		}
		return err
	}
	_ = conn.CloseWithError(0, "")
	return nil
}

func tryTCP(ctx context.Context, address string) error {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	return conn.Close()
}
