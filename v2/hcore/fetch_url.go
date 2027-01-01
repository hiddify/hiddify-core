package hcore

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	utls "github.com/refraction-networking/utls"
	"github.com/sagernet/sing-box/hiddify/redact"
	"golang.org/x/crypto/x509roots/fallback/bundle"
	"golang.org/x/net/http/httpguts"
	"golang.org/x/net/http2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	fetchURLTimeout = 30 * time.Second
	fetchURLBodyMax = 16 << 20
)

// FetchUrl downloads a URL with the TLS handshake of Chrome, which the app tries before its own
// download: some networks reset TLS clients they do not take for a browser, Dart's among them. A
// failed download is a response that says why, for the app to tell the user what to try. When
// the direct download gets no answer, the other ways of fetchWays are tried.
// A subscription that came with few proxies or none is asked for as other_user_agents too.
func (s *CoreService) FetchUrl(ctx context.Context, req *FetchUrlRequest) (*FetchUrlResponse, error) {
	timeout := fetchURLTimeout
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(withTrustedKey(ctx, req.TrustedKey), timeout)
	defer cancel()

	target, err := subscriptionTarget(req.Url)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	request, err := newFetchURLRequest(ctx, target, req.UserAgent, req.Headers)
	if err != nil {
		if target != req.Url { // never tell the link of an encrypted one
			return nil, status.Error(codes.InvalidArgument, "the encrypted subscription link is not valid")
		}
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	encrypted := target != req.Url
	connection := connectionRoute{proxy: req.Proxy, vpn: req.Vpn}
	started := time.Now()
	response, err := runFetchWays(ctx, request, encrypted, req.GithubProxy, connection, true, fetchURLWith)
	if err != nil || isGithubURL(request.URL) { // GitHub gives every client the same file
		return response, err
	}
	return fetchAsOtherAgents(ctx, response, time.Since(started), req.OtherUserAgents, func(ctx context.Context, agent string) (*FetchUrlResponse, error) {
		request, err := newFetchURLRequest(ctx, target, agent, req.Headers)
		if err != nil {
			return nil, err
		}
		return runFetchWays(ctx, request, encrypted, req.GithubProxy, connection, true, fetchURLWith)
	}), nil
}

// newFetchURLRequest is the GET of target with the user agent and the headers the app gave.
func newFetchURLRequest(ctx context.Context, target string, userAgent string, headers []*HttpHeader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if request.URL.Scheme != "http" && request.URL.Scheme != "https" {
		return nil, status.Errorf(codes.InvalidArgument, "unsupported scheme %q", request.URL.Scheme)
	}
	if userAgent != "" {
		request.Header.Set("User-Agent", userAgent)
	}
	request.Header.Set("Accept", "*/*")
	request.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for _, header := range headers {
		if !httpguts.ValidHeaderFieldName(header.Name) || !httpguts.ValidHeaderFieldValue(header.Value) {
			return nil, status.Errorf(codes.InvalidArgument, "invalid header %q", header.Name)
		}
		request.Header.Set(header.Name, header.Value)
	}
	return request, nil
}

// fetchURLWith sends request through transport and reads the answer.
func fetchURLWith(ctx context.Context, request *http.Request, transport http.RoundTripper) (*FetchUrlResponse, error) {
	client := &http.Client{Transport: transport}
	response, err := client.Do(request)
	if err != nil {
		return fetchURLFailure(ctx, err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, fetchURLBodyMax+1))
	if err != nil {
		return fetchURLFailure(ctx, err)
	}
	if len(body) > fetchURLBodyMax {
		return &FetchUrlResponse{
			Error:       FetchUrlError_FETCH_URL_ERROR_TOO_LARGE,
			ErrorDetail: fmt.Sprintf("body over %d bytes", fetchURLBodyMax),
		}, nil
	}

	result := &FetchUrlResponse{StatusCode: int32(response.StatusCode), Body: body}
	for name, values := range response.Header {
		for _, value := range values {
			result.Headers = append(result.Headers, &HttpHeader{Name: strings.ToLower(name), Value: value})
		}
	}
	return result, nil
}

// fetchURLTransport is the direct way's: on a connection of dialDirect.
var fetchURLTransport http.RoundTripper = chromeTransport{dial: dialDirect}

// chromeTransport sends each request on a connection of its own: https with the ClientHello of
// Chrome, then HTTP/2 or HTTP/1.1 as the server picks by ALPN, the way Chrome would.
type chromeTransport struct {
	// nil for the system's roots with the bundled ones
	rootCAs *x509.CertPool
	// how to reach the server; nil dials it directly
	dial func(ctx context.Context, address string) (net.Conn, error)
}

var (
	trustedRootsOnce sync.Once
	trustedRoots     *x509.CertPool
)

// systemAndBundledRoots is the roots of the system with those of Mozilla's list that ship in the
// app: an old system lacks the root a site's certificate chains to now (Android 7.0 has no ISRG
// Root X1, which Let's Encrypt signs with), and its own list is never updated.
func systemAndBundledRoots() *x509.CertPool {
	trustedRootsOnce.Do(func() {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		for root := range bundle.Roots() {
			cert, err := x509.ParseCertificate(root.Certificate)
			if err != nil {
				continue
			}
			if root.Constraint == nil {
				pool.AddCert(cert)
			} else {
				pool.AddCertWithConstraint(cert, root.Constraint)
			}
		}
		trustedRoots = pool
	})
	return trustedRoots
}

func (t chromeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	ctx := request.Context()
	// a name in another script is looked up, and its certificate issued, in its ASCII form
	// (xn--...): net/http writes the Host header that way, the dial and the SNI are ours. An ASCII
	// name, an IP among them, is left as it is
	host, err := httpguts.PunycodeHostPort(request.URL.Hostname())
	if err != nil {
		return nil, err
	}
	port := request.URL.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[request.URL.Scheme]
	}

	dial := t.dial
	if dial == nil {
		dialer := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		dial = func(ctx context.Context, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", address)
		}
	}
	rawConn, err := dial(ctx, net.JoinHostPort(host, port))
	if err != nil {
		return nil, err
	}
	// Cancellation must not read conn while the handshake replaces it with the TLS wrapper.
	stop := context.AfterFunc(ctx, func() { rawConn.Close() })
	conn := rawConn
	fail := func(err error) (*http.Response, error) {
		stop()
		conn.Close()
		return nil, err
	}

	if request.URL.Scheme == "https" {
		roots := t.rootCAs
		if roots == nil {
			roots = systemAndBundledRoots()
		}
		tlsConfig := &utls.Config{ServerName: host, RootCAs: roots}
		trustKey(ctx, tlsConfig)
		tlsConn := utls.UClient(conn, tlsConfig, utls.HelloChrome_Auto)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fail(&tlsHandshakeError{err})
		}
		conn = tlsConn
		if tlsConn.ConnectionState().NegotiatedProtocol == http2.NextProtoTLS {
			clientConn, err := (&http2.Transport{}).NewClientConn(conn)
			if err != nil {
				return fail(err)
			}
			response, err := clientConn.RoundTrip(request)
			if err != nil {
				clientConn.Close()
				return fail(err)
			}
			response.Body = &closeWithBody{ReadCloser: response.Body, close: func() { stop(); clientConn.Close(); conn.Close() }}
			return response, nil
		}
	}

	// HTTP/1.1: one request, then the connection closes; gzip is asked for and undone here, as
	// http.Transport would
	request = request.Clone(ctx)
	request.Close = true
	request.Header.Set("Accept-Encoding", "gzip")
	if err := request.Write(conn); err != nil {
		return fail(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), request)
	if err != nil {
		return fail(err)
	}
	closeConn := func() { stop(); conn.Close() }
	if strings.EqualFold(response.Header.Get("Content-Encoding"), "gzip") && request.Method != http.MethodHead {
		compressed := response.Body
		reader, err := gzip.NewReader(compressed)
		if err != nil && !errors.Is(err, io.EOF) {
			compressed.Close()
			return fail(err)
		}
		// an empty body has no gzip header and is left as it is
		if reader != nil {
			response.Body = &closeWithBody{ReadCloser: reader, close: func() { compressed.Close(); closeConn() }}
			response.Header.Del("Content-Encoding")
			response.Header.Del("Content-Length")
			response.ContentLength = -1
			response.Uncompressed = true
			return response, nil
		}
	}
	response.Body = &closeWithBody{ReadCloser: response.Body, close: closeConn}
	return response, nil
}

type tlsHandshakeError struct{ err error }

func (e *tlsHandshakeError) Error() string { return "tls handshake: " + e.err.Error() }
func (e *tlsHandshakeError) Unwrap() error { return e.err }

// fetchURLFailure is the response for a download that failed, or the gRPC error of one the app
// cancelled.
func fetchURLFailure(ctx context.Context, err error) (*FetchUrlResponse, error) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, status.Error(codes.Canceled, "cancelled")
	}
	// the URL is left out: it carries the user's token
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	response := &FetchUrlResponse{Error: classifyFetchURLError(ctx, err), ErrorDetail: redact.String(err.Error())}
	if response.Error == FetchUrlError_FETCH_URL_ERROR_CERTIFICATE {
		response.CertificateKey = selfSignedKey(err)
	}
	return response, nil
}

func classifyFetchURLError(ctx context.Context, err error) FetchUrlError {
	var dnsErr *net.DNSError
	var handshakeErr *tlsHandshakeError
	var netErr net.Error
	text := strings.ToLower(err.Error())
	switch {
	case errors.As(err, &dnsErr):
		return FetchUrlError_FETCH_URL_ERROR_DNS
	case isCertificateError(err):
		return FetchUrlError_FETCH_URL_ERROR_CERTIFICATE
	case errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) ||
		strings.Contains(text, "network is unreachable") || strings.Contains(text, "no route to host"):
		return FetchUrlError_FETCH_URL_ERROR_UNREACHABLE
	case errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(text, "refused"):
		return FetchUrlError_FETCH_URL_ERROR_REFUSED
	case errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		strings.Contains(text, "reset by peer") || strings.Contains(text, "forcibly closed") ||
		errors.As(err, &handshakeErr) && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)):
		return FetchUrlError_FETCH_URL_ERROR_RESET
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout():
		return FetchUrlError_FETCH_URL_ERROR_TIMEOUT
	case errors.As(err, &handshakeErr):
		return FetchUrlError_FETCH_URL_ERROR_TLS
	}
	return FetchUrlError_FETCH_URL_ERROR_OTHER
}

func isCertificateError(err error) bool {
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verification *utls.CertificateVerificationError
	return errors.As(err, &unknownAuthority) || errors.As(err, &hostname) || errors.As(err, &invalid) ||
		errors.As(err, &verification)
}

type closeWithBody struct {
	io.ReadCloser
	close func()
}

func (c *closeWithBody) Close() error {
	err := c.ReadCloser.Close()
	c.close()
	return err
}
