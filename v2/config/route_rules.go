package config

import (
	"crypto/sha256"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	"google.golang.org/protobuf/encoding/protojson"
)

// RouteRuleOptions is the app's rule list ("route-rule"), sent as the proto3 JSON of RouteRule.
type RouteRuleOptions struct {
	*RouteRule
}

func (r *RouteRuleOptions) UnmarshalJSON(content []byte) error {
	routeRule := &RouteRule{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(content, routeRule); err != nil {
		return fmt.Errorf("route-rule: %w", err)
	}
	r.RouteRule = routeRule
	return nil
}

func (r RouteRuleOptions) MarshalJSON() ([]byte, error) {
	if r.RouteRule == nil {
		return []byte("null"), nil
	}
	return protojson.Marshal(r.RouteRule)
}

// appRouteRules turns the app's enabled rules, in their order, into route rules, DNS rules and the
// remote rule-sets they use. A rule-set URL may hold "{region}"; it is dropped while the region is
// unset or "other", and a rule left without any condition is dropped too (it would match everything).
// A proxy rule with a proxy filter gets a group of the proxies it picks (outbounds), or that proxy
// itself when it picks only one (proxyTargets).
type appRouteRules struct {
	region    string
	fakeDNS   bool
	blockQuic bool
	hopt      *HiddifyOptions
	proxies   []string // the select group's proxies, which a proxy filter picks from
	// with the extra security chain all proxied traffic must enter its hop, so no filter applies
	chained bool

	routeRules []option.Rule
	dnsRules   []option.DefaultDNSRule
	dnsServers []option.DNSServerOptions
	// how many of dnsRules, from the first, end with the last one that no other server may answer
	// for: a proxy_dns, or the refusal of an unavailable filter (see clientDNSRules)
	exclusiveDNS int
	ruleSets     []option.RuleSet
	outbounds    []option.Outbound
	tagByURL     map[string]string
	usedTags     map[string]bool
	tagByFilter  map[string]string
	takenTags    map[string]bool // the config's outbound and endpoint tags

	// where the proxy filters send their rules' traffic, each once: their groups, and the proxies
	// a filter picked alone
	proxyTargets   []string
	protectedGroup bool
}

// buildAppRouteRules builds the app's rules for the config built so far (options), whose
// selectable proxies a proxy filter picks from.
func buildAppRouteRules(hopt *HiddifyOptions, options *option.Options) (*appRouteRules, error) {
	b := &appRouteRules{
		region:      hopt.Region,
		fakeDNS:     hopt.EnableFakeDNS,
		blockQuic:   hopt.BlockQuic,
		hopt:        hopt,
		proxies:     selectableProxies(options),
		chained:     hopt.ChainStatus == ChainStatusExtraSecurity,
		tagByURL:    map[string]string{},
		usedTags:    map[string]bool{},
		tagByFilter: map[string]string{},
		takenTags:   map[string]bool{},
	}
	for _, out := range options.Outbounds {
		b.takenTags[out.Tag] = true
	}
	for _, end := range options.Endpoints {
		b.takenTags[end.Tag] = true
	}
	if hopt.RouteRule == nil || hopt.RouteRule.RouteRule == nil {
		return b, nil
	}
	for _, rule := range sortedRules(hopt.RouteRule.GetRules()) {
		if rule.GetEnabled() {
			var proxy string
			if rule.GetProxyDns() != "" {
				proxy = b.proxyOutbound(rule.GetProxyFilter())
			}
			server, err := b.proxyDNS(rule, proxy)
			if err != nil {
				return nil, fmt.Errorf("route rule %d proxy_dns: %w", rule.GetListOrder(), err)
			}
			b.add(rule, proxy, server)
		}
	}
	return b, nil
}

// prefixables parses the CIDRs of a rule: sing-box takes them as prefixes, and a bare address is a
// host route. An entry that is neither is dropped, so a mistyped address does not stop the core;
// a rule left with no condition is dropped with it (see hasCondition), never made to match all.
func prefixables(items []string) badoption.Listable[*badoption.Prefixable] {
	var prefixes badoption.Listable[*badoption.Prefixable]
	for _, item := range items {
		item = strings.TrimSpace(item)
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			addr, addrErr := netip.ParseAddr(item)
			if addrErr != nil {
				continue
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		parsed := badoption.Prefixable(prefix)
		prefixes = append(prefixes, &parsed)
	}
	return prefixes
}

// quicOnly narrows a rule's conditions to its QUIC traffic; false when the rule matches protocols
// that leave QUIC out.
func quicOnly(raw option.RawDefaultRule) (option.RawDefaultRule, bool) {
	if len(raw.Protocol) > 0 && !slices.Contains(raw.Protocol, C.ProtocolQUIC) {
		return raw, false
	}
	if len(raw.Network) > 0 && !slices.Contains(raw.Network, "udp") {
		return raw, false
	}
	raw.Protocol = []string{C.ProtocolQUIC}
	return raw, true
}

// rejectQuicRule rejects the QUIC that raw matches (block-quic). The reject answers at once, an
// ICMP unreachable, so an app falls back to TCP without waiting; never a drop, which sing-box
// otherwise turns a frequent reject into and which leaves the app waiting for QUIC to time out.
func rejectQuicRule(raw option.RawDefaultRule) option.Rule {
	return option.Rule{
		Type: C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{
			RawDefaultRule: raw,
			RuleAction: option.RuleAction{
				Action:        C.RuleActionTypeReject,
				RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
			},
		},
	}
}

func sortedRules(rules []*Rule) []*Rule {
	sorted := append([]*Rule(nil), rules...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j].GetListOrder() < sorted[j-1].GetListOrder(); j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	return sorted
}

// proxyDNS returns the tag of the DNS server that answers a proxy rule's names: the shared remote
// group, or with proxy_dns that server alone, through the proxy that carries the rule's traffic; ""
// when the filter leaves no such proxy, and the rule is then blocked. The server's name would itself
// need a lookup outside this rule, so only a literal address is taken.
//
// A setting that could not hold is an error, never a rule that quietly asks another server. The
// conditions a DNS query can not be matched on are refused for that reason, the app's among them: on
// a desktop the query usually comes from the system's resolver, not from the app that asked.
func (b *appRouteRules) proxyDNS(rule *Rule, proxy string) (string, error) {
	if rule.GetProxyDns() == "" {
		return DNSMultiRemoteTag, nil
	}
	if rule.GetOutbound() != Outbound_proxy || strings.TrimSpace(rule.GetProxyFilter()) == "" || b.fakeDNS {
		return "", fmt.Errorf("requires a proxy filter and fake DNS off")
	}
	if len(rule.GetDomains())+len(rule.GetDomainSuffixes())+len(rule.GetDomainKeywords())+len(rule.GetDomainRegexes()) == 0 ||
		rule.GetNetwork() != Network_all || len(rule.GetProtocols())+len(rule.GetPortRanges())+len(rule.GetSourcePortRanges())+len(rule.GetIpCidrs())+len(rule.GetSourceIpCidrs())+len(rule.GetRuleSets())+
		len(rule.GetProcessNames())+len(rule.GetProcessPaths())+len(rule.GetPackageNames()) != 0 {
		return "", fmt.Errorf("requires a domain rule without network, protocol, port, IP, rule-set, process or package conditions")
	}
	// The DNS transport takes the decoded path. An escaped slash would change the endpoint.
	address := getDnsAddress(rule.GetProxyDns())
	u, err := url.Parse(address)
	if err != nil || strings.Contains(address, "%") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("invalid resolver address")
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || ip.Zone() != "" {
		return "", fmt.Errorf("requires a literal IP address")
	}
	switch u.Scheme {
	case C.DNSTypeHTTPS, C.DNSTypeHTTP3:
	case C.DNSTypeTCP, C.DNSTypeUDP, C.DNSTypeTLS, C.DNSTypeQUIC:
		if u.Path != "" {
			return "", fmt.Errorf("only HTTPS and HTTP/3 accept a path")
		}
	default:
		return "", fmt.Errorf("unsupported resolver type")
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return "", fmt.Errorf("invalid resolver port")
		}
	}
	if proxy == b.hopt.mainDetour() {
		return "", nil
	}
	// The DNS cache is keyed by transport tag. Reordering the rules must
	// neither mix two resolvers' answers nor open duplicate connections.
	sum := sha256.Sum256([]byte(proxy + "\x00" + address))
	tag := fmt.Sprintf("dns-rule-%x", sum[:16])
	for _, server := range b.dnsServers {
		if server.Tag == tag {
			return tag, nil
		}
	}
	server, err := getDNSServerOptions(tag, address, "", proxy)
	if err != nil {
		return "", err
	}
	b.dnsServers = append(b.dnsServers, *server)
	return tag, nil
}

func (b *appRouteRules) add(rule *Rule, proxy, server string) {
	var ruleSets, dnsRuleSets []string
	for _, url := range rule.GetRuleSets() {
		tag, ok := b.ruleSet(url)
		if !ok {
			continue
		}
		ruleSets = append(ruleSets, tag)
		// IP rule-sets mean nothing to a DNS query
		if !strings.HasPrefix(tag, "geoip-") {
			dnsRuleSets = append(dnsRuleSets, tag)
		}
	}
	ports, portRanges := splitPorts(rule.GetPortRanges())
	sourcePorts, sourcePortRanges := splitPorts(rule.GetSourcePortRanges())
	raw := option.RawDefaultRule{
		Domain:          rule.GetDomains(),
		DomainSuffix:    rule.GetDomainSuffixes(),
		DomainKeyword:   rule.GetDomainKeywords(),
		DomainRegex:     rule.GetDomainRegexes(),
		IPCIDR:          prefixables(rule.GetIpCidrs()),
		SourceIPCIDR:    prefixables(rule.GetSourceIpCidrs()),
		Port:            ports,
		PortRange:       portRanges,
		SourcePort:      sourcePorts,
		SourcePortRange: sourcePortRanges,
		ProcessName:     rule.GetProcessNames(),
		ProcessPath:     rule.GetProcessPaths(),
		PackageName:     rule.GetPackageNames(),
		RuleSet:         ruleSets,
	}
	if rule.GetNetwork() != Network_all {
		raw.Network = []string{rule.GetNetwork().String()}
	}
	for _, protocol := range rule.GetProtocols() {
		raw.Protocol = append(raw.Protocol, protocol.String())
	}
	// a rule whose only destination was a dropped rule-set would otherwise match every destination
	if len(rule.GetRuleSets()) > 0 && len(ruleSets) == 0 &&
		len(raw.Domain)+len(raw.DomainSuffix)+len(raw.DomainKeyword)+len(raw.DomainRegex)+len(raw.IPCIDR) == 0 {
		return
	}
	if !hasCondition(raw) {
		return
	}

	outbound := rule.GetOutbound()
	action := option.RuleAction{Action: C.RuleActionTypeRoute}
	switch outbound {
	case Outbound_direct:
		action.RouteOptions.Outbound = option.OutboundReference{Tag: OutboundDirectTag}
	case Outbound_direct_with_fragment:
		action.RouteOptions.Outbound = option.OutboundReference{Tag: OutboundDirectFragmentTag}
	case Outbound_block:
		// Rejected below, as is an unavailable strict filter.
	default:
		filter := strings.TrimSpace(rule.GetProxyFilter())
		if proxy == "" {
			proxy = b.proxyOutbound(filter)
		}
		if filter != "" && (b.hopt.StrictProxyFilter || rule.GetProxyDns() != "") {
			if proxy == b.hopt.mainDetour() {
				outbound = Outbound_block
				break
			}
			// A proxy name can contain the group marker too. Only count selectors we built.
			if !b.protectedGroup {
				b.protectedGroup = slices.ContainsFunc(b.outbounds, func(out option.Outbound) bool {
					return out.Type == C.TypeSelector && out.Tag == proxy
				})
			}
		}
		// a proxy filter's group or proxy, or the main proxy (see proxyOutbound); the IPv6 it cannot
		// carry is refused before the sniff rule, beside the main proxy's (setRoutingOptions)
		action.RouteOptions.Outbound = option.OutboundReference{Tag: proxy}
		// block-quic: the QUIC this rule sends through the proxy is rejected first, as the rule
		// after the list rejects what reaches the proxy by default
		if b.blockQuic {
			if quic, ok := quicOnly(raw); ok {
				b.routeRules = append(b.routeRules, rejectQuicRule(quic))
			}
		}
	}
	if outbound == Outbound_block {
		action = option.RuleAction{
			Action:        C.RuleActionTypeReject,
			RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault},
		}
	}
	b.routeRules = append(b.routeRules, option.Rule{
		Type:           C.RuleTypeDefault,
		DefaultOptions: option.DefaultRule{RawDefaultRule: raw, RuleAction: action},
	})

	added := len(b.dnsRules)
	b.addDNSRule(outbound, proxy, server, raw, dnsRuleSets)
	unavailable := outbound == Outbound_block && rule.GetOutbound() != Outbound_block
	if len(b.dnsRules) > added && (rule.GetProxyDns() != "" || unavailable) {
		b.exclusiveDNS = len(b.dnsRules)
	}
}

// clientDNSRules are the DNS rules that must win over the core's own (addForceDirect), for the
// queries of the apps alone. The core's rules send the names of the connection tests, www.google.com
// among them, to a group that asks the direct servers too, so a proxy_dns or a refused rule for
// google.com did not hold there. The rules ahead of such a rule come along, as the first match wins.
// The core's own lookups have no inbound and keep its rules: a test must not depend on the app's list.
func (b *appRouteRules) clientDNSRules(inbounds []option.Inbound) []option.DefaultDNSRule {
	if len(inbounds) == 0 {
		return nil // an empty condition would match the core's lookups too
	}
	var tags []string
	for _, inbound := range inbounds {
		tags = append(tags, inbound.Tag)
	}
	rules := slices.Clone(b.dnsRules[:b.exclusiveDNS])
	for i := range rules {
		rules[i].Inbound = tags
	}
	return rules
}

// addDNSRule resolves the names a rule sends direct with the direct DNS (and refuses the ones it
// blocks), so a direct site isn't looked up through the proxy. Only rules that match on names alone
// get one: a port, network, protocol or IP condition can't be checked on a DNS query. Like the other
// rules that answer the apps, it gives AAAA only where the route rules let IPv6 through.
func (b *appRouteRules) addDNSRule(outbound Outbound, proxy, server string, raw option.RawDefaultRule, dnsRuleSets []string) {
	if len(raw.Network) > 0 || len(raw.Protocol) > 0 || len(raw.Port) > 0 || len(raw.PortRange) > 0 ||
		len(raw.SourcePort) > 0 || len(raw.SourcePortRange) > 0 || len(raw.IPCIDR) > 0 || len(raw.SourceIPCIDR) > 0 {
		return
	}
	dnsRaw := option.RawDefaultDNSRule{
		Domain:        raw.Domain,
		DomainSuffix:  raw.DomainSuffix,
		DomainKeyword: raw.DomainKeyword,
		DomainRegex:   raw.DomainRegex,
		ProcessName:   raw.ProcessName,
		ProcessPath:   raw.ProcessPath,
		PackageName:   raw.PackageName,
		RuleSet:       dnsRuleSets,
	}
	// a rule-set of IPs only leaves nothing to match on
	if len(raw.RuleSet) > 0 && len(dnsRuleSets) == 0 {
		return
	}
	if len(dnsRaw.Domain)+len(dnsRaw.DomainSuffix)+len(dnsRaw.DomainKeyword)+len(dnsRaw.DomainRegex)+
		len(dnsRaw.ProcessName)+len(dnsRaw.ProcessPath)+len(dnsRaw.PackageName)+len(dnsRaw.RuleSet) == 0 {
		return
	}
	var action option.DNSRuleAction
	switch outbound {
	case Outbound_direct, Outbound_direct_with_fragment:
		action = option.DNSRuleAction{
			Action: C.RuleActionTypeRoute,
			RouteOptions: option.DNSRouteActionOptions{
				Server: DNSMultiDirectTag,
				AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
					Strategy:       clientDNSStrategy(b.hopt.DirectDnsDomainStrategy, b.hopt.IPv6Mode),
					IPv6ByOutbound: ipv6ByOutbound(b.hopt, OutboundDirectTag),
					RewriteTTL:     &DEFAULT_DNS_TTL,
				},
			},
		}
	case Outbound_block:
		rcode := option.DNSRCode(5) // REFUSED
		action = option.DNSRuleAction{
			Action:            C.RuleActionTypePredefined,
			PredefinedOptions: option.DNSRouteActionPredefined{Rcode: &rcode},
		}
	default:
		// the remote DNS is already the default; a proxy rule only needs its own DNS rule to win
		// over a later direct one. With fake DNS the fake server must still answer, so leave it.
		if b.fakeDNS {
			return
		}
		action = option.DNSRuleAction{
			Action: C.RuleActionTypeRoute,
			RouteOptions: option.DNSRouteActionOptions{
				Server: server,
				AbstractDNSRouteActionOptions: option.AbstractDNSRouteActionOptions{
					Strategy:       clientDNSStrategy(b.hopt.RemoteDnsDomainStrategy, b.hopt.IPv6Mode),
					IPv6ByOutbound: ipv6ByOutbound(b.hopt, proxy),
				},
			},
		}
	}
	b.dnsRules = append(b.dnsRules, option.DefaultDNSRule{RawDefaultDNSRule: dnsRaw, DNSRuleAction: action})
}

// selectableProxies are the profile's proxies the user can pick in the select group, without its
// lowest and balance groups, and without the messages of the panel (isMessageOutbound).
func selectableProxies(options *option.Options) []string {
	messages := map[string]bool{}
	for _, out := range options.Outbounds {
		messages[out.Tag] = isMessageOutbound(out)
	}
	for _, end := range options.Endpoints {
		messages[end.Tag] = isMessageEndpoint(end)
	}
	for _, out := range options.Outbounds {
		if out.Tag != OutboundSelectTag || out.Type != C.TypeSelector {
			continue
		}
		var proxies []string
		for _, tag := range out.Options.(*option.SelectorOutboundOptions).Outbounds {
			if tag.Tag != OutboundURLTestTag && tag.Tag != OutboundRoundRobinTag && !messages[tag.Tag] {
				proxies = append(proxies, tag.Tag)
			}
		}
		return proxies
	}
	return nil
}

// A proxy filter's group (ruleGroupTag): a selector the user picks in, beside the main select
// group, as in it: its auto (lowest) and balance groups, then the proxies the filter picked. The
// marker after the name hides it from the shown name (TrimTagName) and tells the app that a
// routing rule made it.
const ruleGroupMarker = "§rule-"

// ruleGroupKeepTopDefault is how many proxies of a filter's group keep top keeps in use when its
// own count does not say (it keeps the answering ones, or the ones of some countries): the group
// needs some that work, whatever the main count leaves at rest.
const ruleGroupKeepTopDefault = 3

func ruleGroupTag(name string, n int) string {
	return name + " " + ruleGroupMarker + strconv.Itoa(n) + "§"
}

// IsRuleGroupTag reports the tag of a proxy filter's group or of one of its auto groups.
func IsRuleGroupTag(tag string) bool {
	return strings.Contains(tag, ruleGroupMarker)
}

// ruleProxyGroup is a proxy filter's group in a built config: its selector and the proxies in it.
type ruleProxyGroup struct {
	tag     string
	members []string
}

// ruleProxyGroups are the proxy filters' groups of a built config.
func ruleProxyGroups(options *option.Options) []ruleProxyGroup {
	var groups []ruleProxyGroup
	for _, out := range options.Outbounds {
		if out.Type != C.TypeSelector || !IsRuleGroupTag(out.Tag) {
			continue
		}
		group := ruleProxyGroup{tag: out.Tag}
		for _, tag := range out.Options.(*option.SelectorOutboundOptions).Outbounds {
			if !IsRuleGroupTag(tag.Tag) {
				group.members = append(group.members, tag.Tag)
			}
		}
		groups = append(groups, group)
	}
	return groups
}

// proxyOutbound is where a proxy rule sends its traffic: with a proxy filter, a group of the
// profile's proxies whose name, as the proxy list shows it, matches it (one group per filter), or
// that proxy itself when only one matches, as a group of one has nothing to pick or test between;
// otherwise the main proxy. A filter that is not a valid expression or matches no proxy leaves the
// main proxy too; with strict-proxy-filter or proxy_dns the caller blocks the rule then.
//
// The group is a selector like the main one, shown next to it in the app: the user picks one of
// its proxies, its auto group (the fastest of them) or its balance group (the goal chosen for the
// main balance group, balanceGroupOptions). It starts on the one the main group starts on.
func (b *appRouteRules) proxyOutbound(filter string) string {
	filter = strings.TrimSpace(filter)
	if filter == "" || b.chained {
		return b.hopt.mainDetour()
	}
	if tag, ok := b.tagByFilter[filter]; ok {
		return tag
	}
	tag := b.hopt.mainDetour()
	if re, err := regexp.Compile("(?i)" + filter); err == nil {
		var members []string
		for _, proxy := range b.proxies {
			// without the numbering of repeated names (" § 2") and the markers (§default§)
			if re.MatchString(ChainTagDisplay(proxy)) {
				members = append(members, proxy)
			}
		}
		switch len(members) {
		case 0:
		case 1:
			tag = members[0]
		default:
			tag = b.addRuleGroup(filter, members)
		}
	}
	if tag != b.hopt.mainDetour() && !slices.Contains(b.proxyTargets, tag) {
		b.proxyTargets = append(b.proxyTargets, tag)
	}
	b.tagByFilter[filter] = tag
	return tag
}

// addRuleGroup adds the group of a proxy filter (see proxyOutbound) and returns its tag.
func (b *appRouteRules) addRuleGroup(name string, members []string) string {
	n := 1
	for ; b.takenTags[ruleGroupTag(name, n)] || b.takenTags[ruleGroupTag(OutboundURLTestTag, n)] ||
		b.takenTags[ruleGroupTag(OutboundRoundRobinTag, n)]; n++ {
	}
	tag := ruleGroupTag(name, n)
	selectorTags := members
	defaultSelect := members[0]
	var groups []option.Outbound
	if len(members) > 1 {
		lowest, balance := ruleGroupTag(OutboundURLTestTag, n), ruleGroupTag(OutboundRoundRobinTag, n)
		groups = []option.Outbound{
			{
				Type: C.TypeBalancer,
				Tag:  lowest,
				Options: &option.BalancerOutboundOptions{
					Outbounds:                 members,
					Strategy:                  "lowest-delay",
					DelayAcceptableRatio:      2,
					Tolerance:                 BalancerTolerance,
					ToleranceRatio:            BalancerToleranceRatio,
					FailoverDelay:             BalancerFailoverDelay,
					FailoverMembers:           BalancerFailoverMembers,
					FailoverInvalidAfter:      BalancerFailoverInvalidAfter,
					SiteFailures:              BalancerSiteFailures,
					InterruptExistConnections: true,
				},
			},
			{Type: C.TypeBalancer, Tag: balance, Options: balanceGroupOptions(b.hopt, members)},
		}
		selectorTags = append([]string{lowest, balance}, members...)
		switch {
		case b.hopt.DefaultProxy == DefaultProxyFirst:
		case startsOnBalance(b.hopt.DefaultProxy):
			defaultSelect = balance
		default:
			defaultSelect = lowest
		}
	}
	for _, out := range groups {
		b.takenTags[out.Tag] = true
	}
	b.takenTags[tag] = true
	b.outbounds = append(b.outbounds, option.Outbound{
		Type: C.TypeSelector,
		Tag:  tag,
		Options: &option.SelectorOutboundOptions{
			Outbounds:                 option.OutboundReferences(selectorTags...),
			Default:                   option.OutboundReference{Tag: defaultSelect},
			InterruptExistConnections: true,
		},
	})
	b.outbounds = append(b.outbounds, groups...)
	return tag
}

// ruleSet returns the tag of the remote rule-set at url, adding it once. The tag is the file name
// without its extension (e.g. geosite-ir), so the rule-set's cache survives a rebuild.
func (b *appRouteRules) ruleSet(url string) (string, bool) {
	url = strings.TrimSpace(url)
	if strings.Contains(url, "{region}") {
		if b.region == "" || b.region == "other" {
			return "", false
		}
		url = strings.ReplaceAll(url, "{region}", b.region)
	}
	if url == "" {
		return "", false
	}
	if tag, ok := b.tagByURL[url]; ok {
		return tag, true
	}
	name := path.Base(strings.SplitN(strings.SplitN(url, "?", 2)[0], "#", 2)[0])
	format := C.RuleSetFormatBinary
	switch ext := path.Ext(name); ext {
	case ".json":
		format = C.RuleSetFormatSource
		name = strings.TrimSuffix(name, ext)
	case ".srs":
		name = strings.TrimSuffix(name, ext)
	}
	if name == "" || name == "." || name == "/" {
		name = "rule-set"
	}
	tag := name
	for i := 2; b.usedTags[tag]; i++ {
		tag = name + "-" + strconv.Itoa(i)
	}
	b.usedTags[tag] = true
	b.tagByURL[url] = tag
	b.ruleSets = append(b.ruleSets, option.RuleSet{
		Type:   C.RuleSetTypeRemote,
		Tag:    badoption.Listable[string]{tag},
		Format: format,
		RemoteOptions: option.RemoteRuleSet{
			URL:            url,
			UpdateInterval: badoption.Duration(5 * time.Hour * 24),
			DownloadDetour: option.OutboundReference{Tag: OutboundSelectTag},
		},
	})
	return tag, true
}

// splitPorts separates single ports ("443") from ranges ("1000:2000").
func splitPorts(values []string) (ports badoption.Listable[uint16], ranges badoption.Listable[string]) {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if strings.Contains(value, ":") {
			ranges = append(ranges, value)
		} else if port, err := strconv.ParseUint(value, 10, 16); err == nil {
			ports = append(ports, uint16(port))
		}
	}
	return
}

func hasCondition(raw option.RawDefaultRule) bool {
	return len(raw.Domain)+len(raw.DomainSuffix)+len(raw.DomainKeyword)+len(raw.DomainRegex)+
		len(raw.IPCIDR)+len(raw.SourceIPCIDR)+len(raw.Port)+len(raw.PortRange)+len(raw.SourcePort)+
		len(raw.SourcePortRange)+len(raw.ProcessName)+len(raw.ProcessPath)+len(raw.PackageName)+
		len(raw.RuleSet)+len(raw.Network)+len(raw.Protocol) > 0
}
