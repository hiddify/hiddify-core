package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/xmdhs/clash2singbox/model/clash"
)

var (
	// errClashHop is why a proxy or a relay group is left out that connects through one that is.
	errClashHop     = errors.New("a proxy it connects through could not be read")
	errClashNoHop   = errors.New("the proxy it connects through was not found")
	errClashHopLoop = errors.New("it connects through itself")
	errClashRelayWG = errors.New("WireGuard can only be the first proxy of a relay")
	errClashRelay   = errors.New("a proxy of it has a dialer-proxy of its own")
)

// clashHops finds what the names in "dialer-proxy" and in the relay groups stand for.
type clashHops struct {
	proxies map[string]*clashProxy
	groups  map[string]*clash.ProxyGroup
	left    map[string]bool // the names of the proxies left out
}

// resolve returns the proxy that name connects through: itself, or for a group the first one of its
// proxies that can be used, as the profile has no groups. It is nil for a direct connection. by is the
// proxy that asks, which a group with it does not mean.
func (h *clashHops) resolve(name string, by string) (*clashProxy, error) {
	return h.resolveIn(name, by, map[string]bool{})
}

func (h *clashHops) resolveIn(name string, by string, seen map[string]bool) (*clashProxy, error) {
	if proxy := h.proxies[name]; proxy != nil {
		switch {
		case h.left[name]:
			return nil, errClashHop
		case name == by:
			return nil, errClashHopLoop
		}
		return proxy, nil
	}
	if group := h.groups[name]; group != nil && group.Type != "relay" && !seen[name] {
		seen[name] = true
		reason := errClashNoHop
		for _, member := range group.Proxies {
			proxy, err := h.resolveIn(member, by, seen)
			if err == nil {
				return proxy, nil
			}
			reason = err
		}
		return nil, reason
	}
	if name == "DIRECT" || name == "COMPATIBLE" {
		return nil, nil
	}
	return nil, errClashNoHop
}

// loops reports whether proxy comes back to itself by the hops found so far.
func (h *clashHops) loops(proxy *clashProxy) bool {
	hop := proxy.hop
	for range h.proxies {
		if hop == "" {
			return false
		}
		if hop == proxy.Name {
			return true
		}
		hop = h.proxies[hop].hop
	}
	return false // a loop further on, which proxy is not in: its hop is left out, and then proxy
}

// clashRelay is a relay group: the proxies a connection goes through, in order.
type clashRelay struct {
	name string
	path []string
}

// relay reads a relay group. The path is shorter than two for one that chains nothing.
func (h *clashHops) relay(group *clash.ProxyGroup) (clashRelay, error) {
	relay := clashRelay{name: group.Name}
	for _, member := range group.Proxies {
		proxy, err := h.resolve(member, "")
		if err != nil {
			return relay, err
		}
		if proxy == nil {
			continue // Clash leaves the direct ones out of the path too
		}
		if len(relay.path) > 0 {
			// it would run twice with one key, and each would take the server's answers from the other
			if proxy.Type == "wireguard" {
				return relay, errClashRelayWG
			}
			if proxy.hop != "" {
				return relay, errClashRelay
			}
		}
		relay.path = append(relay.path, proxy.Name)
	}
	return relay, nil
}

// addClashHops makes the proxies of config in output connect through their hops. clash2singbox does it
// for WireGuard alone: every other proxy connected straight to its server, from the user's address.
// It makes the proxies of the relay groups too: clash2singbox turned their order around.
func addClashHops(config *clashConfig, output []byte) ([]byte, error) {
	hops := map[string]string{}
	for _, proxy := range config.proxies {
		if proxy.hop != "" {
			hops[proxy.Name] = proxy.hop
		}
	}
	if len(hops) == 0 && len(config.relays) == 0 {
		return output, nil
	}
	var tree map[string]any
	if err := json.Unmarshal(output, &tree); err != nil {
		return nil, err
	}
	outbounds, _ := tree["outbounds"].([]any)
	endpoints, _ := tree["endpoints"].([]any)
	byTag := map[string]map[string]any{}
	for _, item := range slices.Concat(outbounds, endpoints) {
		if object, isObject := item.(map[string]any); isObject {
			tag, _ := object["tag"].(string)
			byTag[tag] = object
		}
	}
	// setHop sets the detour of the layer of a proxy that dials: a ShadowTLS one is below it.
	setHop := func(tag string, hop string) error {
		object := byTag[tag]
		if layer, _ := object["detour"].(string); byTag[layer]["type"] == "shadowtls" {
			object = byTag[layer]
		}
		if object == nil || byTag[hop] == nil {
			return fmt.Errorf("a hop has no outbound")
		}
		object["detour"] = hop
		return nil
	}
	add := func(object map[string]any, tag string) {
		object["tag"] = tag
		byTag[tag] = object
		outbounds = append(outbounds, object)
	}
	for _, proxy := range config.proxies {
		if hop := hops[proxy.Name]; hop != "" {
			if err := setHop(proxy.Name, hop); err != nil {
				return nil, err
			}
		}
	}
	for _, relay := range config.relays {
		hop := relay.path[0]
		for i, member := range relay.path[1:] {
			tag := relay.name
			if i < len(relay.path)-2 {
				tag = fmt.Sprintf("%s %d §hide§", relay.name, i+2) // only the whole path is a proxy to choose
			}
			original := byTag[member]
			if original == nil {
				return nil, fmt.Errorf("a hop has no outbound")
			}
			layer, _ := original["detour"].(string)
			object, err := copyJSONObject(original)
			if err != nil {
				return nil, err
			}
			if byTag[layer]["type"] == "shadowtls" {
				below, err := copyJSONObject(byTag[layer])
				if err != nil {
					return nil, err
				}
				object["detour"] = tag + "-shadowtls"
				add(below, tag+"-shadowtls")
			}
			add(object, tag)
			if err := setHop(tag, hop); err != nil {
				return nil, err
			}
			hop = tag
		}
	}
	tree["outbounds"] = outbounds
	return json.Marshal(tree)
}

func copyJSONObject(object map[string]any) (copied map[string]any, err error) {
	content, err := json.Marshal(object)
	if err == nil {
		err = json.Unmarshal(content, &copied)
	}
	return copied, err
}
