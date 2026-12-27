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
}

// clashConfig is what a Clash config has for a profile. The names in it are unique (see duplicateNames).
type clashConfig struct {
	proxies []clashProxy
	groups  []clash.ProxyGroup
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
	for i := range document.Groups {
		var group clash.ProxyGroup
		if err := document.Groups[i].Decode(&group); err != nil {
			if group.Type == "relay" {
				config.skipped.Add(0, clashReason("relay", err))
			}
			continue // only the relay groups are used
		}
		names.ProxyGroup = append(names.ProxyGroup, group)
	}
	numberClashDuplicates(&names)

	left := map[string]bool{} // the names of the proxies left out
	for i := range proxies {
		proxies[i].Proxies = names.Proxies[i]
		if failures[i] == nil {
			failures[i] = proxies[i].check()
		}
		if failures[i] != nil {
			left[proxies[i].Name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for i := range proxies {
			if hop := proxies[i].DialerProxy; failures[i] == nil && hop != "" && left[hop] {
				failures[i] = errClashHop
				left[proxies[i].Name], changed = true, true
			}
		}
	}
	for i, proxy := range proxies {
		if failures[i] != nil {
			config.skipped.Add(i+1, clashReason(proxy.Type, failures[i]))
			continue
		}
		config.proxies = append(config.proxies, proxy)
	}
	for _, group := range names.ProxyGroup {
		if group.Type == "relay" && containsAny(group.Proxies, left) {
			config.skipped.Add(0, clashReason(group.Type, errClashHop))
			continue
		}
		config.groups = append(config.groups, group)
	}
	return config, true
}

// errClashHop is why a proxy or a relay group is left out that connects through one that is.
var errClashHop = errors.New("a proxy it connects through could not be read")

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
	result := clash.Clash{ProxyGroup: c.groups}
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

func containsAny(list []string, set map[string]bool) bool {
	for _, item := range list {
		if set[item] {
			return true
		}
	}
	return false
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
