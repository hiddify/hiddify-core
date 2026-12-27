package config

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	C "github.com/sagernet/sing-box/constant"
	"github.com/xmdhs/clash2singbox/model/clash"
)

// clashGroupInclude are the keys by which a Clash.Meta group takes proxies of the config without naming them.
type clashGroupInclude struct {
	All           bool   `yaml:"include-all"`
	Proxies       bool   `yaml:"include-all-proxies"`
	Filter        string `yaml:"filter"`
	ExcludeFilter string `yaml:"exclude-filter"`
	ExcludeType   string `yaml:"exclude-type"`
}

// clashIncluder finds the proxies of the groups that name none. Only a group that something connects through is
// asked for them, and the work for all is bounded: a config made for it has thousands of each.
type clashIncluder struct {
	proxies []clashProxy
	filters map[string][]*regexp2.Regexp // nil for one that can not be read
	left    int                          // how many more names are matched
}

func newClashIncluder(proxies []clashProxy) *clashIncluder {
	return &clashIncluder{proxies: proxies, filters: map[string][]*regexp2.Regexp{}, left: 500_000}
}

var errClashFilter = errors.New("the filter of the group it connects through could not be read")

// each calls use with the name of every proxy that group takes, in their order, until it returns true.
func (c *clashIncluder) each(group clashGroupInclude, use func(name string) bool) error {
	if !group.All && !group.Proxies {
		return nil
	}
	filters, excluded := c.filter(group.Filter), c.filter(group.ExcludeFilter)
	if filters == nil || excluded == nil {
		return errClashFilter
	}
	excludedTypes := strings.Split(strings.ToLower(group.ExcludeType), "|")
	for i := range c.proxies {
		proxy := &c.proxies[i]
		if c.left--; c.left < 0 {
			return errClashFilter
		}
		name := clashText(proxy.raw["name"]) // as the config has it: a repeated one is numbered since
		if len(filters) > 0 {
			if matches, err := matchesAnyFilter(filters, name); err != nil {
				return errClashFilter
			} else if !matches {
				continue
			}
		}
		if matches, err := matchesAnyFilter(excluded, name); err != nil {
			return errClashFilter
		} else if matches || slices.Contains(excludedTypes, strings.ToLower(clashTypeName(proxy.Type))) || slices.Contains(excludedTypes, proxy.Type) {
			continue
		}
		if use(proxy.Name) {
			return nil
		}
	}
	return nil
}

func matchesAnyFilter(filters []*regexp2.Regexp, name string) (bool, error) {
	for _, filter := range filters {
		if matches, err := filter.MatchString(name); matches || err != nil {
			return matches, err
		}
	}
	return false, nil
}

// filter reads a filter, in the syntax of Clash.Meta's own library, which has lookaheads: patterns with "`"
// between them, of which any may match. It is nil for one that can not be read, and empty for none.
func (c *clashIncluder) filter(text string) []*regexp2.Regexp {
	if patterns, ok := c.filters[text]; ok {
		return patterns
	}
	patterns := []*regexp2.Regexp{}
	if text != "" {
		for _, part := range strings.Split(text, "`") {
			pattern, err := regexp2.Compile(part, regexp2.None)
			if err != nil {
				patterns = nil
				break
			}
			pattern.MatchTimeout = 50 * time.Millisecond // some patterns need for ever for some names
			patterns = append(patterns, pattern)
		}
	}
	c.filters[text] = patterns
	return patterns
}

// clashTypeName is the name of a proxy type as exclude-type writes it, where it is not the type itself.
func clashTypeName(proxyType string) string {
	switch proxyType {
	case "ss":
		return "Shadowsocks"
	case "ssr":
		return "ShadowsocksR"
	}
	return proxyType
}

// renameReservedClashNames gives another name to the proxies and groups whose own is one the app has for an
// outbound of its own, or clash2singbox for the layer below a ShadowTLS proxy: the profile was refused, or the
// proxy left out with what connects through it. What refers to them follows.
func renameReservedClashNames(config *clash.Clash) {
	reserved := map[string]bool{"select": true, "urltest": true, "direct": true, "bypass": true, "block": true}
	for _, tag := range PredefinedOutboundTags {
		reserved[tag] = true
	}
	taken := map[string]bool{}
	for _, proxy := range config.Proxies {
		taken[proxy.Name] = true
		if proxy.Plugin == "shadow-tls" {
			reserved[proxy.Name+"-shadowtls"] = true
		}
	}
	for _, group := range config.ProxyGroup {
		taken[group.Name] = true
	}
	renamed := map[string]string{}
	rename := func(name *string) {
		if reserved[*name] {
			to := freeName(*name, 2, func(candidate string) bool { return taken[candidate] })
			taken[to] = true
			renamed[*name], *name = to, to
		}
	}
	for i := range config.Proxies {
		rename(&config.Proxies[i].Name)
	}
	for i := range config.ProxyGroup {
		rename(&config.ProxyGroup[i].Name)
	}
	if len(renamed) == 0 {
		return
	}
	for i := range config.Proxies {
		if to, ok := renamed[config.Proxies[i].DialerProxy]; ok {
			config.Proxies[i].DialerProxy = to
		}
	}
	for i := range config.ProxyGroup {
		for k, member := range config.ProxyGroup[i].Proxies {
			if to, ok := renamed[member]; ok {
				config.ProxyGroup[i].Proxies[k] = to
			}
		}
	}
}

// renameReservedSingboxTags is renameReservedClashNames for a sing-box config: a proxy with a tag the app has for
// a group of its own was dropped, or made the start go in a circle. A group with one is the app's own, from a
// config it built.
func renameReservedSingboxTags(tree map[string]any) {
	outbounds, _ := tree["outbounds"].([]any)
	endpoints, _ := tree["endpoints"].([]any)
	taken := map[string]bool{}
	for _, item := range slices.Concat(outbounds, endpoints) {
		object, _ := item.(map[string]any)
		tag, _ := object["tag"].(string)
		taken[tag] = true
	}
	groups := []string{C.TypeSelector, C.TypeURLTest, C.TypeBalancer}
	rename := map[string]string{}
	for _, item := range slices.Concat(outbounds, endpoints) {
		object, _ := item.(map[string]any)
		tag, _ := object["tag"].(string)
		kind, _ := object["type"].(string)
		if (tag == OutboundSelectTag || tag == OutboundURLTestTag || tag == OutboundRoundRobinTag) && !slices.Contains(groups, kind) {
			rename[tag] = freeName(tag, 2, func(candidate string) bool { return taken[candidate] })
			taken[rename[tag]] = true
		}
	}
	if len(rename) > 0 {
		renameReferences(tree, rename)
	}
}
