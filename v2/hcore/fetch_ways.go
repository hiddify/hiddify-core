package hcore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/hiddify/redact"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"golang.org/x/net/proxy"
)

// githubHosts are the hosts GitHub serves its files and API from; GitHub is blocked in some
// countries, so the app's own downloads from them may fall back to a mirror.
var githubHosts = map[string]bool{
	"github.com":                           true,
	"api.github.com":                       true,
	"raw.githubusercontent.com":            true,
	"gist.githubusercontent.com":           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
	"codeload.github.com":                  true,
}

func isGithubURL(u *url.URL) bool {
	return u != nil && githubHosts[strings.ToLower(u.Hostname())]
}

// jsdelivrBase serves the files of public GitHub repositories: <base><user>/<repo>@<ref>/<path>.
var jsdelivrBase = "https://cdn.jsdelivr.net/gh/"

// jsdelivrURL is the address of a GitHub file on jsDelivr, or "" for a GitHub URL that is not a
// file of a repository (the API, a release asset). It takes
//
//	https://raw.githubusercontent.com/<user>/<repo>/<ref>/<path>
//	https://raw.githubusercontent.com/<user>/<repo>/refs/heads|tags/<ref>/<path>
//	https://github.com/<user>/<repo>/raw|blob/<ref>/<path>
//
// A ref with a "/" in it cannot be told from the path and is taken as its first part.
func jsdelivrURL(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	var user, repo string
	var rest []string
	switch strings.ToLower(u.Hostname()) {
	case "raw.githubusercontent.com":
		if len(parts) < 4 {
			return ""
		}
		user, repo, rest = parts[0], parts[1], parts[2:]
	case "github.com":
		if len(parts) < 5 || (parts[2] != "raw" && parts[2] != "blob") {
			return ""
		}
		user, repo, rest = parts[0], parts[1], parts[3:]
	default:
		return ""
	}
	if len(rest) >= 3 && rest[0] == "refs" && (rest[1] == "heads" || rest[1] == "tags") {
		rest = rest[2:]
	}
	if len(rest) < 2 || user == "" || repo == "" || rest[0] == "" {
		return ""
	}
	return jsdelivrBase + user + "/" + repo + "@" + rest[0] + "/" + strings.Join(rest[1:], "/")
}

// githubProxyURL is rawURL behind a GitHub proxy of the common kind, which takes the whole GitHub
// URL after its own address (https://mirror.example/https://raw.githubusercontent.com/...); ""
// when proxy is empty, and an error when it is not such an address.
func githubProxyURL(proxy string, rawURL string) (string, error) {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return "", nil
	}
	u, err := url.Parse(proxy)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(proxy, "#") {
		// a bare "?" or "#" too: the GitHub URL put after it would be a query or a fragment
		return "", fmt.Errorf("github proxy: give an http(s) address such as https://mirror.example/, without a query or fragment")
	}
	if !strings.HasSuffix(proxy, "/") {
		proxy += "/"
	}
	return proxy + rawURL, nil
}

// githubFallbackNeeded tells whether a direct download from GitHub got no real answer: no answer
// at all, a refusal a filter or GitHub's rate limit gives, or a server error. Any other answer,
// a 404 among them, is GitHub's and a mirror would give the same.
func githubFallbackNeeded(response *FetchUrlResponse) bool {
	if response.Error != FetchUrlError_FETCH_URL_ERROR_NONE {
		return true
	}
	code := response.StatusCode
	return code == http.StatusForbidden || code == http.StatusTooManyRequests ||
		code == http.StatusUnavailableForLegalReasons || code >= 500
}

// fragmentTransport makes the transport the jsDelivr download goes through: the Chrome handshake
// on a direct connection whose TLS ClientHello is split into small records, as the direct-fragment
// outbound of a running config does. Swapped by tests.
var fragmentTransport = func() (http.RoundTripper, error) {
	tricks := config.TLSTricks{}
	if options := static.HiddifyOptions.Load(); options != nil {
		tricks = options.TLSTricks
	}
	if tricks.FragmentSize == "" {
		tricks.FragmentSize = "10-100"
	}
	if tricks.FragmentSleep == "" {
		tricks.FragmentSleep = "50-200"
	}
	// the dialer of a sing-box outbound, with nothing but the fragment set
	fragmentDialer, err := dialer.NewWithOptions(dialer.Options{
		Context: context.Background(),
		Options: option.DialerOptions{
			TLSFragment: tricks.TLSFragment(),
		},
	})
	if err != nil {
		return nil, err
	}
	return chromeTransport{dial: func(ctx context.Context, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		// the dialer takes addresses; the name is looked up the way a direct download does
		addresses, err := lookupForFetch(ctx, host)
		if err != nil {
			return nil, err
		}
		return dialEach(ctx, addresses, port, func(ctx context.Context, address string) (net.Conn, error) {
			return fragmentDialer.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(address))
		})
	}}, nil
}

// fragmentFallbackNeeded tells whether a direct download from a server other than GitHub got no
// answer of a kind a fragmented ClientHello can get past: a timeout, a reset, a failed handshake.
// A name not found, a refused port, no route, a bad certificate or any HTTP answer would be the
// same again.
func fragmentFallbackNeeded(response *FetchUrlResponse) bool {
	switch response.Error {
	case FetchUrlError_FETCH_URL_ERROR_TIMEOUT, FetchUrlError_FETCH_URL_ERROR_RESET,
		FetchUrlError_FETCH_URL_ERROR_TLS, FetchUrlError_FETCH_URL_ERROR_OTHER:
		return true
	}
	return false
}

// socksTransport makes the transport of the "proxy" way: the direct way's, on a connection
// through the running connection's local SOCKS5 port (FetchUrlRequest.proxy,
// socks5://user:password@host:port). The server's name goes to the port as it is, so the
// connection looks it up with its own DNS, not this device.
func socksTransport(proxyURL string) (http.RoundTripper, error) {
	u, err := url.Parse(strings.TrimSpace(proxyURL))
	if err != nil || u.Scheme != "socks5" || u.Hostname() == "" || u.Port() == "" {
		return nil, errors.New("proxy: give socks5://[user:password@]host:port")
	}
	var auth *proxy.Auth
	if u.User != nil {
		password, _ := u.User.Password()
		auth = &proxy.Auth{User: u.User.Username(), Password: password}
	}
	socks, err := proxy.SOCKS5("tcp", u.Host, auth, &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second})
	if err != nil {
		return nil, err
	}
	dialer, ok := socks.(proxy.ContextDialer)
	if !ok {
		return nil, errors.New("proxy: the SOCKS5 dialer cannot take a context")
	}
	// the direct way's transport, the same roots and handshake, dialed through the port
	transport, _ := fetchURLTransport.(chromeTransport)
	transport.dial = func(ctx context.Context, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp", address)
	}
	return transport, nil
}

// fetchWay is one way to download a URL.
type fetchWay struct {
	// "vpn", "proxy", "direct", "fragment", "jsdelivr" or "github-proxy"
	name string
	url  string
	// through fragmentTransport, not fetchURLTransport
	fragment bool
	// through socksTransport of this address, not fetchURLTransport
	proxy string
	// through vpnTransport, not fetchURLTransport
	vpn bool
	// with the headers the app gave; a mirror gets the user agent only, the others are for GitHub
	appHeaders bool
}

// connectionRoute is how the running connection is reached, as the app tells: its local SOCKS5 port
// (proxy, in proxy and system proxy mode), or through the VPN (vpn, in VPN mode, where no local
// port is open); neither when not connected.
type connectionRoute struct {
	proxy string
	vpn   bool
}

// fetchWays are the ways to download direct.URL, in order. While connected (connection), the URL
// is first downloaded through the connection, as the user's other apps would. Then it is downloaded directly. A URL on GitHub, which is often blocked, tries
// the file on jsDelivr with a fragmented ClientHello and then the user's GitHub proxy; any other
// https URL tries itself again with a fragmented ClientHello. An encrypted link (encrypted), or one
// with a query or user info (a token), is never sent to a mirror; the local port is no third
// party and gets them all. proxyErr tells a GitHub proxy that is not valid.
func fetchWays(direct *url.URL, encrypted bool, githubProxy string, connection connectionRoute) (ways []fetchWay, github bool, proxyErr error) {
	if connection.vpn {
		ways = append(ways, fetchWay{name: "vpn", url: direct.String(), vpn: true, appHeaders: true})
	} else if proxy := strings.TrimSpace(connection.proxy); proxy != "" {
		ways = append(ways, fetchWay{name: "proxy", url: direct.String(), proxy: proxy, appHeaders: true})
	}
	ways = append(ways, fetchWay{name: "direct", url: direct.String(), appHeaders: true})
	// a private file is not sent to a mirror either: its token rides in the query or the user info,
	// and a third party's GitHub proxy would see it (jsDelivr serves public files only anyway); it
	// tries GitHub again with the ClientHello fragmented, as any other URL
	if isGithubURL(direct) && !encrypted && direct.RawQuery == "" && direct.User == nil {
		if mirror := jsdelivrURL(direct); mirror != "" {
			ways = append(ways, fetchWay{name: "jsdelivr", url: mirror, fragment: true})
		}
		proxied, err := githubProxyURL(githubProxy, direct.String())
		if proxied != "" {
			ways = append(ways, fetchWay{name: "github-proxy", url: proxied})
		}
		return ways, true, err
	}
	if direct.Scheme == "https" {
		ways = append(ways, fetchWay{name: "fragment", url: direct.String(), fragment: true, appHeaders: true})
	}
	return ways, false, nil
}

// encryptedLinkDetail stands for the detail of a failed download of an encrypted link.
const encryptedLinkDetail = "(the link is encrypted: its server is not shown)"

// fetchAttempt downloads with one way: request through transport. It returns the answer, or an
// error only when the download cannot go on (the app cancelled it).
type fetchAttempt func(ctx context.Context, request *http.Request, transport http.RoundTripper) (*FetchUrlResponse, error)

// runFetchWays tries the ways of fetchWays until one gives a real answer. With split, each way gets
// a share of the time left before ctx ends (shareOfTimeLeft); without, each runs until attempt
// gives up. When none answers, the response is the direct one's, with every way's error in its
// detail.
func runFetchWays(ctx context.Context, direct *http.Request, encrypted bool, githubProxy string, connection connectionRoute, split bool, attempt fetchAttempt) (*FetchUrlResponse, error) {
	ways, github, proxyErr := fetchWays(direct.URL, encrypted, githubProxy, connection)
	needsAnother := fragmentFallbackNeeded
	if github {
		needsAnother = githubFallbackNeeded
	}

	var first *FetchUrlResponse
	var details []string
	for i, w := range ways {
		attemptCtx, cancel := ctx, context.CancelFunc(func() {})
		if split {
			attemptCtx, cancel = context.WithTimeout(ctx, shareOfTimeLeft(ctx, ways, i))
		}
		var request *http.Request
		var transport http.RoundTripper = fetchURLTransport
		var err error
		if w.appHeaders && w.url == direct.URL.String() {
			request = direct.Clone(attemptCtx)
		} else {
			request, err = newFetchURLRequest(attemptCtx, w.url, direct.Header.Get("User-Agent"), nil)
		}
		if err == nil && w.fragment {
			transport, err = fragmentTransport()
		}
		if err == nil && w.proxy != "" {
			transport, err = socksTransport(w.proxy)
		}
		if err == nil && w.vpn {
			transport, err = vpnTransport()
		}
		var response *FetchUrlResponse
		if err == nil {
			response, err = attempt(attemptCtx, request, transport)
			if encrypted && err == nil && response.Error != FetchUrlError_FETCH_URL_ERROR_NONE {
				// the kind of failure tells the user what to do; its text names the link's server (a
				// name not found, an address refused, the names of a certificate)
				response.ErrorDetail = encryptedLinkDetail
			}
		}
		cancel()
		if err != nil {
			// a cancel by the app, or a failure no other way can help with, ends every way
			var stop *fetchStop
			if ctx.Err() != nil || errors.As(err, &stop) {
				return nil, err
			}
			response = &FetchUrlResponse{Error: FetchUrlError_FETCH_URL_ERROR_OTHER, ErrorDetail: redact.String(err.Error())}
		}
		// the connection answers for the connection only: when the download gets no answer through
		// it (the connection is stopping, or its proxy is down), the device's own ways follow; a
		// server's answer through it is final, as any other
		another := needsAnother(response) || (w.proxy != "" || w.vpn) && response.Error != FetchUrlError_FETCH_URL_ERROR_NONE
		if !another {
			response.Via = w.name
			if response.Error != FetchUrlError_FETCH_URL_ERROR_NONE {
				response.Via = ""
				if len(details) > 0 { // the ways before it failed as well
					response.ErrorDetail = strings.Join(append(details, w.name+": "+describeFetchFailure(response)), "; ")
				}
			} else if i > 0 {
				Log(LogLevel_INFO, LogType_CORE, "download came ", w.name, " after: ", strings.Join(details, "; "))
			}
			return response, nil
		}
		// the direct way's failure is the one the user is told of: it says what this network does
		if first == nil || w.name == "direct" {
			first = response
		}
		details = append(details, w.name+": "+describeFetchFailure(response))
	}
	if proxyErr != nil {
		details = append(details, "github-proxy: "+proxyErr.Error())
	}
	first.Via = ""
	if len(details) > 1 || proxyErr != nil {
		first.ErrorDetail = strings.Join(details, "; ")
	}
	return first, nil
}

func describeFetchFailure(response *FetchUrlResponse) string {
	if response.Error == FetchUrlError_FETCH_URL_ERROR_NONE {
		return fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	return strings.ToLower(strings.TrimPrefix(response.Error.String(), "FETCH_URL_ERROR_")) + " " + response.ErrorDetail
}

// shareOfTimeLeft is the time way i of ways gets of what is left before ctx ends. The connection
// (its port, or the VPN) gets half when others follow, and the direct way two thirds of what is then left, so a slow
// server that answers in time still does; the ways after them share the rest equally, and the
// last one gets all that is left.
func shareOfTimeLeft(ctx context.Context, ways []fetchWay, i int) time.Duration {
	left := fetchURLTimeout
	if deadline, ok := ctx.Deadline(); ok {
		left = time.Until(deadline)
	}
	if i < len(ways)-1 {
		switch ways[i].name {
		case "vpn", "proxy":
			return left / 2
		case "direct":
			return left * 2 / 3
		}
	}
	return left / time.Duration(len(ways)-i)
}

// fetchStop is an error of an attempt that ends the download instead of trying the next way: the
// app is gone, or the file cannot be written.
type fetchStop struct{ err error }

func (e *fetchStop) Error() string { return e.err.Error() }
func (e *fetchStop) Unwrap() error { return e.err }
