package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/xmdhs/clash2singbox/convert"
	clash2singmodel "github.com/xmdhs/clash2singbox/model"
	"github.com/xmdhs/clash2singbox/model/clash"
	"gopkg.in/yaml.v3"
)

// clashProxy is a proxy of a Clash config that can be converted.
type clashProxy struct {
	clash.Proxies
	raw   map[string]any // all of its keys: clash2singbox reads only some
	xhttp map[string]any // its sing-box transport when it is VLESS over XHTTP
	hop   string         // the proxy it connects through, by its dialer-proxy; empty when it connects directly
}

// clashConfig is what a Clash config has for a profile. The names in it are unique (see duplicateNames).
type clashConfig struct {
	proxies []clashProxy
	relays  []clashRelay
	// skipped tells the proxies and relay groups left out of the two lists; only a proxy has a number.
	skipped ray2sing.SkippedLinks
}

// readClashConfig reads the proxies of a Clash config one by one, so that one this app can not use, or
// with a wrong value, is left out alone and not the whole profile with it. isClash is false when content
// has no Clash proxies.
//
// What connects through a proxy that is left out is left out too: without that hop it would connect
// another way than the config says, such as straight from the user's address.
func readClashConfig(content []byte) (config *clashConfig, isClash bool) {
	var document struct {
		Proxies []yaml.Node `yaml:"proxies"`
		Groups  []yaml.Node `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(content, &document); err != nil || document.Proxies == nil {
		return nil, false
	}
	config = &clashConfig{}
	proxies := make([]clashProxy, len(document.Proxies))
	failures := make([]error, len(proxies))
	names := clash.Clash{Proxies: make([]clash.Proxies, len(proxies))}
	for i := range document.Proxies {
		node := &document.Proxies[i]
		failures[i] = node.Decode(&names.Proxies[i])
		if err := node.Decode(&proxies[i].raw); err != nil && failures[i] == nil {
			failures[i] = err
		}
		if failures[i] != nil {
			// the names and references of a proxy that can not be read still count for the others
			names.Proxies[i] = clash.Proxies{
				Name:        clashText(proxies[i].raw["name"]),
				Type:        clashText(proxies[i].raw["type"]),
				DialerProxy: clashText(proxies[i].raw["dialer-proxy"]),
			}
		}
	}
	var included []clashGroupInclude // of names.ProxyGroup
	for i := range document.Groups {
		var group clash.ProxyGroup
		if err := document.Groups[i].Decode(&group); err != nil {
			if group.Type == "relay" {
				config.skipped.Add(0, group.Name, clashReason("relay", err))
			}
			continue // only the relay groups are used
		}
		var include clashGroupInclude
		_ = document.Groups[i].Decode(&include) // the group itself could be read
		included = append(included, include)
		names.ProxyGroup = append(names.ProxyGroup, group)
	}
	numberClashDuplicates(&names)
	renameReservedClashNames(&names)

	var order []string
	byName, broken := map[string]*clashProxy{}, map[string]bool{}
	for i := range proxies {
		proxy := &proxies[i]
		proxy.Proxies = names.Proxies[i]
		byName[proxy.Name] = proxy
		order = append(order, proxy.Name)
		if failures[i] == nil {
			failures[i] = proxy.check()
		}
		if failures[i] != nil {
			broken[proxy.Name] = true
		}
	}
	groups, includes := map[string]*clash.ProxyGroup{}, map[string]clashGroupInclude{}
	for i := range names.ProxyGroup {
		groups[names.ProxyGroup[i].Name] = &names.ProxyGroup[i]
		includes[names.ProxyGroup[i].Name] = included[i]
		if names.ProxyGroup[i].Type == "relay" { // another is only looked at when something connects through it
			order = append(order, names.ProxyGroup[i].Name)
		}
	}
	hops := newClashHops(order, byName, groups, broken, includes, newClashIncluder(proxies))
	for i := range proxies {
		proxy := proxies[i]
		if failures[i] == nil {
			failures[i] = hops.visit(proxy.Name).reason()
		}
		if failures[i] != nil {
			config.skipped.Add(i+1, clashText(proxy.raw["name"]), clashReason(proxy.Type, failures[i]))
			continue
		}
		proxy.DialerProxy = "" // see addClashHops
		config.proxies = append(config.proxies, proxy)
	}
	for i := range names.ProxyGroup {
		name := names.ProxyGroup[i].Name
		if names.ProxyGroup[i].Type != "relay" {
			continue
		}
		if err := hops.visit(name).reason(); err != nil {
			config.skipped.Add(0, name, clashReason("relay", err))
		} else if path := hops.relays[name]; len(path) > 1 {
			config.relays = append(config.relays, clashRelay{name: name, path: path})
		}
	}
	return config, true
}

// check converts the proxy alone, and keeps its XHTTP transport.
func (p *clashProxy) check() error {
	if _, _, err := convert.Clash2sing(clash.Clash{Proxies: []clash.Proxies{p.Proxies}}, clash2singmodel.SINGLATEST); err != nil {
		return err
	}
	if p.Type != "vless" || p.raw["network"] != "xhttp" {
		return nil
	}
	var err error
	p.xhttp, err = clashXHTTPTransport(p.Name, p.raw)
	return err
}

// clash returns the config for clash2singbox.
func (c *clashConfig) clash() clash.Clash {
	var result clash.Clash
	for _, proxy := range c.proxies {
		result.Proxies = append(result.Proxies, proxy.Proxies)
	}
	return result
}

func clashText(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

var (
	protocolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)
	// a value of the config in an error, as Go (strconv, netip) and yaml quote it
	valueInError = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"|`.*`")
)

// clashReason tells why a proxy of a type is left out. Like ray2sing's reasons it reaches the user and
// the logs, so it keeps no value of the proxy: not its name, address or keys.
func clashReason(proxyType string, err error) string {
	if !protocolName.MatchString(proxyType) {
		proxyType = "proxy"
	}
	message := err.Error()
	if errors.Is(err, convert.ErrNotSupportType) && strings.HasPrefix(message, "comm: ") {
		return "not supported: " + proxyType
	}
	message = strings.TrimPrefix(strings.TrimPrefix(message, "comm: "), proxyType+": ")
	message = valueInError.ReplaceAllString(message, "<value>")
	// clash2singbox's own errors are in Chinese
	message = strings.ReplaceAll(message, convert.ErrNotSupportType.Error(), "a value is not supported")
	message = strings.ReplaceAll(message, convert.ErrNotSupportPlugin.Error(), "the plugin is not supported")
	message = strings.Join(strings.Fields(message), " ")
	if runes := []rune(message); len(runes) > 200 {
		message = string(runes[:200]) + "…"
	}
	return proxyType + ": " + message
}
