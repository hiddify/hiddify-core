package config

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hiddify/hiddify-core/v2/confenc"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// chainProfileConfigPath is where the other subscription's config is when the app did not send
// it: the app keeps each profile as <working dir>/configs/<id>.json, and the core runs in the
// working dir (see Setup).
func chainProfileConfigPath(p ChainProfileOptions) (string, error) {
	if p.Path != "" {
		return p.Path, nil
	}
	if p.ID == nil || *p.ID == "" {
		return "", fmt.Errorf("profile mode needs a profile")
	}
	id := *p.ID
	// the id becomes a file name: it must stay inside configs/
	if id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return "", fmt.Errorf("invalid profile id")
	}
	return filepath.Join("configs", id+".json"), nil
}

// chainProfileHopOptions is the profile hop of opt, nil when the chain does not use one.
func chainProfileHopOptions(opt *HiddifyOptions) *ChainProfileOptions {
	switch {
	case opt == nil:
	case opt.ChainStatus == ChainStatusExtraSecurity && opt.ExtraSecurity.Mode == ChainModeProfile:
		return &opt.ExtraSecurity.Profile
	case opt.ChainStatus == ChainStatusUnblocker && opt.Unblocker.Mode == ChainModeProfile:
		return &opt.Unblocker.Profile
	}
	return nil
}

// chainProfileReadOptions is how the hop's profile is read: its content when the app sent it,
// otherwise its file.
func chainProfileReadOptions(p ChainProfileOptions) (*ReadOptions, error) {
	if p.Content != "" {
		return &ReadOptions{Content: p.Content}, nil
	}
	path, err := chainProfileConfigPath(p)
	if err != nil {
		return nil, err
	}
	return &ReadOptions{Path: path}, nil
}

// ChainProfileContent is the stored config the chain hop takes its proxies from, nil without such a hop.
func ChainProfileContent(ctx context.Context, opt *HiddifyOptions) ([]byte, error) {
	p := chainProfileHopOptions(opt)
	if p == nil {
		return nil, nil
	}
	read, err := chainProfileReadOptions(*p)
	if err != nil {
		return nil, err
	}
	return ReadContent(ctx, read)
}

// ChainProfileProtected reports whether the chain hop takes its proxies from an encrypted
// profile: the run is then protected as for an encrypted main profile (no config saved or handed
// out, secrets hidden in the logs).
func ChainProfileProtected(ctx context.Context, opt *HiddifyOptions) bool {
	p := chainProfileHopOptions(opt)
	if p == nil {
		return false
	}
	read, err := chainProfileReadOptions(*p)
	if err != nil {
		return false
	}
	content, err := ReadContent(ctx, read)
	return err == nil && confenc.Detect(content) != confenc.None
}

// ChainHopItems are the proxies of the profile a chain hop takes its proxies from, as that profile was when
// the config was built.
type ChainHopItems struct {
	Tag   string // of the hop's group
	Items []ProxyItem
}

type chainHopItemsKey struct{}

// WithChainHopItems has a build with ctx note its profile hop's proxies in items; it leaves items as it is
// when the config has no such hop.
func WithChainHopItems(ctx context.Context, items *ChainHopItems) context.Context {
	return context.WithValue(ctx, chainHopItemsKey{}, items)
}

// noteChainHopItems is for WithChainHopItems. Sharing a proxy needs them, not the connection: an error leaves
// them out.
func noteChainHopItems(ctx context.Context, tag string, profile *option.Options) {
	items, _ := ctx.Value(chainHopItemsKey{}).(*ChainHopItems)
	if items == nil {
		return
	}
	*items = ChainHopItems{}
	if proxies, err := profileItems(ctx, profile); err == nil {
		*items = ChainHopItems{Tag: tag, Items: proxies}
	}
}

// TagOf is the tag that the proxy running as running has in the hop's profile; false when it is none of the
// hop's proxies.
func (h ChainHopItems) TagOf(running string) (string, bool) {
	for _, item := range h.Items {
		if ChainProfileMemberTag(h.Tag, item.Tag) == running {
			return item.Tag, true
		}
	}
	return "", false
}

// chainProfileHop makes the proxies of another subscription the chain hop, as a group of its own
// like a proxy filter's group (route_rules.go) and the selectable mode: a lowest-delay balancer
// (auto) and the selector named tag over the balancer (its default) and every proxy, so the app
// can pick one with SelectOutbound. The profile is the app's stored config (the output of Parse:
// sing-box JSON, maybe encrypted), read as the main profile is (ReadSingOptions), and its proxies
// are patched with the user's settings as the main profile's are (patchOutbound, patchEndpoint).
// Each proxy dials through detour (the main select for extra security, direct for the unblocker).
// Its tags carry the hop's name after a §, so they never meet the main profile's and the app
// shows the proxy's own name. The hop's own filter (ChainProfileFilter) says which of them run, and
// keep top manages them by it, apart from the main profile's (ApplyKeepTop).
func chainProfileHop(ctx context.Context, opt *HiddifyOptions, profile ChainProfileOptions, tag, detour string,
	outbounds *[]option.Outbound, endpoints *[]option.Endpoint, staticIPs *map[string][]string,
) error {
	read, err := chainProfileReadOptions(profile)
	if err != nil {
		return fmt.Errorf("%s: %w", opt.ChainStatus, err)
	}
	input, err := ReadSingOptions(ctx, read)
	if err != nil {
		return fmt.Errorf("%s: reading the hop's profile: %w", opt.ChainStatus, err)
	}
	noteChainHopItems(ctx, tag, input)
	var helpers map[string]bool // the ones only for others to go through: no choice of the hop
	if profile.Filter != nil {
		// the whole profile was noted above: a proxy left out still has its tag
		hopt := profile.Filter.over(opt)
		helpers, _ = RunOnlyChosen(WithProxyNames(ctx, nil), input, &hopt, nil)
	}
	withoutProfileResolvers(input)
	withoutWay := settleDetours(input)
	rename := func(old string) string { return ChainProfileMemberTag(tag, old) }
	// the proxies the hop takes: no groups, directs or blocks of that profile, and no Psiphon, as
	// one runs per process (the main profile's or the chain's own)
	keepOutbound := func(out option.Outbound) bool {
		if isLeftOutbound(out) || withoutWay[out.Tag] {
			return false
		}
		switch out.Type {
		case C.TypeDirect, C.TypeBalancer, C.TypeFallback, C.TypePsiphon:
			return false
		}
		return true
	}
	keepEndpoint := func(end option.Endpoint) bool {
		return !contains(PredefinedOutboundTags, end.Tag) && isProxyEndpoint(end) && !withoutWay[end.Tag]
	}
	// a proxy of the profile may dial through another it keeps: that detour follows the rename
	renames := map[string]string{}
	for _, out := range input.Outbounds {
		if keepOutbound(out) {
			renames[out.Tag] = rename(out.Tag)
		}
	}
	for _, end := range input.Endpoints {
		if keepEndpoint(end) {
			renames[end.Tag] = rename(end.Tag)
		}
	}
	var members, autoMembers []string // autoMembers are those the lowest group picks from
	add := func(tag string, isMessage bool) {
		if !strings.Contains(tag, "§hide§") { // a hidden helper is not a choice
			members = append(members, renames[tag])
			if !isMessage {
				autoMembers = append(autoMembers, renames[tag])
			}
		}
	}
	for _, out := range input.Outbounds {
		if !keepOutbound(out) {
			continue
		}
		patched, err := patchOutbound(out, *opt, staticIPs)
		if err != nil {
			return err
		}
		out = *patched
		for _, proxy := range withLegs([]option.Outbound{out}) {
			chainProfileDetour(proxy.Options, detour, renames)
		}
		if !helpers[out.Tag] {
			add(out.Tag, isMessageOutbound(out))
		}
		out.Tag = renames[out.Tag]
		*outbounds = append(*outbounds, out)
	}
	for _, end := range input.Endpoints {
		if !keepEndpoint(end) {
			continue
		}
		patched, err := patchEndpoint(&end, *opt, staticIPs)
		if err != nil {
			return err
		}
		end = *patched
		chainProfileDetour(end.Options, detour, renames)
		if !helpers[end.Tag] {
			add(end.Tag, isMessageEndpoint(end))
		}
		end.Tag = renames[end.Tag]
		*endpoints = append(*endpoints, end)
	}
	if len(members) == 0 {
		return fmt.Errorf("%s: the hop's profile has no usable proxy", opt.ChainStatus)
	}
	if len(autoMembers) < 2 {
		first := members[0]
		if len(autoMembers) == 1 {
			first = autoMembers[0]
		}
		*outbounds = append(*outbounds, option.Outbound{
			Type:    C.TypeSelector,
			Tag:     tag,
			Options: &option.SelectorOutboundOptions{Outbounds: option.OutboundReferences(members...), Default: option.OutboundReference{Tag: first}, InterruptExistConnections: true},
		})
		return nil
	}
	lowest := ChainHopTag(opt.ChainStatus, chainModeLowest)
	*outbounds = append(*outbounds,
		option.Outbound{
			Type: C.TypeBalancer,
			Tag:  lowest,
			Options: &option.BalancerOutboundOptions{
				Outbounds:                 autoMembers,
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
		option.Outbound{
			Type: C.TypeSelector,
			Tag:  tag,
			Options: &option.SelectorOutboundOptions{
				Outbounds:                 option.OutboundReferences(append([]string{lowest}, members...)...),
				Default:                   option.OutboundReference{Tag: lowest},
				InterruptExistConnections: true,
			},
		},
	)
	return nil
}

// chainProfileDetour sends one of the hop's proxies through detour. A proxy that dials through
// another proxy of its profile keeps that chain (renamed); any other detour is replaced. An empty
// detour is a direct dial.
func chainProfileDetour(options any, detour string, renames map[string]string) {
	// the detours beside the dialer's own. One to a proxy the hop does not take (Psiphon, a group) is
	// cleared: the MASQUE handshake then goes the tunnel's own way, as in redirectRemovedPsiphon, and
	// the XHTTP download that of the upload.
	rename := func(tag *string) {
		if *tag != "" {
			*tag = renames[*tag]
		}
	}
	switch o := options.(type) {
	case *option.MASQUEOutboundOptions:
		rename(&o.HandshakeDetour)
	case *option.WARPEndpointOptions:
		if o.MASQUE != nil {
			rename(&o.MASQUE.HandshakeDetour)
		}
	case option.OutboundTLSOptionsWrapper:
		if transport := outboundTransport(option.Outbound{Options: options}); transport != nil && transport.XHTTPOptions.Download != nil {
			rename(&transport.XHTTPOptions.Download.Detour)
		}
	}
	wrapper, ok := options.(option.DialerOptionsWrapper)
	if !ok {
		return
	}
	dialer := wrapper.TakeDialerOptions()
	if renamed, ok := renames[dialer.Detour.Tag]; ok && dialer.Detour.Tag != "" {
		dialer.Detour.Tag = renamed
	} else {
		dialer.Detour = option.OutboundReference{Tag: detour}
	}
	wrapper.ReplaceDialerOptions(dialer)
}
