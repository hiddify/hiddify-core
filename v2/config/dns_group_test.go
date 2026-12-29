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
		// and ends with the system resolver (hiddify-app#3081)
		DNSMultiDirectTag: {0, []string{C.DNSTypeUDP, C.DNSTypeTCP, C.DNSTypeTLS, C.DNSTypeUDP, C.DNSTypeTCP, C.DNSTypeTLS, C.DNSTypeLocal}},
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
	if d := servers[DNSMultiRemoteTag+"-1"].Options.(*option.RemoteDNSServerOptions).Detour; d.Tag != OutboundSelectTag {
		t.Fatalf("remote tcp member detour = %q, want %q", d, OutboundSelectTag)
	}
	// the DoH members too, on 443, with extra security off (hiddify-app#2634)
	for _, name := range []string{"google", "rethinkdns", "cloudflare"} {
		doh := servers[DNSRemoteViaProfileTag+"-"+name].Options.(*option.RemoteHTTPSDNSServerOptions)
		if doh.Detour.Tag != OutboundSelectTag {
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

// dnsDialer is the dialer of a DNS server that dials one.
func dnsDialer(server option.DNSServerOptions) *option.DialerOptions {
	switch o := server.Options.(type) {
	case *option.RemoteDNSServerOptions:
		return &o.DialerOptions
	case *option.RemoteTLSDNSServerOptions:
		return &o.DialerOptions
	case *option.RemoteHTTPSDNSServerOptions:
		return &o.DialerOptions
	}
	return nil
}

// A remote DNS server given by name was looked up with the direct DNS: plain UDP outside the
// tunnel, so the ISP saw which DoH server the user hides behind (hiddify-app#2682). Every server
// that dials through the proxy looks its name up through the proxy too.
func TestBuildConfigRemoteDNSNameResolvedThroughProxy(t *testing.T) {
	for _, remote := range []string{"https://dns.example.com/dns-query", "tls://dns.example.com", "https://8.8.8.8/dns-query", "tcp://1.1.1.1"} {
		opts := DefaultHiddifyOptions()
		opts.RemoteDnsAddress = remote
		options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
		if err != nil {
			t.Fatalf("%s: BuildConfig: %v", remote, err)
		}
		if err := libbox.CheckConfigOptions(options); err != nil {
			t.Fatalf("%s: sing-box rejected the config: %v", remote, err)
		}
		servers := map[string]option.DNSServerOptions{}
		for _, server := range options.DNS.Servers {
			servers[server.Tag] = server
		}
		for _, server := range options.DNS.Servers {
			dialer := dnsDialer(server)
			// the WARP config's own lookup goes its own way, before any proxy is up
			if dialer == nil || dialer.Detour.Tag == "" || server.Tag == DNSRemoteNoWarpTag {
				continue
			}
			if dialer.DomainResolver == nil || dialer.DomainResolver.Server == "" {
				continue
			}
			resolver, ok := servers[dialer.DomainResolver.Server]
			if !ok {
				t.Fatalf("%s: %s resolves its name with %q, which is not a server", remote, server.Tag, dialer.DomainResolver.Server)
			}
			if d := dnsDialer(resolver); d == nil || d.Detour.Tag == "" {
				t.Fatalf("%s: %s dials through %q but resolves its name with %s, outside the tunnel", remote, server.Tag, dialer.Detour, resolver.Tag)
			}
		}
		if name := remote == "https://dns.example.com/dns-query"; name {
			d := dnsDialer(servers[DNSRemoteTag])
			if d.DomainResolver == nil || d.DomainResolver.Server != DNSRemoteTagFallback {
				t.Fatalf("%s: remote resolves its name with %+v, want %s", remote, d.DomainResolver, DNSRemoteTagFallback)
			}
		}
	}
}

// With remote-dns-only the user's remote DNS server is the only one asked: no other transport of its
// host and no public resolver, which took over from a NextDNS DoH server after one failure and kept
// answering (hiddify-app#3058). The direct group keeps its fallbacks.
func TestBuildConfigRemoteDNSOnly(t *testing.T) {
	for _, chain := range []string{ChainStatusOff, ChainStatusExtraSecurity} {
		for _, remote := range []string{"https://dns.example.com/abc123", "tcp://9.9.9.9", "local"} {
			opts := DefaultHiddifyOptions()
			opts.RemoteDnsAddress = remote
			opts.RemoteDnsOnly = true
			opts.ChainStatus = chain
			opts.ExtraSecurity.Mode = ChainModePsiphon
			options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
			if err != nil {
				t.Fatalf("%s %s: BuildConfig: %v", chain, remote, err)
			}
			if err := libbox.CheckConfigOptions(options); err != nil {
				t.Fatalf("%s %s: sing-box rejected the config: %v", chain, remote, err)
			}
			var direct []string
			for _, server := range options.DNS.Servers {
				switch server.Tag {
				case DNSMultiRemoteTag:
					if got := server.Options.(*option.GroupDNSServerOptions).Servers; !slices.Equal(got, []string{DNSRemoteTag}) {
						t.Fatalf("%s %s: remote group %v, want only %s", chain, remote, got, DNSRemoteTag)
					}
				case DNSMultiDirectTag:
					direct = server.Options.(*option.GroupDNSServerOptions).Servers
				}
			}
			if len(direct) < 2 {
				t.Fatalf("%s %s: direct group %v lost its fallbacks", chain, remote, direct)
			}
			if options.DNS.Final != DNSMultiRemoteTag {
				t.Fatalf("%s %s: DNS final %q", chain, remote, options.DNS.Final)
			}
		}
	}
}

// remoteGroupServers builds the config of a profile and gives the addresses of its remote DNS group in
// the order they are asked.
func remoteGroupServers(t *testing.T, profile string, opts *HiddifyOptions) []string {
	t.Helper()
	options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: profile})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	servers := map[string]string{}
	var group []string
	for _, server := range options.DNS.Servers {
		switch o := server.Options.(type) {
		case *option.RemoteDNSServerOptions:
			servers[server.Tag] = server.Type + "://" + o.Server
		case *option.RemoteTLSDNSServerOptions:
			servers[server.Tag] = server.Type + "://" + o.Server
		case *option.RemoteHTTPSDNSServerOptions:
			servers[server.Tag] = server.Type + "://" + o.Server
		case *option.GroupDNSServerOptions:
			if server.Tag == DNSMultiRemoteTag {
				group = o.Servers
			}
		}
	}
	var addresses []string
	for _, tag := range group {
		addresses = append(addresses, servers[tag])
	}
	return addresses
}

const (
	soarTestOutbound = `{"type": "soar", "tag": "soar", "domain": "t.example.com", "public_key": "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=", "resolvers": ["9.9.9.9"]}`
	soarTestProfile  = `{"outbounds": [` + soarTestOutbound + `]}`
)

// A Soar server carries ports 80 and 443 only by default, and a DNS tunnel little of anything. The DoH
// servers on 443 were asked last, after four that the server refuses, and no name was ever looked up
// through a tunnel that worked (hiddify-app#3136).
func TestBuildConfigDNSTunnelAsksDoHSecond(t *testing.T) {
	const google, cloudflare, rethink = "https://8.8.8.8", "https://1.1.1.1", "https://sky.rethinkdns.com"
	chosen := func(address string) *HiddifyOptions {
		opts := DefaultHiddifyOptions()
		opts.RemoteDnsAddress = address
		return opts
	}
	for remote, want := range map[string][]string{
		"tcp://8.8.8.8":                 {"tcp://8.8.8.8", google, cloudflare, rethink},
		"tcp://9.9.9.9":                 {"tcp://9.9.9.9", google, cloudflare, rethink},
		"udp://1.1.1.1":                 {"tcp://1.1.1.1", cloudflare, google, rethink}, // the host the user chose first
		"https://1.1.1.1/dns-query":     {cloudflare, google, rethink, cloudflare},      // the user's own once
		"https://dns.example/dns-query": {"https://dns.example", google, cloudflare, rethink},
	} {
		got := remoteGroupServers(t, soarTestProfile, chosen(remote))
		if len(got) < 9 || !slices.Equal(got[:4], want) {
			t.Errorf("remote DNS %s: asked in the order %v, want %v first", remote, got, want)
		}
	}
	// a proxy next to a tunnel, and one in front of it
	for name, profile := range map[string]string{
		"mixed":   `{"outbounds": [{"type": "vless", "tag": "v", "server": "198.51.100.7", "server_port": 443, "uuid": "b831381d-6324-4d53-ad4f-8cda48b30811"}, ` + soarTestOutbound + `]}`,
		"through": `{"outbounds": [{"type": "socks", "tag": "s", "server": "127.0.0.1", "server_port": 1080, "detour": "soar"}, ` + soarTestOutbound + `]}`,
	} {
		if got := remoteGroupServers(t, profile, chosen("tcp://8.8.8.8")); got[1] != google {
			t.Errorf("%s: asked in the order %v, want the DoH second", name, got)
		}
	}
	// without a tunnel nothing changes, and with one server alone there is nothing to order
	if got := remoteGroupServers(t, chainTestProfile, chosen("tcp://8.8.8.8")); got[1] != "tcp://1.1.1.1" || got[6] != google {
		t.Errorf("no tunnel: %v", got)
	}
	only := chosen("tcp://8.8.8.8")
	only.RemoteDnsOnly = true
	if got := remoteGroupServers(t, soarTestProfile, only); !slices.Equal(got, []string{"tcp://8.8.8.8"}) {
		t.Errorf("remote DNS only: %v", got)
	}
	// behind extra security the DoH servers go past the hop: they stay last
	hop := chosen("tcp://8.8.8.8")
	hop.ChainStatus = ChainStatusExtraSecurity
	hop.ExtraSecurity.Mode = ChainModeWarp
	if got := remoteGroupServers(t, soarTestProfile, hop); got[1] != "tcp://1.1.1.1" || got[len(got)-3] != google {
		t.Errorf("extra security: %v", got)
	}
}
