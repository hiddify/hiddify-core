package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/sagernet/sing-box/option"
)

// Stable tags across profile updates.
//
// The share links of a profile are numbered by their position ("name § 59"). A subscription
// update that adds, removes or reorders a link renumbers every link after it, so every proxy
// looked changed: the hot reload replaced them all, their pings went back to cached, and the
// whole list was tested again, which also made keep top pick anew. StableProxyTags gives a proxy
// of the new profile the tag it had in the previous one when its options are the same, and those of
// the proxies it connects through (their tags aside: they are renamed too), so the
// hot reload keeps its instance and its ping. A new proxy whose tag an old one took gets a free
// number. References follow the renaming: detours, group members, route and selector targets.
//
// A server that the panel only renamed is the same proxy, and keeps its tag too: its connections, its
// ping and the user's pick stay. Its name for people, and for the filters they write, is the one of the
// profile as it is now (ProxyNames); the tag kept showing the old one.

// StableProxyTags renames the profile's proxies in input to the tags they had in previous (the
// ProxyItems of the profile as last built, nil the first time), when their options are the same.
// It returns input's proxies with their tags as they are now, for the next time, and how many
// were renamed.
func StableProxyTags(ctx context.Context, input *option.Options, previous []ProxyItem) ([]ProxyItem, int, error) {
	if input == nil {
		return nil, 0, nil
	}
	raw, err := input.MarshalJSONContext(ctx)
	if err != nil {
		return nil, 0, err
	}
	var tree map[string]any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, 0, err
	}
	items := ProxyItems(tree)
	rename := stableRenaming(previous, items)
	if len(rename) == 0 {
		return items, 0, nil
	}
	renameReferences(tree, rename)
	renamed, err := json.Marshal(tree)
	if err != nil {
		return nil, 0, err
	}
	var options option.Options
	if err := options.UnmarshalJSONContext(ctx, renamed); err != nil {
		return nil, 0, err
	}
	*input = options
	for i := range items {
		if to, ok := rename[items[i].Tag]; ok {
			items[i].inProfile, items[i].Tag = items[i].Tag, to
		}
	}
	return items, len(rename), nil
}

// ProxyItem is a proxy of a profile: its tag and its fingerprint, a hash of its options but the
// tags, with the fingerprint of what it connects through: two ways to one server are two proxies, and
// one taken for the other gave the user's pick another exit, or another country to pass. Keep top keeps
// its pick by the same fingerprint.
type ProxyItem struct {
	Tag         string
	Fingerprint string
	// own is the fingerprint without what it connects through
	own string
	// inProfile is the tag in the profile as it is now, when Tag is an older one
	inProfile string
}

// profileTag is the tag that the profile gives the proxy now.
func (i ProxyItem) profileTag() string {
	if i.inProfile != "" {
		return i.inProfile
	}
	return i.Tag
}

// ProxyNames are the tags that a profile gives its proxies now, by the older tags they run with. Only
// those with another name are in it, not those that only got another number.
type ProxyNames map[string]string

// NamesOf are the names of items, as StableProxyTags returned them.
func NamesOf(items []ProxyItem) ProxyNames {
	var names ProxyNames
	for _, item := range items {
		if now := item.profileTag(); ProxyDisplayName(now) != ProxyDisplayName(item.Tag) {
			if names == nil {
				names = ProxyNames{}
			}
			names[item.Tag] = now
		}
	}
	return names
}

// Of is the tag to read the name of a proxy from: the profile's of now, or tag itself.
func (n ProxyNames) Of(tag string) string {
	if now, renamed := n[tag]; renamed {
		return now
	}
	return tag
}

type proxyNamesKey struct{}

// WithProxyNames has a build with ctx match the user's filters with names.
func WithProxyNames(ctx context.Context, names ProxyNames) context.Context {
	return context.WithValue(ctx, proxyNamesKey{}, names)
}

func proxyNames(ctx context.Context) ProxyNames {
	names, _ := ctx.Value(proxyNamesKey{}).(ProxyNames)
	return names
}

// Fingerprints are the items by tag, as keep top keeps them.
func Fingerprints(items []ProxyItem) map[string]string {
	fingerprints := make(map[string]string, len(items))
	for _, item := range items {
		fingerprints[item.Tag] = item.Fingerprint
	}
	return fingerprints
}

// profileItems are ProxyItems of a profile's options.
func profileItems(ctx context.Context, input *option.Options) ([]ProxyItem, error) {
	raw, err := input.MarshalJSONContext(ctx)
	if err != nil {
		return nil, err
	}
	var tree map[string]any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	return ProxyItems(tree), nil
}

// ProxyItems are the profile's proxies in tree, the profile's options as a JSON tree.
func ProxyItems(tree map[string]any) []ProxyItem {
	var items []ProxyItem
	objects := map[string]map[string]any{}
	for _, key := range []string{"outbounds", "endpoints"} {
		list, _ := tree[key].([]any)
		for _, entry := range list {
			object, _ := entry.(map[string]any)
			tag, _ := object["tag"].(string)
			typ, _ := object["type"].(string)
			if tag == "" {
				continue
			}
			objects[tag] = object
			if isUserProxy(tag, typ) {
				items = append(items, ProxyItem{Tag: tag})
			}
		}
	}
	fingerprints := map[string]string{}
	for i := range items {
		items[i].Fingerprint = fingerprintOf(items[i].Tag, objects, fingerprints)
		items[i].own = fingerprints[ownFingerprint+items[i].Tag]
	}
	return items
}

// ownFingerprint is before a tag in the fingerprints made for the one of its options alone.
const ownFingerprint = "own\x00"

// fingerprintOf is the fingerprint of the outbound or endpoint tag (see ProxyItem); done has those made.
func fingerprintOf(tag string, objects map[string]map[string]any, done map[string]string) string {
	if tag == "" {
		return ""
	}
	if fingerprint, ok := done[tag]; ok {
		return fingerprint
	}
	object, ok := objects[tag]
	if !ok {
		return "missing"
	}
	done[tag] = "loop" // for one that comes back to itself, which the engine refuses
	copied := make(map[string]any, len(object))
	for k, v := range object {
		if k != "tag" && k != "detour" && k != "handshake_detour" {
			copied[k] = v
		}
	}
	hops := []string{referenceTag(object["detour"]), referenceTag(object["handshake_detour"])}
	// a warp endpoint's masque.handshake_detour names a numbered helper, as a detour does
	if masque, ok := copied["masque"].(map[string]any); ok && masque["handshake_detour"] != nil {
		stripped := make(map[string]any, len(masque))
		for k, v := range masque {
			if k != "handshake_detour" {
				stripped[k] = v
			}
		}
		copied["masque"] = stripped
		hops = append(hops, referenceTag(masque["handshake_detour"]))
	}
	hash := sha256.New()
	content, _ := json.Marshal(copied) // encoding/json sorts the keys; what it made of JSON can be written
	hash.Write(content)
	done[ownFingerprint+tag] = hex.EncodeToString(hash.Sum(nil))
	for _, hop := range hops {
		hash.Write([]byte{0})
		hash.Write([]byte(fingerprintOf(hop, objects, done)))
	}
	done[tag] = hex.EncodeToString(hash.Sum(nil))
	return done[tag]
}

// stableRenaming maps the new tags to the old ones of the same proxies (matchedTags), and a new proxy
// whose tag an old one takes to a free one.
func stableRenaming(oldItems, newItems []ProxyItem) map[string]string {
	matched := matchedTags(oldItems, newItems)
	rename := make(map[string]string)
	taken := make(map[string]bool)
	for tag, oldTag := range matched {
		taken[oldTag] = true
		if oldTag != tag {
			rename[tag] = oldTag
		}
	}
	if len(rename) == 0 {
		return rename
	}
	// a new proxy keeps its tag unless a matched one took it
	highest := highestTagNumber(oldItems, newItems)
	for _, item := range newItems {
		tag := item.Tag
		if _, isOld := matched[tag]; isOld {
			continue
		}
		if !taken[tag] {
			taken[tag] = true
			continue
		}
		base, _, _ := splitNumberedTag(tag)
		candidate := freeName(base, highest+1, func(name string) bool { return taken[name] })
		taken[candidate] = true
		rename[tag] = candidate
		_, highest, _ = splitNumberedTag(candidate)
	}
	return rename
}

// matchedTags maps the tags of the new items that are proxies of the old ones too to the tags they have
// there. Of several with the same options those with the same name belong together; what is left goes in
// order of appearance.
func matchedTags(oldItems, newItems []ProxyItem) map[string]string {
	matched := make(map[string]string)
	taken := make(map[string]bool)
	match := func(items []ProxyItem, key func(ProxyItem) string) (unmatched []ProxyItem) {
		oldTags := make(map[string][]string)
		for _, item := range oldItems {
			if !taken[item.Tag] {
				oldTags[key(item)] = append(oldTags[key(item)], item.Tag)
			}
		}
		for _, item := range items {
			if tags := oldTags[key(item)]; len(tags) > 0 {
				oldTags[key(item)] = tags[1:]
				taken[tags[0]] = true
				matched[item.Tag] = tags[0]
				continue
			}
			unmatched = append(unmatched, item)
		}
		return unmatched
	}
	unmatched := match(newItems, func(item ProxyItem) string {
		return item.Fingerprint + ProxyDisplayName(item.profileTag())
	})
	unmatched = match(unmatched, func(item ProxyItem) string { return item.Fingerprint })
	sameButTheirHops(unmatched, oldItems, taken, func(item ProxyItem, oldTag string) {
		matched[item.Tag] = oldTag
	})
	return matched
}

// TagInProfile is the tag that input, the profile as saved now, has for the proxy that runs as tag; running
// are the proxies as StableProxyTags returned them for the run. A tag alone does not tell: a running proxy
// keeps the tag it had before an update that renamed or renumbered it, and another one of the saved profile
// may have that tag now. A proxy whose options changed too is known by its name, when no other proxy has it on
// either side. Empty when the profile does not have the proxy.
func TagInProfile(ctx context.Context, input *option.Options, running []ProxyItem, tag string) (string, error) {
	saved, err := profileItems(ctx, input)
	if err != nil {
		return "", err
	}
	matched := matchedTags(running, saved)
	for _, item := range saved {
		if runningTag, runs := matched[item.Tag]; runs && runningTag == tag {
			return item.Tag, nil
		}
	}
	name, _, _ := splitNumberedTag(NamesOf(running).Of(tag))
	named := func(items []ProxyItem) (tags []string) {
		for _, item := range items {
			if itemName, _, _ := splitNumberedTag(item.profileTag()); itemName == name {
				tags = append(tags, item.Tag)
			}
		}
		return tags
	}
	inRunning, inSaved := named(running), named(saved)
	if len(inRunning) == 1 && inRunning[0] == tag && len(inSaved) == 1 {
		if _, isOther := matched[inSaved[0]]; !isOther {
			return inSaved[0], nil
		}
	}
	return "", nil
}

// sameButTheirHops tells the old tags of the proxies whose hop changed, such as a front server that got
// another address: the one that is like it in everything else, its name included, when there is no other on
// either side it could be taken for.
func sameButTheirHops(unmatched, oldItems []ProxyItem, taken map[string]bool, found func(item ProxyItem, oldTag string)) {
	like := func(item ProxyItem) string {
		name, _, _ := splitNumberedTag(item.profileTag())
		return item.own + name
	}
	oldTags, newItems := map[string][]string{}, map[string][]ProxyItem{}
	for _, item := range oldItems {
		if !taken[item.Tag] {
			oldTags[like(item)] = append(oldTags[like(item)], item.Tag)
		}
	}
	for _, item := range unmatched {
		newItems[like(item)] = append(newItems[like(item)], item)
	}
	for key, items := range newItems {
		if tags := oldTags[key]; len(items) == 1 && len(tags) == 1 {
			found(items[0], tags[0])
		}
	}
}

// splitNumberedTag splits a numbered tag ("x § 12") into its name and number; numbered is false
// for a plain tag, whose name is the tag.
func splitNumberedTag(tag string) (name string, n int, numbered bool) {
	parts := strings.SplitN(tag, " § ", 2)
	if len(parts) < 2 {
		return tag, 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	return parts[0], n, err == nil
}

// highestTagNumber is the highest number of the numbered tags in lists.
func highestTagNumber(lists ...[]ProxyItem) int {
	highest := 0
	for _, items := range lists {
		for _, item := range items {
			if _, n, numbered := splitNumberedTag(item.Tag); numbered && n > highest {
				highest = n
			}
		}
	}
	return highest
}

// referenceKeys hold a tag: an outbound's detour, a group's members and default, a route
// rule's or the DNS's outbound, the route's final, and the helper of a MASQUE handshake.
var referenceKeys = map[string]bool{"detour": true, "handshake_detour": true, "outbounds": true, "default": true, "outbound": true, "final": true}

// renameReferences renames the tags of the outbounds and endpoints, and every reference to them,
// in the whole tree. A renaming is applied at once, so a swap of two tags is right.
func renameReferences(tree map[string]any, rename map[string]string) {
	for _, key := range []string{"outbounds", "endpoints"} {
		list, _ := tree[key].([]any)
		for _, entry := range list {
			if object, ok := entry.(map[string]any); ok {
				if tag, ok := object["tag"].(string); ok {
					if to, renamed := rename[tag]; renamed {
						object["tag"] = to
					}
				}
			}
		}
	}
	walkJSON(tree, func(object map[string]any, key string, field any) bool {
		if !referenceKeys[key] {
			return true
		}
		if tag := referenceTag(field); tag != "" {
			if to, renamed := rename[tag]; renamed {
				object[key] = withReferenceTag(field, to)
			}
			return false
		}
		return !renameMembers(field, rename) // the top-level outbounds list, of objects, is walked
	})
}

// renameMembers renames the tags of a list of them in place (a group's members) and reports
// whether field was one; the top-level outbounds list, of objects, is not.
func renameMembers(field any, rename map[string]string) bool {
	list, ok := field.([]any)
	if !ok {
		return false
	}
	tags := false
	for i, item := range list {
		if tag := referenceTag(item); tag != "" {
			tags = true
			if to, renamed := rename[tag]; renamed {
				list[i] = withReferenceTag(item, to)
			}
		}
	}
	return tags
}
