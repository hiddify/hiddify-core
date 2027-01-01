package hcore

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/require"
)

// a name no DNS has (RFC 6761), so the device's DNS fails on every machine
const blockedName = "sub.blocked.invalid"

// fakeDoH answers every query with address ("" for a name that does not exist) and counts the queries.
func fakeDoH(t *testing.T, name string, address string) (fetchDNSServer, *int) {
	asked := new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked++
		body, _ := io.ReadAll(r.Body)
		query := new(dns.Msg)
		if query.Unpack(body) != nil || r.Header.Get("Content-Type") != "application/dns-message" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer := new(dns.Msg).SetReply(query)
		if address == "" {
			answer.Rcode = dns.RcodeNameError
		} else if query.Question[0].Qtype == dns.TypeA {
			answer.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: query.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP(address)}}
		}
		packed, _ := answer.Pack()
		w.Write(packed)
	}))
	t.Cleanup(server.Close)
	return fetchDNSServer{name, server.URL}, asked
}

func useFetchDNS(t *testing.T, servers ...fetchDNSServer) {
	old := fetchDNSServers
	fetchDNSServers = func() []fetchDNSServer { return servers }
	t.Cleanup(func() { fetchDNSServers = old })
}

func fetchBlocked(t *testing.T, encrypted bool) *FetchUrlResponse {
	request, err := newFetchURLRequest(context.Background(), "https://"+blockedName+"/sub", "", nil)
	require.NoError(t, err)
	response, err := runFetchWays(context.Background(), request, encrypted, "", connectionRoute{}, true, fetchURLWith)
	require.NoError(t, err)
	return response
}

// hiddify-app#3226: the device's DNS said the name does not exist and the download ended there.
func TestDownloadAsksAnotherDNSWhenTheDevicesFindsNothing(t *testing.T) {
	broken := fetchDNSServer{"broken", "http://127.0.0.1:1/dns-query"}
	good, asked := fakeDoH(t, "good", "192.0.2.1") // TEST-NET: a public address as far as checks go, with nobody there
	useFetchDNS(t, broken, good)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addresses, err := lookupForFetch(ctx, blockedName)
	require.NoError(t, err)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.1")}, addresses)
	require.Equal(t, 1, *asked)

	// the direct way gets past the name: what fails now is no longer the DNS
	response := fetchBlocked(t, false)
	require.NotEqual(t, FetchUrlError_FETCH_URL_ERROR_DNS, response.Error, response.ErrorDetail)
}

// A network that blocks a server answers with the address of its own page as often as with "no such host".
func TestDownloadAsksAnotherDNSWhenTheDevicesLies(t *testing.T) {
	const name = "sub.blocked.example"
	site, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer site.Close()
	_, port, err := net.SplitHostPort(site.Addr().String())
	require.NoError(t, err)
	old := fetchResolver
	defer func() { fetchResolver = old }()
	resolver := func(address string) {
		conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
		require.NoError(t, err)
		server := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, query *dns.Msg) {
			answer := new(dns.Msg).SetReply(query)
			if query.Question[0].Qtype == dns.TypeA {
				answer.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: query.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP(address)}}
			}
			_ = w.WriteMsg(answer)
		})}
		go server.ActivateAndServe()
		t.Cleanup(func() { server.Shutdown() })
		fetchResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "udp", conn.LocalAddr().String())
		}}
	}
	good, asked := fakeDoH(t, "good", "192.0.2.1")
	useFetchDNS(t, good)

	resolver("10.10.34.35")
	addresses, err := lookupForFetch(t.Context(), name)
	require.NoError(t, err)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.1")}, addresses)
	require.Equal(t, 1, *asked)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err = dialDirect(ctx, net.JoinHostPort(name, port))
	require.NotErrorIs(t, err, errInjectedAddress)
	require.Equal(t, 2, *asked, "the direct way asks too")

	// no other DNS knows it: the device's answer counts
	useFetchDNS(t)
	addresses, err = lookupForFetch(t.Context(), name)
	require.NoError(t, err)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("10.10.34.35")}, addresses)

	// an honest answer is used as it is, and nobody else learns the name
	useFetchDNS(t, good)
	resolver("127.0.0.1")
	conn, err := dialDirect(t.Context(), net.JoinHostPort(name, port))
	require.NoError(t, err)
	conn.Close()
	require.Equal(t, 2, *asked)
}

func TestDownloadTellsWhatEveryDNSSaid(t *testing.T) {
	forged, _ := fakeDoH(t, "forged", "10.10.34.35")
	gone, _ := fakeDoH(t, "gone", "")
	after, askedAfter := fakeDoH(t, "after", "192.0.2.1")
	useFetchDNS(t, forged, gone, after)
	response := fetchBlocked(t, false)
	require.Equal(t, FetchUrlError_FETCH_URL_ERROR_DNS, response.Error)
	require.Contains(t, response.ErrorDetail, "forged: answered")
	require.Contains(t, response.ErrorDetail, "gone: no such host")
	require.Zero(t, *askedAfter, "an encrypted answer that the name does not exist settles it")

	require.Equal(t, encryptedLinkDetail, fetchBlocked(t, true).ErrorDetail)
}

func TestNoOtherDNSForLocalNames(t *testing.T) {
	server, asked := fakeDoH(t, "public", "192.0.2.1")
	useFetchDNS(t, server)
	for _, name := range []string{"nas-that-is-not-there", "nas.not-there.lan", "nas.not-there.home.arpa"} {
		_, err := lookupForFetch(context.Background(), name)
		require.Error(t, err)
	}
	require.Zero(t, *asked)
}

func TestFetchDNSServersFollowTheSettings(t *testing.T) {
	for direct, want := range map[string][]string{
		"local":                                 nil,
		"1.1.1.1":                               {"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query", "https://223.5.5.5/dns-query"},
		"https://9.9.9.9":                       {"https://9.9.9.9/dns-query", "https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query", "https://223.5.5.5/dns-query"},
		"https://1.1.1.1/dns-query#fragment=30": {"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query", "https://223.5.5.5/dns-query"},
		"https://dns.example/dns-query":         {"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query", "https://223.5.5.5/dns-query"},
	} {
		options := config.DefaultHiddifyOptions()
		options.DirectDnsAddress = direct
		var got []string
		for _, server := range fetchDNSServersFor(options) {
			got = append(got, server.url)
		}
		require.Equal(t, want, got, direct)
	}
}

// Against the real servers: HIDDIFY_FETCH_DNS_LIVE=1.
func TestPublicFetchDNSServersLive(t *testing.T) {
	if os.Getenv("HIDDIFY_FETCH_DNS_LIVE") == "" {
		t.Skip("HIDDIFY_FETCH_DNS_LIVE is not set")
	}
	for _, server := range publicFetchDNSServers {
		addresses, err := lookupDoH(context.Background(), server.url, "example.com")
		t.Log(server.name, addresses, err)
		require.NoError(t, err, server.name)
		_, err = lookupDoH(context.Background(), server.url, blockedName)
		require.ErrorIs(t, err, errNameNotFound, server.name)
	}
}
