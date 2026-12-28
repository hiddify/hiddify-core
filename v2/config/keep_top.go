package config

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

// With keep-top, a profile with many proxies uses only its fastest few. The core finds them
// itself (sing-box's keep top, experimental.monitoring.keep_top): the config keeps every proxy,
// the ones keep top manages as lazy outbounds and endpoints, which the core creates when a
// connection or a test goes through them and closes when nothing does, so no config changes while
// it picks. These helpers find a profile's proxies and turn keep top on; for keep chosen they drop the others
// from its options before the config is built. The extra security and unblocker hops are not the
// profile's, so they always run: they are never lazy and never rest (isChainHop).
// The proxies a hop takes from another profile are ordinary proxies: keep top manages them too.

// KeepTopAnswering is the keep-top that keeps every proxy answering its first ping and stops
// the ones that do not.
const KeepTopAnswering = -2

// UserProxyTags are the proxies of the profile that end up in the select group: what setOutbounds
// lists, before the chain hop is added.
func UserProxyTags(input *option.Options) []string {
	var tags []string
	for _, out := range input.Outbounds {
		if isUserProxy(out.Tag, out.Type) && !isDNSOutbound(out) {
			tags = append(tags, out.Tag)
		}
	}
	for _, end := range input.Endpoints {
		if isUserProxy(end.Tag, end.Type) {
			tags = append(tags, end.Tag)
		}
	}
	return tags
}

// lazyTypes are the outbounds the core can create when they are used and close when they are not:
// a connection through one needs nothing that takes long to set up, and nothing else in the core
// holds it. Not the outbounds that search before they work (Psiphon, Tor, the DNS tunnels): those
// run for the whole run, and keep top leaves them alone.
var lazyTypes = map[string]bool{
	C.TypeVLESS: true, C.TypeVMess: true, C.TypeTrojan: true, C.TypeShadowsocks: true,
	C.TypeSOCKS: true, C.TypeHTTP: true, C.TypeHysteria: true, C.TypeHysteria2: true,
	C.TypeTUIC: true, C.TypeAnyTLS: true, C.TypeShadowTLS: true, C.TypeSSH: true,
	C.TypeNaive: true, C.TypeMieru: true, C.TypeSnell: true, C.TypeTrustTunnel: true,
	C.TypeSudoku: true, C.TypeJuicity: true, C.TypeShadowQUIC: true,
}

// lazyEndpointTypes are the endpoints the core can create the same way: the clients, whose tunnel
// comes up when the first connection needs it (the core makes the ones that connect in the
// background wait for it). WARP too: it registers and scans before it works, and keep top lets it
// go on while fewer proxies answer than it keeps. Not the endpoints in server mode (a WireGuard
// that listens, the servers, a Tailscale node, which peers reach).
var lazyEndpointTypes = map[string]bool{
	C.TypeWireGuard: true, C.TypeAwg: true, C.TypeOpenVPNClient: true, C.TypeOpenConnect: true, C.TypeSSTPClient: true,
	C.TypeMASQUEClient: true, C.TypeWARP: true,
}

// canBeLazyEndpoint reports a client endpoint that keep top can manage: of lazyEndpointTypes, and
// not listening for peers.
func canBeLazyEndpoint(end *option.Endpoint) bool {
	if !lazyEndpointTypes[end.Type] {
		return false
	}
	switch options := end.Options.(type) {
	case *option.WireGuardEndpointOptions:
		return options.ListenPort == 0
	case *option.AwgEndpointOptions:
		return options.ListenPort == 0
	case *option.WARPEndpointOptions:
		return options.ListenPort == 0
	}
	return true
}

// isChainHop reports an extra security or unblocker hop, or one of the hops of its selectable
// mode. A hop carries every connection, and a WARP hop registers and connects for a long time
// before it works: put to rest, or closed when idle, its registration is cut ("context
// canceled") and everything through it fails. Keep top never makes one lazy.
func isChainHop(tag string) bool {
	return (IsChainExtraSecurityTag(tag) || IsChainUnblockerTag(tag)) && !isChainProfileMember(tag)
}

// LazyProxyTags are the proxies of the profile that keep top manages: the ones of UserProxyTags
// that can be lazy outbounds or lazy endpoints, in the profile's order (outbounds, then endpoints,
// as UserProxyTags lists them).
func LazyProxyTags(input *option.Options) []string {
	var tags []string
	for _, out := range input.Outbounds {
		if isUserProxy(out.Tag, out.Type) && !isDNSOutbound(out) && lazyTypes[out.Type] && !isChainHop(out.Tag) {
			tags = append(tags, out.Tag)
		}
	}
	for i := range input.Endpoints {
		if end := &input.Endpoints[i]; isUserProxy(end.Tag, end.Type) && canBeLazyEndpoint(end) && !isChainHop(end.Tag) {
			tags = append(tags, end.Tag)
		}
	}
	return tags
}

// ApplyKeepTop turns keep top on in a built config, when the settings ask for it: the proxies it
// manages (candidates, LazyProxyTags) become lazy outbounds and endpoints, and the monitoring gets the keep top
// options, by which the core finds the fastest of them and leaves the others at rest. It returns
// how many it manages; 0 when keep top is not on, and then nothing in the config is lazy.
//
// A profile with no more proxies than the count keeps has none to rest: keep top is off for it and
// none of them is lazy, so none is closed when idle. The extra security and unblocker hops are
// never lazy (isChainHop), whatever candidates says. The helpers (HelperProxies) among the
// candidates are lazy too, as a profile may have one for every proxy, but the core never chooses one.
func ApplyKeepTop(options *option.Options, hopt *HiddifyOptions, candidates []string, helpers map[string]bool) int {
	if options.Experimental == nil || options.Experimental.Monitoring == nil {
		return 0 // nothing would test them
	}
	count := keepTopSpare(hopt)
	answering := count == KeepTopAnswering
	var countries []string
	for _, code := range hopt.KeepTopCountries {
		if code = strings.ToUpper(strings.TrimSpace(code)); len(code) == 2 && !slices.Contains(countries, code) {
			countries = append(countries, code)
		}
	}
	slices.Sort(countries)
	maxPing := max(hopt.KeepTopMaxPing, 0)
	// what else but the count leaves a proxy out
	filters := len(countries) > 0 || maxPing > 0 || hopt.KeepTopSameCountry
	if count <= 0 && !answering && !filters {
		return 0
	}
	wanted := make(map[string]bool, len(candidates))
	for _, tag := range candidates {
		wanted[tag] = !helpers[tag]
	}
	// the proxies of the hop's profile are managed with the main profile's
	for i := range options.Outbounds {
		if tag := options.Outbounds[i].Tag; isChainProfileMember(tag) {
			wanted[tag] = true
		}
	}
	for i := range options.Endpoints {
		if tag := options.Endpoints[i].Tag; isChainProfileMember(tag) {
			wanted[tag] = true
		}
	}
	var managed []*option.Outbound
	for i := range options.Outbounds {
		if out := &options.Outbounds[i]; wanted[out.Tag] && lazyTypes[out.Type] && !isChainHop(out.Tag) {
			managed = append(managed, out)
		}
	}
	var managedEndpoints []*option.Endpoint
	for i := range options.Endpoints {
		if end := &options.Endpoints[i]; wanted[end.Tag] && canBeLazyEndpoint(end) && !isChainHop(end.Tag) {
			managedEndpoints = append(managedEndpoints, end)
		}
	}
	if len(managed)+len(managedEndpoints) == 0 {
		return 0
	}
	if count > 0 && !filters && len(managed)+len(managedEndpoints) <= count {
		return 0 // all of them are kept: none rests, and none sleeps
	}
	// the main profile and the hop's profile each keep their own fastest: ranked together, the
	// slower set (the hop's ping adds its own) could be left with none in use
	var mainTags, hopTags []string
	for _, out := range managed {
		out.Lazy = true
		if isChainProfileMember(out.Tag) {
			hopTags = append(hopTags, out.Tag)
		} else {
			mainTags = append(mainTags, out.Tag)
		}
	}
	for _, end := range managedEndpoints {
		end.Lazy = true
		if isChainProfileMember(end.Tag) {
			hopTags = append(hopTags, end.Tag)
		} else {
			mainTags = append(mainTags, end.Tag)
		}
	}
	var lazyHelpers []string
	for _, tag := range candidates {
		if helpers[tag] && setLazy(options, tag) {
			lazyHelpers = append(lazyHelpers, tag)
		}
	}
	groups := ruleKeepTopGroups(options, count)
	if len(hopTags) > 0 {
		groupCount := count
		if groupCount <= 0 {
			groupCount = ruleGroupKeepTopDefault
		}
		groups = append(groups, option.KeepTopGroupOptions{Outbounds: hopTags, Count: groupCount})
		if len(mainTags) > 0 {
			groups = append(groups, option.KeepTopGroupOptions{Outbounds: mainTags, Count: groupCount})
		}
	}
	// MaxDelay is the user's ping limit: a slower proxy rests like one that does not answer
	options.Experimental.Monitoring.KeepTop = &option.KeepTopOptions{
		Count:       max(count, 0),
		Answering:   answering,
		Countries:   countries,
		SameCountry: hopt.KeepTopSameCountry,
		MaxDelay:    badoption.Duration(time.Duration(maxPing) * time.Millisecond),
		Batch:       hopt.KeepTopBatch,
		Quick:       hopt.KeepTopQuick,
		FirstFound:  hopt.KeepTopFirstFound,
		// the user's "stop at the first working" keeps the fastest of more than it needs, not
		// the first ones that answer, fast or not
		FirstFoundCount: keepTopFirstFoundCount(count),
		Pinned:          hopt.KeepTopPinned,
		Helpers:         lazyHelpers,
		Groups:          groups,
		// every hour the ones at rest are looked at again: a proxy that got faster, a new one, or
		// one that failed once, takes the place of the slowest kept one; without it they rested
		// for as long as the kept ones answered, a day for one that failed once
		Refresh: badoption.Duration(time.Hour),
	}
	return len(managed) + len(managedEndpoints)
}

// setLazy makes the outbound or endpoint tag lazy; false when options has none that can be.
func setLazy(options *option.Options, tag string) bool {
	for i := range options.Outbounds {
		if out := &options.Outbounds[i]; out.Tag == tag && lazyTypes[out.Type] {
			out.Lazy = true
			return true
		}
	}
	for i := range options.Endpoints {
		if end := &options.Endpoints[i]; end.Tag == tag && canBeLazyEndpoint(end) {
			end.Lazy = true
			return true
		}
	}
	return false
}

// keepTopSpare is how many proxies keep top keeps: what the user set, but in an automatic mode not
// fewer than a connection may be opened through. A profile kept to one or two had no other server to go
// to when they failed (hiddify-app #3052). With the first proxy chosen by hand nothing
// fails over, and the count is the user's.
func keepTopSpare(hopt *HiddifyOptions) int {
	if hopt.KeepTop > 0 && hopt.DefaultProxy != DefaultProxyFirst {
		return max(hopt.KeepTop, BalancerFailoverMembers)
	}
	return hopt.KeepTop
}

// keepTopFirstFoundCount is how many proxies must answer before keep-top-first-found ends a pick
// of count: twice count, and up to 20 while that is no more than four times count (5 waits for
// 20, 1 for 4, 30 for 60). 0 for no count (answering, or countries only).
func keepTopFirstFoundCount(count int) int {
	if count <= 0 {
		return 0
	}
	return max(2*count, min(20, 4*count))
}

// KindProxies are the profile's proxies (UserProxyTags) of the kinds hopt keeps: of one of
// KeepTopProtocols when it is set, of one of KeepTopTransports when it is set, and of one of
// KeepTopSecurity when it is set. A proxy with no transport or security of its own to choose
// (ProxyTransport, ProxySecurity ""), as Shadowsocks or Hysteria2, is of none of them: it is kept
// when its protocol is in KeepTopProtocols, which names it, and dropped when only transports or
// security are chosen (hiddify-app #3087). It is nil when none is
// set, and when no proxy is of those kinds: a subscription that changed its protocols then runs
// them all, not none. The lists are matched without case.
func KindProxies(input *option.Options, hopt *HiddifyOptions) map[string]bool {
	protocols, transports := lowerSet(hopt.KeepTopProtocols), lowerSet(hopt.KeepTopTransports)
	security := lowerSet(hopt.KeepTopSecurity)
	if len(protocols) == 0 && len(transports) == 0 && len(security) == 0 {
		return nil
	}
	keep := make(map[string]bool)
	matches := func(tag, typ string, options any) {
		if !isUserProxy(tag, typ) {
			return
		}
		named := protocols[strings.ToLower(typ)]
		if len(protocols) > 0 && !named {
			return
		}
		fits := func(kinds map[string]bool, kind string) bool {
			return len(kinds) == 0 || kinds[kind] || (kind == "" && named)
		}
		if !fits(transports, ProxyTransport(options)) || !fits(security, ProxySecurity(options)) {
			return
		}
		keep[tag] = true
	}
	for _, out := range input.Outbounds {
		if !isDNSOutbound(out) {
			matches(out.Tag, out.Type, out.Options)
		}
	}
	for _, end := range input.Endpoints {
		matches(end.Tag, end.Type, end.Options)
	}
	if len(keep) == 0 {
		return nil
	}
	return keep
}

// lowerSet is values in lower case, without spaces around them or empty ones.
func lowerSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		if value = strings.ToLower(strings.TrimSpace(value)); value != "" {
			set[value] = true
		}
	}
	return set
}

// ChosenProxies are the tags of chosen that are the profile's proxies (UserProxyTags), to keep.
func ChosenProxies(input *option.Options, chosen []string) map[string]bool {
	keep := make(map[string]bool)
	for _, tag := range UserProxyTags(input) {
		if slices.Contains(chosen, tag) {
			keep[tag] = true
		}
	}
	return keep
}

// HelperProxies are the proxies KeepOnlyProxies left in input beside those of keep: a kept one goes
// through them. They run, but are not of the ones the user asked for: in the automatic groups the
// core picked one as if it were, and the traffic left from a country or by a protocol the filter
// leaves out (hiddify-app #3125).
func HelperProxies(input *option.Options, keep map[string]bool) map[string]bool {
	helpers := make(map[string]bool)
	for _, tag := range UserProxyTags(input) {
		if !keep[tag] {
			helpers[tag] = true
		}
	}
	return helpers
}

// WithoutHelpers is keep, what a later filter lets run, without the helpers an earlier one made. It
// is nil when none is left, as when no proxy fits the later filter.
func WithoutHelpers(keep, helpers map[string]bool) map[string]bool {
	left := make(map[string]bool, len(keep))
	for tag := range keep {
		if !helpers[tag] {
			left[tag] = true
		}
	}
	if len(left) == 0 {
		return nil
	}
	return left
}

func isUserProxy(tag, typ string) bool {
	if contains(PredefinedOutboundTags, tag) || contains([]string{"direct", "bypass", "block"}, tag) {
		return false
	}
	if strings.Contains(tag, "§hide§") {
		return false
	}
	switch typ {
	case C.TypeBlock, C.TypeSelector, C.TypeURLTest, C.TypeCustom, C.TypeDNS:
		return false
	}
	return true
}

// KeepOnlyProxies drops the profile's proxies that are not in keep, except those a kept one goes
// through (its detour, and theirs), and returns how many were dropped.
func KeepOnlyProxies(ctx context.Context, input *option.Options, keep map[string]bool) int {
	settleDetours(input) // to the proxies themselves, not to a group of them
	needed := make(map[string]bool, len(keep))
	for tag := range keep {
		needed[tag] = true
	}
	looked := make(map[string]bool)
	for grew := true; grew; {
		grew = false
		for i := range input.Outbounds {
			if tag := input.Outbounds[i].Tag; needed[tag] && !looked[tag] {
				looked[tag], grew = true, true
				content, _ := input.Outbounds[i].MarshalJSONContext(ctx)
				addDetours(content, needed)
			}
		}
		for i := range input.Endpoints {
			if tag := input.Endpoints[i].Tag; needed[tag] && !looked[tag] {
				looked[tag], grew = true, true
				content, _ := input.Endpoints[i].MarshalJSONContext(ctx)
				addDetours(content, needed)
			}
		}
	}
	dropped := 0
	outbounds := input.Outbounds[:0]
	for _, out := range input.Outbounds {
		if isUserProxy(out.Tag, out.Type) && !isDNSOutbound(out) && !needed[out.Tag] {
			dropped++
			continue
		}
		outbounds = append(outbounds, out)
	}
	input.Outbounds = outbounds
	endpoints := input.Endpoints[:0]
	for _, end := range input.Endpoints {
		if isUserProxy(end.Tag, end.Type) && !needed[end.Tag] {
			dropped++
			continue
		}
		endpoints = append(endpoints, end)
	}
	input.Endpoints = endpoints
	return dropped
}

// addDetours adds every "detour" an outbound's options name, at any depth, to needed, and the helper
// of a MASQUE handshake ("handshake_detour").
func addDetours(content []byte, needed map[string]bool) {
	var value any
	if json.Unmarshal(content, &value) != nil {
		return
	}
	walkJSON(value, func(object map[string]any, key string, field any) bool {
		if tag := referenceTag(field); (key == "detour" || key == "handshake_detour") && tag != "" {
			needed[tag] = true
		}
		return true
	})
}

// walkJSON visits every field of every object in a JSON tree, depth first: visit gets the object,
// the key and the field, and says whether to go on into the field.
func walkJSON(value any, visit func(object map[string]any, key string, field any) bool) {
	switch v := value.(type) {
	case map[string]any:
		for key, field := range v {
			if visit(v, key, field) {
				walkJSON(field, visit)
			}
		}
	case []any:
		for _, field := range v {
			walkJSON(field, visit)
		}
	}
}

// ruleKeepTopGroups are the keep top groups of the proxy filters' groups (ruleProxyGroups): each
// keeps its own fastest in use, as many as the main keep top keeps (ruleGroupKeepTopDefault when
// it keeps the answering ones, or those of some countries), and only those join the ones in use.
// Without it the group's proxies may all rest, and its auto group would use the first, untested.
func ruleKeepTopGroups(options *option.Options, count int) []option.KeepTopGroupOptions {
	if count <= 0 {
		count = ruleGroupKeepTopDefault
	}
	var groups []option.KeepTopGroupOptions
	for _, group := range ruleProxyGroups(options) {
		groups = append(groups, option.KeepTopGroupOptions{Outbounds: group.members, Count: count})
	}
	// a filter that picked one proxy sends its rule straight to it (proxyOutbound): it stays in
	// use as a group of its own; at rest it would go untested, and be opened only when the rule's
	// first connection comes
	lazy := map[string]bool{}
	for _, out := range options.Outbounds {
		if out.Lazy {
			lazy[out.Tag] = true
		}
	}
	for _, end := range options.Endpoints {
		if end.Lazy {
			lazy[end.Tag] = true
		}
	}
	for _, tag := range ruleProxyTargets(options) {
		if lazy[tag] {
			groups = append(groups, option.KeepTopGroupOptions{Outbounds: []string{tag}, Count: 1})
			delete(lazy, tag)
		}
	}
	return groups
}

// ruleProxyTargets are the outbounds the route rules of a built config send their traffic to, in
// order.
func ruleProxyTargets(options *option.Options) []string {
	if options.Route == nil {
		return nil
	}
	var tags []string
	for _, rule := range options.Route.Rules {
		if rule.Type != C.RuleTypeDefault || rule.DefaultOptions.Action != C.RuleActionTypeRoute {
			continue
		}
		if tag := rule.DefaultOptions.RouteOptions.Outbound; tag.Tag != "" && !slices.Contains(tags, tag.Tag) {
			tags = append(tags, tag.Tag)
		}
	}
	return tags
}
