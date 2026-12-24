package config

import (
	"slices"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

const openVPNTestProfile = `{"endpoints":[
	{"type":"openvpn-client","tag":"vpn","server":"127.0.0.1","server_port":1194,"network":"udp",
	 "username":"u","password":"p","tls":{"peer_fingerprint":["0000000000000000000000000000000000000000000000000000000000000000"]}},
	{"type":"openvpn-client","tag":"own","server":"127.0.0.1","server_port":1194,"network":"udp","explicit_exit_notify":3,
	 "username":"u","password":"p","tls":{"peer_fingerprint":["0000000000000000000000000000000000000000000000000000000000000000"]}}
]}`

// An OpenVPN client says goodbye to its server, or a server that allows an account one session
// refuses the next login (hiddify-app#3060).
func TestOpenVPNExitNotify(t *testing.T) {
	options, err := BuildConfig(libbox.BaseContext(nil), DefaultHiddifyOptions(), &ReadOptions{Content: openVPNTestProfile})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]uint32{"vpn": 1, "own": 3}
	for _, endpoint := range options.Endpoints {
		client, isClient := endpoint.Options.(*option.OpenVPNClientEndpointOptions)
		if !isClient {
			continue
		}
		if client.ExplicitExitNotify != want[endpoint.Tag] {
			t.Errorf("%s: explicit_exit_notify = %d, want %d", endpoint.Tag, client.ExplicitExitNotify, want[endpoint.Tag])
		}
		delete(want, endpoint.Tag)
	}
	if len(want) != 0 {
		t.Fatalf("missing endpoints: %v", want)
	}
}

// The hosts of the URL tests are looked up by the direct and the remote servers at once: a network
// that blocks the direct ones must not fail the test of a tunnel that works (hiddify-app#3060).
func TestTestHostsUseDirectAndRemoteDNS(t *testing.T) {
	opts := DefaultHiddifyOptions()
	opts.ConnectionTestUrls = []string{"http://test.example.com/generate_204"}
	options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
	if err != nil {
		t.Fatal(err)
	}
	if err = libbox.CheckConfigOptions(options); err != nil {
		t.Fatal(err)
	}
	server := ""
	for _, rule := range options.DNS.Rules {
		if slices.Contains(rule.DefaultOptions.Domain, "test.example.com") {
			server = rule.DefaultOptions.RouteOptions.Server
			break
		}
	}
	group, isGroup := dnsServerByTag(t, options, server).Options.(*option.GroupDNSServerOptions)
	if !isGroup || group.Mode != C.DNSGroupModeParallel {
		t.Fatalf("the test hosts go to %q, want a parallel group", server)
	}
	for _, member := range []string{DNSDirectTag, DNSRemoteTag, DNSRemoteViaProfileTag + "-google"} {
		if !slices.Contains(group.Servers, member) {
			t.Errorf("%s is not asked: %v", member, group.Servers)
		}
	}
}
