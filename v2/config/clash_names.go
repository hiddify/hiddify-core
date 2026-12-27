package config

import (
	"regexp"
	"slices"
	"strings"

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

// of returns the names of proxies the group takes, in their order; none with a filter Go can not read.
func (g clashGroupInclude) of(proxies []clash.Proxies) []string {
	if !g.All && !g.Proxies {
		return nil
	}
	filters, ok := clashFilters(g.Filter)
	excluded, okExcluded := clashFilters(g.ExcludeFilter)
	if !ok || !okExcluded {
		return nil
	}
	matches := func(filters []*regexp.Regexp, name string) bool {
		return slices.ContainsFunc(filters, func(filter *regexp.Regexp) bool { return filter.MatchString(name) })
	}
	excludedTypes := strings.Split(strings.ToLower(g.ExcludeType), "|")
	var names []string
	for _, proxy := range proxies {
		if len(filters) > 0 && !matches(filters, proxy.Name) || matches(excluded, proxy.Name) ||
			slices.Contains(excludedTypes, strings.ToLower(clashTypeName(proxy.Type))) || slices.Contains(excludedTypes, proxy.Type) {
			continue
		}
		names = append(names, proxy.Name)
	}
	return names
}

// clashFilters reads a filter: patterns with "`" between them, of which any may match.
func clashFilters(filter string) (patterns []*regexp.Regexp, ok bool) {
	if filter == "" {
		return nil, true
	}
	for _, text := range strings.Split(filter, "`") {
		pattern, err := regexp.Compile(text)
		if err != nil {
			return nil, false
		}
		patterns = append(patterns, pattern)
	}
	return patterns, true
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
