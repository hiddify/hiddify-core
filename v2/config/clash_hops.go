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
	errClashRelay   = errors.New("a proxy of it has a dialer-proxy of its own, or is a relay")
)

// clashHops finds what the names in "dialer-proxy" and in the relay groups stand for.
type clashHops struct {
	proxies map[string]*clashProxy
	groups  map[string]*clash.ProxyGroup
	// broken are the names of the proxies that can not be read
	broken map[string]bool
	// includes are the groups that take proxies without naming them
	includes map[string]clashGroupInclude
	includer *clashIncluder
	nodes    map[string]*clashNode
	relays   map[string][]string
}

// clashNode is what a proxy or a group is as a hop.
type clashNode struct {
	state clashNodeState
	// target is the outbound to connect through, "" for a direct connection
	target string
	err    error
}

type clashNodeState int

const (
	clashVisiting clashNodeState = iota
	clashUsable
	clashUnusable
)

// newClashHops finds every hop, of names in order, so the same config always gets the same. One that was not usable because it came back to a group not decided yet may be
// usable once that is, so the others are looked at again until nothing changes; clashRounds bounds that for
// groups made to need many.
func newClashHops(names []string, proxies map[string]*clashProxy, groups map[string]*clash.ProxyGroup, broken map[string]bool, includes map[string]clashGroupInclude, includer *clashIncluder) *clashHops {
	h := &clashHops{proxies: proxies, groups: groups, broken: broken, includes: includes, includer: includer, nodes: map[string]*clashNode{}, relays: map[string][]string{}}
	const clashRounds = 10
	for range clashRounds {
		before := len(h.nodes)
		for _, name := range names {
			h.visit(name)
		}
		if len(h.nodes) == before {
			break
		}
		usable := make(map[string]*clashNode, len(h.nodes))
		for name, node := range h.nodes {
			if node.state == clashUsable {
				usable[name] = node
			}
		}
		if len(usable) == len(h.nodes) || len(usable) == before {
			break
		}
		h.nodes = usable
	}
	for _, name := range names { // those the last round forgot
		h.visit(name)
	}
	return h
}

// visit decides what name is as a hop. A group is the first of its proxies that can be used, as the profile
// has no groups; one that connects through the group itself can not. A relay is its own outbound.
func (h *clashHops) visit(name string) *clashNode {
	if node := h.nodes[name]; node != nil {
		return node
	}
	node := &clashNode{state: clashVisiting}
	h.nodes[name] = node
	target, err := h.decide(name)
	if node.target, node.err, node.state = target, err, clashUsable; err != nil {
		node.state = clashUnusable
	}
	return node
}

func (h *clashHops) decide(name string) (target string, err error) {
	if proxy := h.proxies[name]; proxy != nil {
		switch {
		case proxy.Type == "direct":
			return "", nil
		case h.broken[name]:
			return "", errClashHop
		case proxy.DialerProxy == "":
			return name, nil
		}
		hop := h.visit(proxy.DialerProxy)
		if err := hop.reason(); err != nil {
			return "", err
		}
		proxy.hop = hop.target
		return name, nil
	}
	if group := h.groups[name]; group != nil {
		if group.Type == "relay" {
			return h.decideRelay(group)
		}
		reason := errClashNoHop
		usable := func(member string) bool {
			hop := h.visit(member)
			if reason = hop.reason(); reason == nil {
				target = hop.target
			}
			return reason == nil
		}
		if slices.ContainsFunc(group.Proxies, usable) {
			return target, nil
		}
		if err := h.includer.each(h.includes[name], usable); err != nil {
			return "", err
		}
		return target, reason
	}
	if name == "DIRECT" || name == "COMPATIBLE" {
		return "", nil
	}
	return "", errClashNoHop
}

func (n *clashNode) reason() error {
	if n.state == clashVisiting {
		return errClashHopLoop
	}
	return n.err
}

// decideRelay reads a relay group: the proxies a connection goes through, in order. One that chains
// nothing is the one proxy it has.
func (h *clashHops) decideRelay(group *clash.ProxyGroup) (target string, err error) {
	var path []string
	for _, member := range group.Proxies {
		hop := h.visit(member)
		if err := hop.reason(); err != nil {
			return "", err
		}
		if hop.target == "" {
			continue // Clash leaves the direct ones out of the path too
		}
		proxy := h.proxies[hop.target]
		if proxy == nil {
			return "", errClashRelay // another relay: Clash has none in a relay either
		}
		if len(path) > 0 {
			// it would run twice with one key, and each would take the server's answers from the other
			if proxy.Type == "wireguard" {
				return "", errClashRelayWG
			}
			if proxy.hop != "" {
				return "", errClashRelay
			}
		}
		path = append(path, hop.target)
	}
	switch len(path) {
	case 0:
		return "", nil
	case 1:
		return path[0], nil
	}
	h.relays[group.Name] = path
	return group.Name, nil
}

// clashRelay is a relay group with the proxies a connection goes through, in order.
type clashRelay struct {
	name string
	path []string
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
	// a name for what is only a part of a relay: the config may have the first choice itself
	free := func(tag string) string {
		if byTag[tag] == nil {
			return tag
		}
		return freeName(tag, 2, func(candidate string) bool { return byTag[candidate] != nil })
	}
	for _, relay := range config.relays {
		hop := relay.path[0]
		for i, member := range relay.path[1:] {
			tag := relay.name
			if i < len(relay.path)-2 {
				tag = free(fmt.Sprintf("%s %d §hide§", relay.name, i+2)) // only the whole path is a proxy to choose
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
				layerTag := free(tag + "-shadowtls")
				object["detour"] = layerTag
				add(below, layerTag)
			}
			add(object, tag)
			if err := setHop(tag, hop); err != nil {
				return nil, err
			}
			hop = tag
		}
	}
	// after the relays: a proxy may connect through one, and what a relay copied has no hop yet
	for _, proxy := range config.proxies {
		if hop := hops[proxy.Name]; hop != "" {
			if err := setHop(proxy.Name, hop); err != nil {
				return nil, err
			}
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
