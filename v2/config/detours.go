package config

import (
	"reflect"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

// The app makes the groups and the direct outbounds of a config itself, so those of a profile are not in it.
// What a proxy of the profile connects through may be one of them, and the engine refuses a config in which
// it is missing.

// isLeftOutbound reports an outbound of a profile that the built config does not have.
func isLeftOutbound(out option.Outbound) bool {
	switch out.Type {
	case C.TypeBlock, C.TypeSelector, C.TypeURLTest, C.TypeCustom:
		return true
	}
	return contains(PredefinedOutboundTags, out.Tag) || isDNSOutbound(out) || contains([]string{"direct", "bypass", "block"}, out.Tag)
}

// profileDetours finds what the detours of a profile stand for in the built config.
type profileDetours struct {
	outbounds map[string]option.Outbound
	endpoints map[string]bool
	detours   map[string][]string // of each outbound and endpoint
	without   map[string]bool     // the ones that have no way, see settleDetours
}

// settleDetours points every detour of input at a proxy the built config has: one to a group at the group's
// default, or its first member that can be used, and one to a direct outbound at nothing, which is direct. The
// members of a balancer or a fallback, which the built config keeps, are settled the same way. It
// returns the tags of the proxies that have no way left, such as through a block: they are left out, and what
// connects through them too, since without that hop they would connect another way than the profile says,
// straight from the user's address. A detour to a tag the profile does not have is left as it is.
func settleDetours(input *option.Options) map[string]bool {
	d := profileDetours{
		outbounds: map[string]option.Outbound{}, endpoints: map[string]bool{},
		detours: map[string][]string{}, without: map[string]bool{},
	}
	for _, out := range input.Outbounds {
		d.outbounds[out.Tag] = out
		eachDetour(out.Options, func(tag string) (string, bool) {
			d.detours[out.Tag] = append(d.detours[out.Tag], tag)
			return "", false
		})
	}
	for _, end := range input.Endpoints {
		d.endpoints[end.Tag] = true
		eachDetour(end.Options, func(tag string) (string, bool) {
			d.detours[end.Tag] = append(d.detours[end.Tag], tag)
			return "", false
		})
	}
	for changed := true; changed; {
		changed = false
		for from, detours := range d.detours {
			if d.without[from] {
				continue
			}
			for _, detour := range detours {
				if _, ok := d.target(from, detour, nil); !ok {
					d.without[from], changed = true, true
					break
				}
			}
		}
	}
	settle := func(from string, options any) {
		eachDetour(options, func(tag string) (string, bool) {
			to, ok := d.target(from, tag, nil)
			return to, ok && to != tag
		})
	}
	for _, out := range input.Outbounds {
		settle(out.Tag, out.Options)
		if isLeftOutbound(out) {
			continue
		}
		switch group := out.Options.(type) {
		case *option.BalancerOutboundOptions:
			group.Outbounds = d.members(out.Tag, group.Outbounds)
		case *option.FallbackOutboundOptions:
			group.Outbounds = d.members(out.Tag, group.Outbounds)
		}
	}
	for _, end := range input.Endpoints {
		settle(end.Tag, end.Options)
	}
	for tag := range d.without {
		log.Warn("[", tag, "] left out: what it connects through can not be used")
	}
	return d.without
}

// members are those of the group tag in the built config.
func (d *profileDetours) members(tag string, members []string) []string {
	var settled []string
	for _, member := range members {
		to, ok := d.target(tag, member, nil)
		if to == "" {
			to = OutboundDirectTag
		}
		if ok && !contains(settled, to) {
			settled = append(settled, to)
		}
	}
	return settled
}

// target is what the detour of from is in the built config, empty for a direct connection; ok is false when
// there is none. groups are the groups it was found through.
func (d *profileDetours) target(from, detour string, groups []string) (to string, ok bool) {
	if d.without[detour] || detour == from {
		return "", false
	}
	out, found := d.outbounds[detour]
	if !found {
		return detour, len(groups) == 0 || d.endpoints[detour] && !d.leadsTo(detour, from, map[string]bool{})
	}
	if out.Type == C.TypeDirect {
		if detour == OutboundDirectFragmentTag { // the built config has one too
			return detour, true
		}
		if direct, isDirect := out.Options.(*option.DirectOutboundOptions); isLeftOutbound(out) || isDirect && reflect.ValueOf(*direct).IsZero() {
			return "", true
		}
		return detour, true
	}
	if !isLeftOutbound(out) {
		return detour, len(groups) == 0 || !d.leadsTo(detour, from, map[string]bool{})
	}
	if contains(groups, detour) {
		return "", false
	}
	for _, member := range groupMembers(out) {
		if to, ok = d.target(from, member, append(groups, detour)); ok {
			return to, true
		}
	}
	return "", false
}

// groupMembers are the tags in a group, its default first; none for another outbound.
func groupMembers(out option.Outbound) []string {
	switch options := out.Options.(type) {
	case *option.SelectorOutboundOptions:
		members := option.OutboundTags(options.Outbounds)
		if options.Default.Tag != "" {
			members = append([]string{options.Default.Tag}, members...)
		}
		return members
	case *option.URLTestOutboundOptions:
		return option.OutboundTags(options.Outbounds)
	case *option.BalancerOutboundOptions:
		return options.Outbounds
	case *option.FallbackOutboundOptions:
		return options.Outbounds
	}
	return nil
}

// leadsTo tells whether tag connects through to, so that to can not connect through tag.
func (d *profileDetours) leadsTo(tag, to string, seen map[string]bool) bool {
	if tag == to {
		return true
	}
	if seen[tag] {
		return false
	}
	seen[tag] = true
	for _, detour := range append(groupMembers(d.outbounds[tag]), d.detours[tag]...) {
		if d.leadsTo(detour, to, seen) {
			return true
		}
	}
	return false
}

// eachDetour calls replace with every tag that options, or what is in them, connect through, and puts the one
// it returns in its place when ok.
func eachDetour(options any, replace func(tag string) (to string, ok bool)) {
	optionVisitor{field: func(_ reflect.Value, name string, field reflect.Value) {
		if name != "detour" && name != "handshake_detour" {
			return
		}
		switch detour := field.Addr().Interface().(type) {
		case *option.OutboundReference:
			if detour.Tag == "" {
				return
			}
			if to, ok := replace(detour.Tag); ok {
				*detour = option.OutboundReference{Tag: to}
			}
		case *string:
			if *detour == "" {
				return
			}
			if to, ok := replace(*detour); ok {
				*detour = to
			}
		}
	}}.visit(options)
}

// withoutProfileResolvers takes the DNS servers of the profile that its proxies name for their addresses: only
// its outbounds and endpoints are kept, not its DNS servers, and an outbound that names one that is not there
// can not be made. The core's own resolver looks the names up.
func withoutProfileResolvers(options *option.Options) {
	optionVisitor{field: func(_ reflect.Value, name string, field reflect.Value) {
		if name == "domain_resolver" {
			field.SetZero()
		}
	}}.visitAll(options)
}
