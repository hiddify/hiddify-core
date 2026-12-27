package hcore

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/stretchr/testify/require"
)

func TestParseRouteTarget(t *testing.T) {
	for name, test := range map[string]struct {
		req      *RouteTestRequest
		domain   string
		address  string
		port     uint16
		protocol string
		err      string
	}{
		"domain":             {req: &RouteTestRequest{Target: "Example.com"}, domain: "example.com", port: 443, protocol: C.ProtocolTLS},
		"domain and address": {req: &RouteTestRequest{Target: "example.com", Address: "203.0.113.7", Port: 80}, domain: "example.com", address: "203.0.113.7", port: 80, protocol: C.ProtocolHTTP},
		"address alone":      {req: &RouteTestRequest{Address: "[2001:db8::1]", Port: 8443}, address: "2001:db8::1", port: 8443},
		"address as target":  {req: &RouteTestRequest{Target: "203.0.113.7:8080"}, address: "203.0.113.7", port: 8080},
		"udp of a game":      {req: &RouteTestRequest{Target: "example.com", Port: 27015, Network: "udp"}, domain: "example.com", port: 27015},
		"udp":                {req: &RouteTestRequest{Target: "example.com", Network: "udp"}, domain: "example.com", port: 443, protocol: C.ProtocolQUIC},
		"udp address":        {req: &RouteTestRequest{Address: "203.0.113.7", Port: 5000, Network: "udp"}, address: "203.0.113.7", port: 5000},
		"dns":                {req: &RouteTestRequest{Address: "203.0.113.7", Port: 53, Network: "udp"}, address: "203.0.113.7", port: 53, protocol: C.ProtocolDNS},
		"bad address":        {req: &RouteTestRequest{Target: "example.com", Address: "nope"}, err: "not an IP address"},
		"two addresses":      {req: &RouteTestRequest{Target: "203.0.113.7", Address: "203.0.113.8"}, err: "two IP addresses"},
		"nothing":            {req: &RouteTestRequest{}, err: "not a domain or an IP address"},
		"port out of range":  {req: &RouteTestRequest{Target: "example.com", Port: 70000}, err: "port out of range"},
	} {
		t.Run(name, func(t *testing.T) {
			target, err := parseRouteTarget(test.req)
			if test.err != "" {
				require.ErrorContains(t, err, test.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.domain, target.domain)
			if test.address == "" {
				require.False(t, target.address.IsValid())
			} else {
				require.Equal(t, test.address, target.address.String())
			}
			require.Equal(t, test.port, target.port)
			require.Equal(t, test.protocol, probeProtocol(target))
		})
	}
}

// hiddify-app #3091: the address beside a domain meets the IP rules, and UDP to a site is QUIC
func TestRouteOfDomainAtAddress(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "data"), 0o755))
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: hotReloadSettings(t, freeTCPPort(t), "warn")}, false)
	require.NoError(t, err)
	t.Cleanup(func() { Stop() })
	content := fmt.Sprintf(`{"inbounds":[{"type":"mixed","tag":"in","listen":"127.0.0.1","listen_port":%d}],
		"outbounds":[{"type":"direct","tag":"final"},{"type":"direct","tag":"by-ip"},{"type":"direct","tag":"by-app"}],
		"route":{"final":"final","rules":[
			{"action":"sniff"},
			{"protocol":"quic","action":"reject"},
			{"process_name":"chrome.exe","action":"route","outbound":"by-app"},
			{"ip_cidr":"203.0.113.0/24","action":"route","outbound":"by-ip"}]}}`, freeTCPPort(t))
	_, err = StartService(static.BaseContext, &StartRequest{ConfigContent: content, EnableRawConfig: true})
	require.NoError(t, err)

	test := func(req *RouteTestRequest) *RouteTestResponse { return static.TestRoute(static.BaseContext, req) }
	require.Equal(t, "final", test(&RouteTestRequest{Target: "example.com"}).Outbound)
	response := test(&RouteTestRequest{Target: "example.com", Address: "203.0.113.7"})
	require.Equal(t, "by-ip", response.Outbound)
	require.Equal(t, "example.com", response.Domain)
	require.Equal(t, "203.0.113.7:443", response.Destination)
	require.Empty(t, response.DnsServers)
	require.Equal(t, "by-app", test(&RouteTestRequest{Target: "example.com", Address: "203.0.113.7", Process: "chrome.exe"}).Outbound)
	response = test(&RouteTestRequest{Target: "example.com", Network: "udp"})
	require.Equal(t, int32(1), response.RuleIndex)
	require.NotEmpty(t, response.Error)
}
