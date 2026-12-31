package config

import (
	"context"
	"encoding/json"
	"fmt"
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
// The proxies a hop takes from another profile are ordinary proxies: keep top manages them too, by the
// hop's own filter (ChainProfileFilter).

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

// keepTopRules are what of the settings leaves proxies at rest.
type keepTopRules struct {
	count       int // above 0: the fastest so many
	answering   bool
	countries   []string
	sameCountry bool
	maxPing     int
	// firstFound ends the pick once firstFoundCount answer
	firstFound      bool
	firstFoundCount int
}

// keepTopRulesOf are the rules of hopt for a profile of total proxies.
func keepTopRulesOf(hopt *HiddifyOptions, total int) keepTopRules {
	count := keepTopSpare(hopt, hopt.KeepTop)
	rules := keepTopRules{
		count: max(count, 0), answering: count == KeepTopAnswering,
		sameCountry: hopt.KeepTopSameCountry, maxPing: max(hopt.KeepTopMaxPing, 0),
		// the user's "stop at the first working" keeps the fastest of more than it needs, not
		// the first ones that answer, fast or not
		firstFound: hopt.KeepTopFirstFound, firstFoundCount: keepTopFirstFoundCount(count),
	}
	// the working ones, but no more than so many: the first that answer, and no more are tested. In a
	// profile with no more than that, every one that answers, as without a limit
	if limit := keepTopSpare(hopt, hopt.KeepTopMax); rules.answering && limit > 0 && total > limit {
		rules.answering, rules.count = false, limit
		rules.firstFound, rules.firstFoundCount = true, limit
	}
	for _, code := range hopt.KeepTopCountries {
		if code = strings.ToUpper(strings.TrimSpace(code)); len(code) == 2 && !slices.Contains(rules.countries, code) {
			rules.countries = append(rules.countries, code)
		}
	}
	slices.Sort(rules.countries)
	return rules
}

// leaveOut reports whether the rules may leave any of n proxies at rest.
func (r keepTopRules) leaveOut(n int) bool {
	return n > 0 && (r.answering || r.count > 0 && n > r.count || len(r.countries) > 0 || r.maxPing > 0 || r.sameCountry)
}

// delay is the user's ping limit: a slower proxy rests like one that does not answer.
func (r keepTopRules) delay() badoption.Duration {
	return badoption.Duration(time.Duration(r.maxPing) * time.Millisecond)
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
//
// The proxies a hop takes from another profile have a keep top of their own (sing-box
// keep_top.separate), by the hop's filter (ChainProfileFilter), else by the main profile's settings:
// one profile's settings say nothing of the other's proxies, and ranked together, the slower set (the
// hop's ping adds its own) could be left with none in use.
func ApplyKeepTop(options *option.Options, hopt *HiddifyOptions, candidates []string, helpers map[string]bool) int {
	if options.Experimental == nil || options.Experimental.Monitoring == nil {
		return 0 // nothing would test them
	}
	hopOptions := *hopt
	pinned := slices.Clone(hopt.KeepTopPinned)
	hopTags, hopHelpers, hopTag := chainProfileMembers(options)
	if hop := chainProfileHopOptions(hopt); hop != nil && hop.Filter != nil {
		hopOptions = hop.Filter.over(hopt)
		for _, tag := range hopOptions.KeepTopPinned {
			pinned = append(pinned, ChainProfileMemberTag(hopTag, tag))
		}
	}
	managed := make(map[string]bool) // what can be lazy
	for i := range options.Outbounds {
		if out := &options.Outbounds[i]; lazyTypes[out.Type] && !isChainHop(out.Tag) {
			managed[out.Tag] = true
		}
	}
	for i := range options.Endpoints {
		if end := &options.Endpoints[i]; canBeLazyEndpoint(end) && !isChainHop(end.Tag) {
			managed[end.Tag] = true
		}
	}
	var mainTags []string
	for _, tag := range candidates {
		if managed[tag] && !helpers[tag] && !isChainProfileMember(tag) {
			mainTags = append(mainTags, tag)
		}
	}
	hopTags = slices.DeleteFunc(hopTags, func(tag string) bool { return !managed[tag] })

	rules, hopRules := keepTopRulesOf(hopt, len(mainTags)), keepTopRulesOf(&hopOptions, len(hopTags))
	if slices.ContainsFunc(hopOptions.KeepTags, func(tag string) bool {
		return slices.Contains(hopTags, ChainProfileMemberTag(hopTag, tag))
	}) {
		hopRules = keepTopRules{} // the ones the user chose for the hop all run (RunOnlyChosen)
	}
	count := 0
	lazy := make(map[string]bool)
	var lazyHelpers []string
	turnOn := func(tags, others []string) {
		count += len(tags)
		for _, tag := range tags {
			lazy[tag] = true
		}
		for _, tag := range others {
			if managed[tag] && !lazy[tag] {
				lazy[tag] = true
				lazyHelpers = append(lazyHelpers, tag)
			}
		}
	}
	keepTop := &option.KeepTopOptions{
		Batch: hopt.KeepTopBatch,
		// every hour the ones at rest are looked at again: a proxy that got faster, a new one, or
		// one that failed once, takes the place of the slowest kept one; without it they rested
		// for as long as the kept ones answered, a day for one that failed once
		Refresh: badoption.Duration(time.Hour),
	}
	if rules.leaveOut(len(mainTags)) {
		var others []string
		for _, tag := range candidates {
			if helpers[tag] {
				others = append(others, tag)
			}
		}
		turnOn(mainTags, others)
		keepTop.Count, keepTop.Answering = rules.count, rules.answering
		keepTop.Countries, keepTop.SameCountry, keepTop.MaxDelay = rules.countries, rules.sameCountry, rules.delay()
		keepTop.Quick, keepTop.FirstFound, keepTop.FirstFoundCount = hopt.KeepTopQuick, rules.firstFound, rules.firstFoundCount
	}
	if hopRules.leaveOut(len(hopTags)) {
		turnOn(hopTags, hopHelpers)
		keepTop.Separate = []option.KeepTopSeparateOptions{{
			Outbounds: hopTags, Count: hopRules.count, Answering: hopRules.answering,
			Countries: hopRules.countries, SameCountry: hopRules.sameCountry, MaxDelay: hopRules.delay(),
			Quick: hopOptions.KeepTopQuick, FirstFound: hopRules.firstFound, FirstFoundCount: hopRules.firstFoundCount,
		}}
	}
	if count == 0 {
		return 0
	}
	for i := range options.Outbounds {
		if out := &options.Outbounds[i]; lazy[out.Tag] {
			out.Lazy = true
		}
	}
	for i := range options.Endpoints {
		if end := &options.Endpoints[i]; lazy[end.Tag] {
			end.Lazy = true
		}
	}
	keepTop.Pinned, keepTop.Helpers = pinned, lazyHelpers
	keepTop.Groups = ruleKeepTopGroups(options, rules.count)
	options.Experimental.Monitoring.KeepTop = keepTop
	return count
}

// chainProfileMembers are the proxies that a chain hop took from another profile: the ones its group
// (hop) offers, and the ones that only others go through, in no group.
func chainProfileMembers(options *option.Options) (members, helpers []string, hop string) {
	offered := make(map[string]bool)
	for _, out := range options.Outbounds {
		if group, isSelector := out.Options.(*option.SelectorOutboundOptions); isSelector && isChainHop(out.Tag) {
			hop = out.Tag
			for _, member := range group.Outbounds {
				offered[member.Tag] = true
			}
		}
	}
	add := func(tag string) {
		switch {
		case !isChainProfileMember(tag):
		case offered[tag]:
			members = append(members, tag)
		default:
			helpers = append(helpers, tag)
		}
	}
	for _, out := range options.Outbounds {
		add(out.Tag)
	}
	for _, end := range options.Endpoints {
		add(end.Tag)
	}
	return members, helpers, hop
}

// RunOnlyChosen drops from input, a profile's options, the proxies that hopt does not let run: by the
// profile's filter (FilteredProxies), then by the user's picks (KeepTags) or, without those, by the
// kinds kept (KindProxies). It returns the ones left only for others to go through (HelperProxies) and
// whether the user picked what runs, whatever keep top says. log, unless nil, is told what it did.
func RunOnlyChosen(ctx context.Context, input *option.Options, hopt *HiddifyOptions, log func(warning bool, message string)) (helpers map[string]bool, byHand bool) {
	if log == nil {
		log = func(bool, string) {}
	}
	run := func(keep map[string]bool, what string) {
		total := len(UserProxyTags(input))
		stopped := KeepOnlyProxies(ctx, input, keep)
		helpers = HelperProxies(input, keep)
		log(false, fmt.Sprintf(what, total-stopped, total))
	}
	// the profile's filter first: the proxies it drops are not the profile's for what follows
	if keep := FilteredProxies(ctx, input, hopt); len(keep) > 0 {
		run(keep, "filter: running %d of the %d proxies")
	} else if keep != nil {
		log(true, "filter: it leaves none of the profile's proxies; all of them run")
	}
	// the proxies the user chose run, and only them, while any of them is still in the profile
	if keep := WithoutHelpers(ChosenProxies(input, hopt.KeepTags), helpers); len(keep) > 0 {
		run(keep, "keep chosen: running %d of the %d proxies")
		return helpers, true
	}
	// of the protocols and transports the user keeps, only those, while any is in the profile
	if keep := WithoutHelpers(KindProxies(input, hopt), helpers); keep != nil {
		run(keep, "keep kinds: %d of the %d proxies are of the kinds kept")
	} else if len(hopt.KeepTopProtocols)+len(hopt.KeepTopTransports)+len(hopt.KeepTopSecurity)+len(hopt.KeepTopPorts) > 0 {
		log(true, "keep kinds: no proxy is of the kinds kept; all of them run")
	}
	return helpers, false
}

// keepTopSpare is how many proxies keep top keeps of a count (or a most, KeepTopMax) the user set: that, but in an automatic mode not
// fewer than a connection may be opened through. A profile kept to one or two had no other server to go
// to when they failed (hiddify-app #3052). With the first proxy chosen by hand nothing
// fails over, and the count is the user's.
func keepTopSpare(hopt *HiddifyOptions, count int) int {
	if count > 0 && hopt.DefaultProxy != DefaultProxyFirst {
		return max(count, BalancerFailoverMembers)
	}
	return count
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
// KeepTopProtocols when it is set, of one of KeepTopTransports when it is set, of one of
// KeepTopSecurity when it is set, and on one of KeepTopPorts when it is set. A proxy with no
// transport or security of its own to choose (ProxyTransport, ProxySecurity ""), as Shadowsocks or
// Hysteria2, or with no single port (ProxyPort 0), as WARP, is of none of them: it is kept
// when its protocol is in KeepTopProtocols, which names it, and dropped when only transports,
// security or ports are chosen (hiddify-app #3087). It is nil when none is
// set, and when no proxy is of those kinds: a subscription that changed its protocols then runs
// them all, not none. The lists are matched without case.
func KindProxies(input *option.Options, hopt *HiddifyOptions) map[string]bool {
	protocols, transports := lowerSet(hopt.KeepTopProtocols), lowerSet(hopt.KeepTopTransports)
	security := lowerSet(hopt.KeepTopSecurity)
	if len(protocols) == 0 && len(transports) == 0 && len(security) == 0 && len(hopt.KeepTopPorts) == 0 {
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
		if len(hopt.KeepTopPorts) > 0 {
			port := ProxyPort(options)
			if !slices.Contains(hopt.KeepTopPorts, port) && (port != 0 || !named) {
				return
			}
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
