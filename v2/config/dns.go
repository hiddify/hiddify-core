package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	// dnscode "github.com/miekg/dns"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/json/badjson"
	"github.com/sagernet/sing/common/json/badoption"
	M "github.com/sagernet/sing/common/metadata"
)

var DnsDirectTags = []string{
	DNSStaticTag,
	DNSDirectTag,
	DNSLocalTag,
}
var DnsRemoteTags = []string{
	DNSRemoteTag,
	DNSRemoteTagFallback,
	DNSTricksDirectTag,
}

var DEFAULT_DNS_TTL = uint32(60 * 60 * 24)

// FakeIPRanges are the IPv4 and IPv6 ranges the fake DNS answers from while EnableFakeDNS is on.
// They stay in the TUN (see tunRouteExcludeAddressOn): a fake address only means something there.
var FakeIPRanges = []netip.Prefix{
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("fc00::/18"),
}

// remoteViaProfileServers are the DoH servers the remote DNS group always ends with, through the
// profile alone (see setDns).
var remoteViaProfileServers = []struct{ name, address string }{
	{"google", "https://8.8.8.8/dns-query"},
	{"rethinkdns", "https://sky.rethinkdns.com/dns-query"},
	{"cloudflare", "https://1.1.1.1/dns-query"},
}

// remoteDNSRouteRule sends every connection to a server of the remote DNS group through the main
// proxy, ahead of the routing rules. The core's own queries already go through the proxy (each
// server's detour), but a connection to one of these servers that reaches the router (an app's
// DoT or DoH to 8.8.8.8, or a lookup of dns.google that an IP rule-set then matches) was routed
// by the user's rules: 8.8.8.8 counted as a Google service and went direct, outside the tunnel,
// where it is filtered. A remote DNS server is never reached directly. Private, loopback and
// link-local addresses are left to the other rules, so a resolver on the LAN stays reachable.
func remoteDNSRouteRule(opt *HiddifyOptions, detour string) (option.Rule, bool) {
	addresses := dnsGroupAddresses(opt.RemoteDnsAddress)
	for _, server := range remoteViaProfileServers {
		addresses = append(addresses, server.address)
	}
	var ips, domains []string
	for _, address := range addresses {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" {
			continue
		}
		host := u.Hostname()
		ip, err := netip.ParseAddr(host)
		if err != nil {
			if !slices.Contains(domains, host) {
				domains = append(domains, host)
			}
			continue
		}
		ip = ip.Unmap()
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			continue
		}
		for _, a := range []string{ip.String(), resolverIPv6[ip.String()]} {
			if a != "" && !slices.Contains(ips, a) {
				ips = append(ips, a)
			}
		}
	}
	if len(ips) == 0 && len(domains) == 0 {
		return option.Rule{}, false
	}
	return option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RawDefaultRule: option.RawDefaultRule{
				IPCIDR: prefixables(ips),
				Domain: domains,
			},
			RuleAction: option.RuleAction{
				Action:       C.RuleActionTypeRoute,
				RouteOptions: option.RouteActionOptions{Outbound: option.OutboundReference{Tag: detour}},
			},
		},
	}, true
}

// getDnsAddress is a DNS address of the settings as a URL: one without a scheme is a plain DNS server.
func getDnsAddress(d string) string {
	d = strings.TrimSpace(d)
	// the system resolver is no host: "udp://local" was a server named "local"
	if d == C.DNSTypeLocal {
		return d
	}
	if strings.Contains(d, "://") {
		return d
	}
	if ip, err := netip.ParseAddr(d); err == nil && ip.Is6() {
		return "udp://[" + d + "]"
	}
	return "udp://" + d
}

func setDns(options *option.Options, opt *HiddifyOptions, staticIps *map[string][]string) error {
	remoteAddr := getDnsAddress(opt.RemoteDnsAddress)
	fallbackAddr := "https://8.8.8.8/dns-query"
	if remoteAddr == fallbackAddr {
		fallbackAddr = "https://1.0.0.1/dns-query"
	}

	// if strings.HasPrefix(remoteAddr, "udp://") {
	// 	remoteAddr = strings.Replace(remoteAddr, "udp://", "tcp://", 1)
	// }

	// A remote server given by name (DoH at dns.example, say) is looked up through the proxy too,
	// by DoH at an address, the fallback below. Looked up with the direct DNS, its name went out
	// in plain UDP outside the tunnel, for the ISP to see which resolver the user hides behind
	// (hiddify-app#2682).
	remoteResolver := DNSRemoteTagFallback
	remote_dns, err := getDNSServerOptions(DNSRemoteTag, remoteAddr, remoteResolver, OutboundMainDetour)
	if err != nil {
		return err
	}
	remote_dns_fallback, err := getDNSServerOptions(DNSRemoteTagFallback, fallbackAddr, "", OutboundMainDetour)
	if err != nil {
		return err
	}
	remote_no_warp_dns, err := getDNSServerOptions(DNSRemoteNoWarpTag, remoteAddr, DNSDirectTag, OutboundWARPConfigDetour)
	if err != nil {
		return err
	}

	direct_detour := OutboundDirectFragmentTag
	directAddr := getDnsAddress(opt.DirectDnsAddress)
	if strings.HasPrefix(directAddr, "udp://") || directAddr == C.DNSTypeLocal {
		direct_detour = ""
	}

	direct_dns, err := getDNSServerOptions(DNSDirectTag, directAddr, DNSLocalTag, direct_detour)
	if err != nil {
		return err
	}
	trick_dns, err := getDNSServerOptions(DNSTricksDirectTag, "https://dns.cloudflare.com/dns-query#fragment=300", DNSDirectTag, OutboundDirectFragmentTag)
	if err != nil {
		return err
	}
	local_dns, err := getDNSServerOptions(DNSLocalTag, "local", "", "")
	if err != nil {
		return err
	}
	static_dns, err := getStaticDNSServerOptions(DNSStaticTag, staticIps)
	if err != nil {
		return err
	}
	// through a blocked proxy a UDP query only times out, while TCP fails at once, so every TCP
	// server goes first, then UDP, then TLS
	remoteGroup, remoteMembers, err := getDNSGroupOptions(DNSMultiRemoteTag, *remote_dns, remoteAddr, remoteResolver, true, func(string) string {
		return OutboundMainDetour
	})
	if err != nil {
		return err
	}
	// The group always ends with DoH on port 443 at Google, RethinkDNS and Cloudflare through the
	// profile alone; the group's scores move the one that answers to the front.
	//   - Every member above speaks DNS on port 53 or 853, or over UDP. A proxy that carries only
	//     TCP to ports 80 and 443, as a Soar server does by default, refuses them all, and names
	//     the app does not answer with a fake IP never resolved through it (hiddify-app#2634).
	//   - Behind extra security every member above answers through the hop. When the hop is down
	//     or still coming up, names must still resolve (for the hop itself, among others), so
	//     these go past the hop. The subscription's own resolver is not used then (the app drops
	//     it): it is reachable through the profile, not through the hop.
	// RethinkDNS, given by name, is looked up the way it goes: through the profile, by Google's DoH
	// at its address.
	viaProfileResolver := DNSRemoteViaProfileTag + "-google"
	viaProfileServers := remoteViaProfileServers
	if opt.RemoteDnsOnly {
		// The user wants no answer from any other server: not from another transport of theirs
		// either, which may be another service (NextDNS over TLS at the DoH host has no profile id,
		// hiddify-app#3058). The group stays, with the one server: the rules name it.
		remoteGroup.Options.(*option.GroupDNSServerOptions).Servers = []string{DNSRemoteTag}
		remoteMembers = nil
		viaProfileServers = nil
	}
	// The name of the extra security hop itself can not be looked up through that hop. It is asked of the
	// user's server as well, through the profile alone (see extraSecurityHopRule).
	var hopServers []option.DNSServerOptions
	if resolvesHopByItself(opt) {
		hopResolver := ""
		if host, _ := getHostnameIfNotIP(remoteAddr); host != "" && remoteAddr != C.DNSTypeLocal {
			hopResolver = viaProfileResolver
		}
		server, err := getDNSServerOptions(DNSHopTag, remoteAddr, hopResolver, OutboundSelectTag)
		if err != nil {
			return err
		}
		hopServers = append(hopServers, *server)
		if hopResolver != "" {
			// that server's own name, and nothing else
			google, err := getDNSServerOptions(viaProfileResolver, remoteViaProfileServers[0].address, "", OutboundSelectTag)
			if err != nil {
				return err
			}
			hopServers = append(hopServers, *google)
		}
	}
	for _, fallback := range viaProfileServers {
		server, err := getDNSServerOptions(DNSRemoteViaProfileTag+"-"+fallback.name, fallback.address, viaProfileResolver, OutboundSelectTag)
		if err != nil {
			return err
		}
		remoteMembers = append(remoteMembers, *server)
		group := remoteGroup.Options.(*option.GroupDNSServerOptions)
		group.Servers = append(group.Servers, server.Tag)
	}
	// not behind extra security: the DoH servers go past the hop, so they stay the last ones there
	if hasDNSTunnel(options) && OutboundMainDetour == OutboundSelectTag {
		group := remoteGroup.Options.(*option.GroupDNSServerOptions)
		group.Servers = dnsTunnelOrder(group.Servers, remoteAddr)
	}
	directGroup, directMembers, err := getDNSGroupOptions(DNSMultiDirectTag, *direct_dns, directAddr, DNSLocalTag, false, func(address string) string {
		if strings.HasPrefix(address, "udp://") {
			return ""
		}
		return OutboundDirectFragmentTag
	})
	if err != nil {
		return err
	}
	directServers := directGroup.Options.(*option.GroupDNSServerOptions).Servers
	if asksSystemDNSLast(opt, C.IsLinux && !C.IsAndroid) {
		group := directGroup.Options.(*option.GroupDNSServerOptions)
		group.Servers = append(slices.Clone(directServers), DNSLocalTag)
		// never ahead of the others because it answered once, and its answers, which can be forged (a
		// filter, a hotel's login page), go by themselves: the cache keeps the others' for the whole run
		group.LastResort = []string{DNSLocalTag}
		group.LastResortTTL = badoption.Duration(systemDNSAnswerTTL)
	}
	// A test of a proxy that is an IP tunnel (OpenVPN, WireGuard, ...) looks the test host up here,
	// not at the proxy's exit. By the direct servers alone, a network that blocks them failed the
	// test of a tunnel that worked (hiddify-app#3060). All are asked at once, as a test has only
	// seconds: the direct ones, which need no proxy, and the remote ones, through the main proxy and
	// through the profile alone, past an extra security hop that is not up.
	// The system resolver is left out: asked at once with the others, a forged answer of the network
	// would come first.
	testTags := append(slices.Clone(directServers), DNSRemoteTag)
	if !opt.RemoteDnsOnly { // there is no such server then
		testTags = append(testTags, viaProfileResolver)
	}
	testGroup := option.DNSServerOptions{
		Tag:  DNSTestTag,
		Type: C.DNSTypeGroup,
		Options: &option.GroupDNSServerOptions{
			Servers:      testTags,
			Mode:         C.DNSGroupModeParallel,
			IgnoreRanges: dnsGroupIgnoreRanges,
		},
	}
	// block_dns, err := getDNSServerOptions(DNSBlockTag, "rcode://name_error", "", "")
	// if err != nil {
	// 	return err
	// }

	// multi_dns_direct, err := getMultiDnsServerOptions(DNSMultiDirectTag, DnsDirectTags, false)
	// if err != nil {
	// 	return err
	// }

	// multi_dns_remote, err := getMultiDnsServerOptions(DNSMultiRemoteTag, DnsRemoteTags, true)
	// if err != nil {
	// 	return err
	// }

	dnsOptions := option.DNSOptions{
		RawDNSOptions: option.RawDNSOptions{
			DNSClientOptions: option.DNSClientOptions{
				IndependentCache: opt.IndependentDNSCache && !C.IsIos,
				DisableExpire:    true,
			},
			Final: DNSMultiRemoteTag,

			Servers: []option.DNSServerOptions{
				*static_dns,
				*remote_dns,
				*remote_dns_fallback,
				*trick_dns,
				*direct_dns,
				*local_dns,
				*remote_no_warp_dns,
				*remoteGroup,
				*directGroup,
				testGroup,
				// *multi_dns_direct,
				// *multi_dns_remote,
				// *block_dns,
			},
			Rules: []option.DNSRule{},
		},
	}
	if opt.EnableFakeDNS {
		inet4Range := badoption.Prefix(FakeIPRanges[0])
		inet6Range := badoption.Prefix(FakeIPRanges[1])
		dnsOptions.Servers = append(dnsOptions.Servers, option.DNSServerOptions{
			Tag:  DNSFakeTag,
			Type: C.DNSTypeFakeIP,
			Options: &option.FakeIPDNSServerOptions{
				Inet4Range: &inet4Range,
				Inet6Range: &inet6Range,
			},
		})
	}
	dnsOptions.Servers = append(dnsOptions.Servers, remoteMembers...)
	dnsOptions.Servers = append(dnsOptions.Servers, directMembers...)
	dnsOptions.Servers = append(dnsOptions.Servers, hopServers...)
	if tag := tailnetTag(options.Endpoints); tag != "" {
		dnsOptions.Servers = append(dnsOptions.Servers, tailnetDNSServer(tag))
	}
	options.DNS = &dnsOptions

	// options.DNS.StaticIPs["time.apple.com"] = []string{"time.g.aaplimg.com", "time.apple.com"}
	// options.DNS.StaticIPs["ipinfo.io"] = []string{"ipinfo.io"}
	// options.DNS.StaticIPs["dns.cloudflare.com"] = []string{"www.speedtest.net", "cloudflare.com"}
	// options.DNS.StaticIPs["ipwho.is"] = []string{"ipwho.is"}
	// options.DNS.StaticIPs["api.my-ip.io"] = []string{"api.my-ip.io"}
	// options.DNS.StaticIPs["myip.expert"] = []string{"myip.expert"}
	// options.DNS.StaticIPs["ip-api.com"] = []string{"ip-api.com"}
	// options.DNS.StaticIPs["freeipapi.com"] = []string{"www.speedtest.net", "cloudflare.com"}
	// options.DNS.StaticIPs["reallyfreegeoip.org"] = []string{"www.speedtest.net", "cloudflare.com"}
	// options.DNS.StaticIPs["ipapi.co"] = []string{"www.speedtest.net", "cloudflare.com"}
	// options.DNS.StaticIPs["api.ip.sb"] = []string{"www.speedtest.net", "cloudflare.com"}
	return nil
}

// systemDNSAnswerTTL is after how long an answer of the system resolver is asked for again, when the direct
// group had to ask it. It is used meanwhile: while the other servers are blocked, their silence costs the
// connections nothing.
const systemDNSAnswerTTL = 5 * time.Minute

// asksSystemDNSLast says whether the direct DNS group ends with the system resolver. The names of the
// proxies' servers are looked up by that group alone, so on a network that blocks both the user's
// direct server and the public fallback no proxy connected, while the network's own DNS worked
// (hiddify-app#3081). It is the last one asked: the network may forge its answers.
//
// Not on desktop Linux with a TUN: there resolv.conf names systemd-resolved, which sends the query
// back into our own TUN. The answer is a fake IP, which the core would keep as the proxy's address.
// (Ignoring the fake ranges in the group is no way out: a router that runs a proxy with fake IPs of
// its own answers from the same range, and there they work.) Android asks the network under the VPN,
// Windows and macOS the physical interface's servers.
func asksSystemDNSLast(opt *HiddifyOptions, desktopLinux bool) bool {
	if getDnsAddress(opt.DirectDnsAddress) == C.DNSTypeLocal {
		return false // it is the first one already
	}
	return !(desktopLinux && opt.EnableTun)
}

// resolvesHopByItself says whether the name of the extra security hop needs a server of its own. With
// remote-dns-only the remote group has none that goes past the hop: when the profile's proxy is an IP
// tunnel (WireGuard, OpenVPN, ...), which looks names up here, the hop waited for itself for good.
func resolvesHopByItself(opt *HiddifyOptions) bool {
	return opt.RemoteDnsOnly && opt.ChainStatus == ChainStatusExtraSecurity
}

// extraSecurityHopRule has the names of the hop's servers looked up past the hop.
func extraSecurityHopRule(options *option.Options, hopt *HiddifyOptions) (option.DefaultDNSRule, bool) {
	if !resolvesHopByItself(hopt) {
		return option.DefaultDNSRule{}, false
	}
	var names []string
	add := func(server string) {
		host, _ := getHostnameIfNotIP(server)
		if host = strings.ToLower(host); host != "" && !slices.Contains(names, host) {
			names = append(names, host)
		}
	}
	addServer := func(tag string, options any) {
		if !IsChainExtraSecurityTag(tag) {
			return
		}
		switch options := options.(type) {
		case *option.WARPEndpointOptions:
			add(options.Server)
		case *option.WireGuardEndpointOptions:
			for _, peer := range options.Peers {
				add(peer.Address)
			}
		case *option.OpenVPNClientEndpointOptions:
			add(options.Server)
			for _, server := range options.Servers {
				add(server.Server)
			}
		case option.ServerOptionsWrapper:
			add(options.TakeServerOptions().Server)
		}
	}
	for _, outbound := range options.Outbounds {
		addServer(outbound.Tag, outbound.Options)
	}
	for _, endpoint := range options.Endpoints {
		addServer(endpoint.Tag, endpoint.Options)
	}
	if len(names) == 0 {
		return option.DefaultDNSRule{}, false
	}
	sort.Strings(names) // the same settings must build the same config
	return option.DefaultDNSRule{
		RawDefaultDNSRule: option.RawDefaultDNSRule{Domain: names},
		DNSRuleAction: option.DNSRuleAction{
			Action: C.RuleActionTypeRoute,
			RouteOptions: option.DNSRouteActionOptions{
				Server: DNSHopTag,
				AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
					Strategy: dnsStrategy(hopt.RemoteDnsDomainStrategy, hopt.IPv6Mode),
				},
			},
		},
	}, true
}

func getAllOutboundsOptions(options *option.Options) []any {
	outbounds := []any{}
	for _, o := range options.Outbounds {
		outbounds = append(outbounds, o.Options)
	}
	for _, o := range options.Endpoints {
		outbounds = append(outbounds, o.Options)
	}
	return outbounds
}
func addForceDirect(options *option.Options, hopt *HiddifyOptions) ([]option.DefaultDNSRule, error) {
	dnsMap := make(map[string]string)
	// outbounds := getAllOutboundsOptions(options)

	// for _, outbound := range outbounds {
	// 	// fmt.Println("out", outbound)
	// 	if server, ok := outbound.(option.ServerOptionsWrapper); ok {
	// 		serverDomain := server.TakeServerOptions().Server
	// 		detour := OutboundDirectTag
	// 		if dialer, ok := outbound.(option.DialerOptionsWrapper); ok {
	// 			if server_detour := dialer.TakeDialerOptions().Detour; server_detour != "" {
	// 				detour = server_detour
	// 			}
	// 		}
	// 		fmt.Println("serverDomain", serverDomain, "detour", detour)

	// 		if host, err := getHostnameIfNotIP(serverDomain); err == nil && host != "" {
	// 			fmt.Println("serverDomain", serverDomain, "host", host, "detour", detour)
	// 			if _, ok := dnsMap[host]; !ok || detour == OutboundDirectTag {
	// 				dnsMap[host] = detour
	// 			}
	// 		}
	// 	}
	// }

	// // dnsMap[]
	forceDirectRules := []option.DefaultDNSRule{}
	// if len(dnsMap) > 0 {
	// 	unique_dns_detours := make(map[string]bool)
	// 	for _, detour := range dnsMap {
	// 		unique_dns_detours[detour] = true
	// 	}

	// 	for detour := range unique_dns_detours {
	// 		domains := []string{}
	// 		for domain, d := range dnsMap {
	// 			if d == detour {
	// 				domains = append(domains, domain)
	// 			}
	// 		}
	// 		if len(domains) == 0 {
	// 			continue
	// 		}
	// 		dns_detour := DNSMultiDirectTag
	// 		if detour != OutboundDirectTag {
	// 			dns_detour = "dns-" + detour
	// 			remote_dns, err := getDNSServerOptions(dns_detour, hopt.RemoteDnsAddress, DNSDirectTag, detour)
	// 			if err != nil {
	// 				return nil, err
	// 			}
	// 			options.DNS.Servers = append(options.DNS.Servers, *remote_dns)

	// 		}

	// 		forceDirectRules = append(forceDirectRules,
	// 			option.DefaultDNSRule{
	// 				RawDefaultDNSRule: option.RawDefaultDNSRule{
	// 					Domain: domains,
	// 				},
	// 				DNSRuleAction: option.DNSRuleAction{
	// 					Action: C.RuleActionTypeRoute,
	// 					RouteOptions: option.DNSRouteActionOptions{
	// 						Server:         dns_detour,
	// 						BypassIfFailed: false,
	// 					},
	// 				},
	// 			},
	// 		)
	// 	}
	// }

	forceDirectRules = append(forceDirectRules,
		option.DefaultDNSRule{
			RawDefaultDNSRule: option.RawDefaultDNSRule{
				Domain: []string{"api.cloudflareclient.com"},
			},
			DNSRuleAction: option.DNSRuleAction{
				Action: C.RuleActionTypeRoute,
				RouteOptions: option.DNSRouteActionOptions{
					Server: DNSRemoteNoWarpTag,
					AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
						Strategy:       dnsStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
						BypassIfFailed: false,
						RewriteTTL:     &DEFAULT_DNS_TTL,
					},
				},
			},
		},
	)

	dnsMap["api.cloudflareclient.com"] = ""
	for _, url := range hopt.ConnectionTestUrls { //To avoid dns bug when using urltest
		if host, err := getHostnameIfNotIP(url); err == nil {
			dnsMap[host] = ""
		}
	}
	// for _, d := range ipinfo.GetAllIPCheckerDomainsDomains() {
	// 	dnsMap[d] = ""
	// }
	domains := []string{}
	for domain := range dnsMap {
		domains = append(domains, domain)
	}
	// stable order: the same settings must build the same config (hot reload compares them)
	sort.Strings(domains)
	if len(domains) > 0 {
		forceDirectRules = append(forceDirectRules,
			option.DefaultDNSRule{
				RawDefaultDNSRule: option.RawDefaultDNSRule{
					Domain: domains,
				},
				DNSRuleAction: option.DNSRuleAction{
					Action: C.RuleActionTypeRoute,
					RouteOptions: option.DNSRouteActionOptions{
						Server: DNSTestTag,
						AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
							Strategy:       dnsStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
							RewriteTTL:     &DEFAULT_DNS_TTL,
							BypassIfFailed: false,
						},
					},
				},
			},
		)
		// forceDirectRules = append(forceDirectRules,
		// 	option.DefaultDNSRule{
		// 		RawDefaultDNSRule: option.RawDefaultDNSRule{
		// 			Domain: domains,
		// 		},
		// 		DNSRuleAction: option.DNSRuleAction{
		// 			Action: C.RuleActionTypeRoute,
		// 			RouteOptions: option.DNSRouteActionOptions{
		// 				Server:         DNSTricksDirectTag,
		// 				Strategy:       dnsStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
		// 				BypassIfFailed: false,
		// 			},
		// 		},
		// 	},
		// )
		// forceDirectRules = append(forceDirectRules,
		// 	option.DefaultDNSRule{
		// 		RawDefaultDNSRule: option.RawDefaultDNSRule{
		// 			Domain: domains,
		// 		},
		// 		DNSRuleAction: option.DNSRuleAction{
		// 			Action: C.RuleActionTypeRoute,
		// 			RouteOptions: option.DNSRouteActionOptions{
		// 				Server:         DNSLocalTag,
		// 				Strategy:       dnsStrategy(hopt.DirectDnsDomainStrategy, hopt.IPv6Mode),
		// 				BypassIfFailed: false,
		// 			},
		// 		},
		// 	},
		// )
	}
	if rule, needed := extraSecurityHopRule(options, hopt); needed {
		forceDirectRules = append(forceDirectRules, rule)
	}
	return forceDirectRules, nil

}

// dnsGroupIgnoreRanges: answers in these ranges count as failures, so the group tries the next
// server. They are the addresses Iran's DNS injection answers with, for A and for AAAA. With
// only the IPv4 one, a filtered domain that has no AAAA record resolved to the injected IPv6
// address alone, and a WireGuard peer given by that domain was sent there for good.
var dnsGroupIgnoreRanges = []badoption.Prefix{
	badoption.Prefix(netip.MustParsePrefix("10.10.34.0/24")),
	badoption.Prefix(netip.MustParsePrefix("2001:4188:2:600:10:10:34:0/120")),
}

// dnsGroupAddresses lists the group members in order: the selected address, its TCP and TLS variants,
// then a fallback resolver (8.8.8.8, or 1.1.1.1 when the selection already is 8.8.8.8) over UDP, TCP and TLS.
func dnsGroupAddresses(selected string) []string {
	if selected != "local" && selected != "fakeip" {
		selected = getDnsAddress(selected)
	}
	host := ""
	if u, err := url.Parse(selected); err == nil {
		switch u.Scheme {
		case C.DNSTypeUDP, C.DNSTypeTCP, C.DNSTypeTLS, C.DNSTypeHTTPS, C.DNSTypeHTTP3, C.DNSTypeQUIC:
			host = u.Hostname()
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	fallback := "8.8.8.8"
	if host == fallback {
		fallback = "1.1.1.1"
	}
	// the selected server, then every transport of its host, so a tcp:// or tls:// selection
	// keeps its plain UDP twin as the next thing to try: a proxy that refuses TCP 53 and drops
	// TLS 853 used to leave only the fallback host's UDP, four failures down the list
	candidates := []string{selected}
	if host != "" {
		candidates = append(candidates, "udp://"+host, "tcp://"+host, "tls://"+host)
	}
	candidates = append(candidates, "udp://"+fallback, "tcp://"+fallback, "tls://"+fallback)
	var addresses []string
	for _, candidate := range candidates {
		if !slices.Contains(addresses, candidate) {
			addresses = append(addresses, candidate)
		}
	}
	return addresses
}

// tcpBeforeUDP moves each host's TCP address in front of its UDP address, so a group tries TCP first
// and falls back to UDP.
// tcpFirstOrder puts every TCP server first, then UDP, then TLS, each host in its listed order
// within a transport. A UDP query through a blocked proxy only times out, where a TCP connection
// is refused at once, so UDP goes after TCP; TLS, a TCP port a proxy's exit blocks more often
// than 53, goes last. DoH and the system resolver count as TCP: they fail as fast. The selected
// server keeps the front of its transport.
func tcpFirstOrder(addresses []string) []string {
	rank := func(address string) int {
		switch {
		case strings.HasPrefix(address, "udp://"), strings.HasPrefix(address, "h3://"), strings.HasPrefix(address, "quic://"):
			return 1
		case strings.HasPrefix(address, "tls://"):
			return 2
		}
		return 0
	}
	out := slices.Clone(addresses)
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

// hasDNSTunnel says whether a proxy of the profile is a DNS tunnel (Soar, DNSTT, MasterDNS), or dials
// through one, which is an outbound of the config then.
func hasDNSTunnel(options *option.Options) bool {
	return slices.ContainsFunc(options.Outbounds, func(outbound option.Outbound) bool {
		return C.IsDNSTunnel(outbound.Type)
	})
}

// dnsTunnelOrder puts the DoH servers of the remote group right behind its first server, which is the
// user's own, or its TCP twin when that is a UDP one. A DNS tunnel carries a few kilobytes a second, and
// a Soar server reaches no port but 80 and 443 unless it was told to: the servers on 53 and 853 between
// the user's and the first DoH were asked in vain, and what they took of the tunnel left nothing to the
// DoH (hiddify-app#3136). DoH goes through every proxy that opens web sites, so the profile's other
// proxies lose nothing.
//
// Of the DoH servers, the one at the host the user chose for plain DNS comes first, and the one given
// by name, one more lookup, after those given by address.
func dnsTunnelOrder(servers []string, remoteAddr string) []string {
	host := func(address string) string {
		u, err := url.Parse(address)
		if err != nil {
			return ""
		}
		return u.Hostname()
	}
	rank := func(address string) int {
		_, notAddress := netip.ParseAddr(host(address))
		switch {
		case host(address) == host(remoteAddr) && strings.HasPrefix(remoteAddr, "https://"):
			return 3 // the user's own server, asked already
		case host(address) == host(remoteAddr):
			return 0
		case notAddress == nil:
			return 1
		}
		return 2
	}
	doh := slices.Clone(remoteViaProfileServers)
	slices.SortStableFunc(doh, func(a, b struct{ name, address string }) int {
		return rank(a.address) - rank(b.address)
	})
	order := servers[:1:1]
	for _, server := range doh {
		if tag := DNSRemoteViaProfileTag + "-" + server.name; slices.Contains(servers, tag) {
			order = append(order, tag)
		}
	}
	for _, server := range servers {
		if !slices.Contains(order, server) {
			order = append(order, server)
		}
	}
	return order
}

// getDNSGroupOptions builds a sequential DNS group: the already built selected server and a member
// per remaining address of dnsGroupAddresses, in that order, or with every TCP server first, then
// UDP, then TLS, when [tcpFirst].
func getDNSGroupOptions(tag string, selected option.DNSServerOptions, selectedAddress, domainResolver string, tcpFirst bool, detour func(address string) string) (*option.DNSServerOptions, []option.DNSServerOptions, error) {
	addresses := dnsGroupAddresses(selectedAddress)
	ordered := addresses
	if tcpFirst {
		ordered = tcpFirstOrder(addresses)
	}
	var members []string
	var servers []option.DNSServerOptions
	for _, address := range ordered {
		if address == addresses[0] {
			members = append(members, selected.Tag)
			continue
		}
		server, err := getDNSServerOptions(fmt.Sprint(tag, "-", len(servers)+1), address, domainResolver, detour(address))
		if err != nil {
			return nil, nil, E.Cause(err, "dns group ", tag, ": ", address)
		}
		members = append(members, server.Tag)
		servers = append(servers, *server)
	}
	return &option.DNSServerOptions{
		Tag:  tag,
		Type: C.DNSTypeGroup,
		Options: &option.GroupDNSServerOptions{
			Servers:      members,
			Mode:         C.DNSGroupModeSequential,
			IgnoreRanges: dnsGroupIgnoreRanges,
		},
	}, servers, nil
}

func getDNSServerOptions(tag string, dnsurl string, domain_resolver string, detour string) (*option.DNSServerOptions, error) {
	serverURL, _ := url.Parse(dnsurl)
	var serverType string
	if serverURL != nil && serverURL.Scheme != "" {
		serverType = serverURL.Scheme
	} else {
		switch dnsurl {
		case "local", "fakeip":
			serverType = dnsurl
		default:
			serverType = C.DNSTypeUDP
		}
	}
	if res, _ := getHostnameIfNotIP(dnsurl); res == "" {
		domain_resolver = ""
	}
	remoteOptions := option.RemoteDNSServerOptions{
		RawLocalDNSServerOptions: option.RawLocalDNSServerOptions{
			DialerOptions: option.DialerOptions{
				Detour: option.OutboundReference{Tag: dialDetour(detour)},
				AbstractDialerOptions: option.AbstractDialerOptions{
					DomainResolver: &option.DomainResolveOptions{
						Server:   domain_resolver,
						Strategy: option.DomainStrategy(C.DomainStrategyPreferIPv4),
					},
				},
			},
		},
	}
	o := option.DNSServerOptions{
		Tag: tag,
	}
	switch serverType {
	case C.DNSTypeLocal:
		o.Type = C.DNSTypeLocal
		o.Options = &option.LocalDNSServerOptions{
			RawLocalDNSServerOptions: remoteOptions.RawLocalDNSServerOptions,
			PreferGo:                 true,
		}
	case C.DNSTypeUDP:
		o.Type = C.DNSTypeUDP
		o.Options = &remoteOptions
		var serverAddr M.Socksaddr
		if serverURL == nil || serverURL.Scheme == "" {
			serverAddr = M.ParseSocksaddr(dnsurl)
		} else {
			serverAddr = M.ParseSocksaddr(serverURL.Host)
		}
		if !serverAddr.IsValid() {
			return nil, E.New("invalid server address")
		}
		remoteOptions.Server = serverAddr.AddrString()
		if serverAddr.Port != 0 && serverAddr.Port != 53 {
			remoteOptions.ServerPort = serverAddr.Port
		}
		remoteOptions.ConnectTimeout = badoption.Duration(5 * time.Second)
		remoteOptions.DisableTCPKeepAlive = true
	case C.DNSTypeTCP:
		o.Type = C.DNSTypeTCP
		o.Options = &remoteOptions
		if serverURL == nil {
			return nil, E.New("invalid server address")
		}
		serverAddr := M.ParseSocksaddr(serverURL.Host)
		if !serverAddr.IsValid() {
			return nil, E.New("invalid server address")
		}
		remoteOptions.Server = serverAddr.AddrString()
		if serverAddr.Port != 0 && serverAddr.Port != 53 {
			remoteOptions.ServerPort = serverAddr.Port
		}
	case C.DNSTypeTLS, C.DNSTypeQUIC:
		o.Type = serverType
		if serverURL == nil {
			return nil, E.New("invalid server address")
		}
		serverAddr := M.ParseSocksaddr(serverURL.Host)
		if !serverAddr.IsValid() {
			return nil, E.New("invalid server address")
		}
		remoteOptions.Server = serverAddr.AddrString()
		if serverAddr.Port != 0 && serverAddr.Port != 853 {
			remoteOptions.ServerPort = serverAddr.Port
		}
		o.Options = &option.RemoteTLSDNSServerOptions{
			RemoteDNSServerOptions: remoteOptions,
		}
	case C.DNSTypeHTTPS, C.DNSTypeHTTP3:
		o.Type = serverType
		httpsOptions := option.RemoteHTTPSDNSServerOptions{
			RemoteTLSDNSServerOptions: option.RemoteTLSDNSServerOptions{
				RemoteDNSServerOptions: remoteOptions,
			},
		}
		o.Options = &httpsOptions
		if serverURL == nil {
			return nil, E.New("invalid server address")
		}
		serverAddr := M.ParseSocksaddr(serverURL.Host)
		if !serverAddr.IsValid() {
			return nil, E.New("invalid server address")
		}
		httpsOptions.Server = serverAddr.AddrString()
		if serverAddr.Port != 0 && serverAddr.Port != 443 {
			httpsOptions.ServerPort = serverAddr.Port
		}
		if serverURL.Path != "/dns-query" {
			httpsOptions.Path = serverURL.Path
		}
		httpsOptions.TLS = &option.OutboundTLSOptions{
			Enabled: true,
		}
		if strings.Contains(dnsurl, "#fragment=") {

			httpsOptions.TLS.Fragment = C.TLSFragmentRecord // the old fragment + record_fragment pair is one method now

			splt := strings.Split(dnsurl, "#fragment=")
			data := splt[len(splt)-1]
			if delay, err := strconv.Atoi(data); err == nil && delay >= 0 {
				httpsOptions.TLS.FragmentFallbackDelay = badoption.Duration(time.Duration(delay) * time.Millisecond)
			} else {
				// httpsOptions.TLS.FragmentFallbackDelay = badoption.Duration(30 * time.Millisecond)
			}

		}
	// case "rcode":
	// 	var rcode int
	// 	if serverURL == nil {
	// 		return nil, E.New("invalid server address")
	// 	}
	// 	switch serverURL.Host {
	// 	case "success":
	// 		rcode = dnscode.RcodeSuccess
	// 	case "format_error":
	// 		rcode = dnscode.RcodeFormatError
	// 	case "server_failure":
	// 		rcode = dnscode.RcodeServerFailure
	// 	case "name_error":
	// 		rcode = dnscode.RcodeNameError
	// 	case "not_implemented":
	// 		rcode = dnscode.RcodeNotImplemented
	// 	case "refused":
	// 		rcode = dnscode.RcodeRefused
	// 	default:
	// 		return nil, E.New("unknown rcode: ", serverURL.Host)
	// 	}
	// 	o.Type = C.DNSTypeLegacyRcode
	// 	o.Options = rcode
	case C.DNSTypeDHCP:
		o.Type = C.DNSTypeDHCP
		dhcpOptions := option.DHCPDNSServerOptions{}
		if serverURL == nil {
			return nil, E.New("invalid server address")
		}
		if serverURL.Host != "" && serverURL.Host != "auto" {
			dhcpOptions.Interface = serverURL.Host
		}
		o.Options = &dhcpOptions
	case C.DNSTypeFakeIP:
		o.Type = C.DNSTypeFakeIP
		fakeipOptions := option.FakeIPDNSServerOptions{}
		// if legacyOptions, loaded := ctx.Value((*option.LegacyDNSFakeIPOptions)(nil)).(*option.LegacyDNSFakeIPOptions); loaded {
		// 	fakeipOptions.Inet4Range = legacyOptions.Inet4Range
		// 	fakeipOptions.Inet6Range = legacyOptions.Inet6Range
		// }
		o.Options = &fakeipOptions
	default:
		return nil, E.New("unsupported DNS server scheme: ", serverType)

	}
	return &o, nil
}

func getStaticDNSServerOptions(tag string, staticIps *map[string][]string) (*option.DNSServerOptions, error) {
	domain_ips := badjson.TypedMap[string, badoption.Listable[netip.Addr]]{}
	for domain, ips := range *staticIps {
		ipsConverted := make([]netip.Addr, 0, len(ips))
		for _, ip := range ips {
			addr, err := netip.ParseAddr(ip)
			if err != nil {
				return nil, err
			}
			ipsConverted = append(ipsConverted, addr)
		}
		domain_ips.Put(domain, ipsConverted)
	}
	o := option.DNSServerOptions{
		Tag:  tag,
		Type: C.DNSTypeHosts,
		Options: &option.HostsDNSServerOptions{
			Predefined: &domain_ips,
		},
	}
	return &o, nil
}
func getMultiDnsServerOptions(tag string, servers []string, parallel bool) (*option.DNSServerOptions, error) {
	o := option.DNSServerOptions{
		Tag:  tag,
		Type: C.DNSTypeMulti,
		Options: &option.MultiDNSServerOptions{
			Servers:      servers,
			Parallel:     parallel,
			IgnoreRanges: dnsGroupIgnoreRanges,
		},
	}
	return &o, nil
}
