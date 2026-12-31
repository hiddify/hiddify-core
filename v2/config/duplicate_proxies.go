package config

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sagernet/sing-box/option"
)

// A subscription may list a proxy more than once, and each one was shown, tested and picked as a server
// of its own (hiddify-app#3197). When a profile is read, a proxy with the name the app shows, the
// options and the hops of one before it is left out, with the hidden hops only it used, and what
// referred to it refers to that one.
//
// The same server under another name stays: panels tell the traffic and days left in names, and the
// user's filters and rules pick proxies by name. The filter's drop-duplicates leaves those out too.

// dropRepeatedProxies removes from options, a profile as read, the proxies that repeat one before them.
func dropRepeatedProxies(ctx context.Context, options *option.Options) error {
	if !hasRepeatedNames(options) {
		return nil
	}
	raw, err := options.MarshalJSONContext(ctx)
	if err != nil {
		return err
	}
	var tree map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber() // numbers go back as they came
	if err := decoder.Decode(&tree); err != nil {
		return err
	}
	rename := repeatedProxies(tree)
	if len(rename) == 0 {
		return nil
	}
	left := removeProxies(tree, func(tag string) bool { return rename[tag] != "" })
	renameReferences(tree, rename)
	dropRepeatedMembers(tree)
	// the hidden hops of the proxies left out, and theirs, that no other proxy goes through
	for len(left) > 0 {
		hops, used := referencesIn(left), referencesIn(tree)
		left = removeProxies(tree, func(tag string) bool {
			return hops[tag] && !used[tag] && strings.Contains(tag, "§hide§")
		})
	}
	if raw, err = json.Marshal(tree); err != nil {
		return err
	}
	var rest option.Options
	if err := rest.UnmarshalJSONContext(ctx, raw); err != nil {
		return err
	}
	*options = rest
	return nil
}

// shownName is what of a proxy's tag tells it from another one with the same options: the name the app
// shows, and whether it is the profile's §default§ one. The number of a repeated name does not.
func shownName(tag string) string {
	if strings.Contains(tag, "§default§") {
		return ProxyDisplayName(tag) + "§default§"
	}
	return ProxyDisplayName(tag)
}

// hasRepeatedNames spares most profiles the look at every option.
func hasRepeatedNames(options *option.Options) bool {
	tags := UserProxyTags(options)
	names := make(map[string]bool, len(tags))
	for _, tag := range tags {
		names[shownName(tag)] = true
	}
	return len(names) < len(tags)
}

// repeatedProxies maps the tag of each proxy in tree that repeats one before it to the tag of that one.
func repeatedProxies(tree map[string]any) map[string]string {
	first, rename := map[string]string{}, map[string]string{}
	for _, item := range ProxyItems(tree) {
		key := shownName(item.Tag) + "\x00" + item.Fingerprint
		if tag, repeated := first[key]; repeated {
			rename[item.Tag] = tag
		} else {
			first[key] = item.Tag
		}
	}
	return rename
}

// removeProxies takes the outbounds and endpoints whose tag remove names out of tree and returns them.
func removeProxies(tree map[string]any, remove func(tag string) bool) (removed []any) {
	for _, key := range []string{"outbounds", "endpoints"} {
		if list, ok := tree[key].([]any); ok {
			tree[key] = slices.DeleteFunc(list, func(entry any) bool {
				object, _ := entry.(map[string]any)
				tag, _ := object["tag"].(string)
				if !remove(tag) {
					return false
				}
				removed = append(removed, entry)
				return true
			})
		}
	}
	return removed
}

// referencesIn are the tags the references in value name (referenceKeys).
func referencesIn(value any) map[string]bool {
	tags := map[string]bool{}
	walkJSON(value, func(_ map[string]any, key string, field any) bool {
		if !referenceKeys[key] {
			return true
		}
		list, isList := field.([]any)
		if !isList {
			list = []any{field}
		}
		for _, item := range list {
			tags[referenceTag(item)] = true // "" for the top-level outbounds, which are walked
		}
		return true
	})
	return tags
}

// dropRepeatedMembers leaves each member once in the groups of tree, whose repeated proxies now have the
// tag of the first one.
func dropRepeatedMembers(tree map[string]any) {
	groups, _ := tree["outbounds"].([]any)
	for _, entry := range groups {
		group, _ := entry.(map[string]any)
		members, ok := group["outbounds"].([]any)
		if !ok {
			continue
		}
		seen := map[string]bool{}
		group["outbounds"] = slices.DeleteFunc(members, func(member any) bool {
			key, _ := json.Marshal(member) // a tag, or an object with one and its parameters
			if seen[string(key)] {
				return true
			}
			seen[string(key)] = true
			return false
		})
	}
}
