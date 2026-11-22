package config

import (
	"net/netip"
	"slices"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

func TestDNSGroupAddresses(t *testing.T) {
	cases := map[string][]string{
		"udp://1.1.1.1": {"udp://1.1.1.1", "tcp://1.1.1.1", "tls://1.1.1.1", "udp://8.8.8.8", "tcp://8.8.8.8", "tls://8.8.8.8"},
		// selected is already 8.8.8.8: fall back to 1.1.1.1
		"8.8.8.8":                      {"udp://8.8.8.8", "tcp://8.8.8.8", "tls://8.8.8.8", "udp://1.1.1.1", "tcp://1.1.1.1", "tls://1.1.1.1"},
		"https://dns.google/dns-query": {"https://dns.google/dns-query", "udp://dns.google", "tcp://dns.google", "tls://dns.google", "udp://8.8.8.8", "tcp://8.8.8.8", "tls://8.8.8.8"},
		// the selected address is not repeated, but its other transports all stay
		"tcp://9.9.9.9": {"tcp://9.9.9.9", "udp://9.9.9.9", "tls://9.9.9.9", "udp://8.8.8.8", "tcp://8.8.8.8", "tls://8.8.8.8"},
		// no host to derive variants from
		"local":                        {"local", "udp://8.8.8.8", "tcp://8.8.8.8", "tls://8.8.8.8"},
		"udp://[2606:4700:4700::1111]": {"udp://[2606:4700:4700::1111]", "tcp://[2606:4700:4700::1111]", "tls://[2606:4700:4700::1111]", "udp://8.8.8.8", "tcp://8.8.8.8", "tls://8.8.8.8"},
	}
	for selected, want := range cases {
		if got := dnsGroupAddresses(selected); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", selected, got, want)
		}
	}
}

func TestTCPFirstOrder(t *testing.T) {
	cases := map[string][]string{
		// every TCP server first, the selected host's before the fallback's, then UDP, then TLS
		"udp://1.1.1.1": {"tcp://1.1.1.1", "tcp://8.8.8.8", "udp://1.1.1.1", "udp://8.8.8.8", "tls://1.1.1.1", "tls://8.8.8.8"},
		"tcp://8.8.8.8": {"tcp://8.8.8.8", "tcp://1.1.1.1", "udp://8.8.8.8", "udp://1.1.1.1", "tls://8.8.8.8", "tls://1.1.1.1"},
		// DoH is a TCP server too, and the selected one stays at the front
		"https://dns.google/dns-query": {
			"https://dns.google/dns-query", "tcp://dns.google", "tcp://8.8.8.8", "udp://dns.google", "udp://8.8.8.8", "tls://dns.google", "tls://8.8.8.8",
		},
		"local": {"local", "tcp://8.8.8.8", "udp://8.8.8.8", "tls://8.8.8.8"},
	}
	for selected, want := range cases {
		if got := tcpFirstOrder(dnsGroupAddresses(selected)); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", selected, got, want)
		}
	}
}

func TestBuildConfigDNSGroups(t *testing.T) {
	opts := DefaultHiddifyOptions()
	opts.RemoteDnsAddress = "udp://1.1.1.1"
	opts.DirectDnsAddress = "udp://9.9.9.9"
	options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	servers := map[string]option.DNSServerOptions{}
	for _, server := range options.DNS.Servers {
		servers[server.Tag] = server
	}
	if options.DNS.Final != DNSMultiRemoteTag {
		t.Fatalf("DNS final = %q, want the remote group", options.DNS.Final)
	}
	// the remote group (through the proxy) asks every TCP server first, then UDP, then TLS; the
	// direct one keeps the selected UDP server first
	groups := map[string]struct {
		selected int
		types    []string
	}{
		// and ends with DoH on 443, all a proxy that carries only ports 80 and 443 can reach
		DNSMultiRemoteTag: {2, []string{C.DNSTypeTCP, C.DNSTypeTCP, C.DNSTypeUDP, C.DNSTypeUDP, C.DNSTypeTLS, C.DNSTypeTLS, C.DNSTypeHTTPS, C.DNSTypeHTTPS, C.DNSTypeHTTPS}},
		DNSMultiDirectTag: {0, []string{C.DNSTypeUDP, C.DNSTypeTCP, C.DNSTypeTLS, C.DNSTypeUDP, C.DNSTypeTCP, C.DNSTypeTLS}},
	}
	selectedTags := map[string]string{DNSMultiRemoteTag: DNSRemoteTag, DNSMultiDirectTag: DNSDirectTag}
	for tag, want := range groups {
		group, ok := servers[tag]
		if !ok || group.Type != C.DNSTypeGroup {
			t.Fatalf("%s: group not found", tag)
		}
		g := group.Options.(*option.GroupDNSServerOptions)
		if g.Mode != C.DNSGroupModeSequential {
			t.Fatalf("%s: mode %q, want sequential", tag, g.Mode)
		}
		// the injected answers, A and AAAA
		for _, injected := range []string{"10.10.34.35", "2001:4188:2:600:10:10:34:35"} {
			if !slices.ContainsFunc(g.IgnoreRanges, func(p badoption.Prefix) bool {
				return netip.Prefix(p).Contains(netip.MustParseAddr(injected))
			}) {
				t.Fatalf("%s: ignore ranges %v do not have %s", tag, g.IgnoreRanges, injected)
			}
		}
		if len(g.Servers) != len(want.types) || g.Servers[want.selected] != selectedTags[tag] {
			t.Fatalf("%s: members %v, want %d with %s at %d", tag, g.Servers, len(want.types), selectedTags[tag], want.selected)
		}
		for i, member := range g.Servers {
			if servers[member].Type != want.types[i] {
				t.Fatalf("%s: member %d (%s) type %q, want %q", tag, i, member, servers[member].Type, want.types[i])
			}
		}
	}
	// remote members dial through the main selector, the DoH on 443 too (hiddify-app#2634)
	if d := servers[DNSMultiRemoteTag+"-1"].Options.(*option.RemoteDNSServerOptions).Detour; d != OutboundSelectTag {
		t.Fatalf("remote tcp member detour = %q, want %q", d, OutboundSelectTag)
	}
	// the DoH members too, on 443, with extra security off (hiddify-app#2634)
	for _, name := range []string{"google", "rethinkdns", "cloudflare"} {
		doh := servers[DNSRemoteViaProfileTag+"-"+name].Options.(*option.RemoteHTTPSDNSServerOptions)
		if doh.Detour != OutboundSelectTag {
			t.Fatalf("remote DoH member %s detour = %q, want %q", name, doh.Detour, OutboundSelectTag)
		}
		if doh.ServerPort != 0 && doh.ServerPort != 443 {
			t.Fatalf("remote DoH member %s port %d, want 443", name, doh.ServerPort)
		}
	}
}

// Remote DNS "local" became udp://local, a UDP server whose host is the name "local": it never
// answered, and every remote lookup fell through to the fallbacks, which a network that blocks
// public resolvers refuses. It is the system resolver, as Direct DNS "local" is (hiddify-app#2454).
func TestBuildConfigRemoteDNSLocal(t *testing.T) {
	opts := DefaultHiddifyOptions()
	opts.RemoteDnsAddress = "local"
	opts.DirectDnsAddress = "local"
	options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	servers := map[string]option.DNSServerOptions{}
	for _, server := range options.DNS.Servers {
		servers[server.Tag] = server
	}
	if remote := servers[DNSRemoteTag]; remote.Type != C.DNSTypeLocal {
		t.Fatalf("remote server type %q, want the system resolver", remote.Type)
	}
	group := servers[DNSMultiRemoteTag].Options.(*option.GroupDNSServerOptions)
	if len(group.Servers) != 7 || group.Servers[0] != DNSRemoteTag || group.Servers[6] != DNSRemoteViaProfileTag+"-cloudflare" {
		t.Fatalf("remote group %v, want the system resolver, the three fallbacks and the three DoH", group.Servers)
	}
	if got := getDnsAddress("local"); got != "local" {
		t.Fatalf("getDnsAddress(local) = %q", got)
	}
}
