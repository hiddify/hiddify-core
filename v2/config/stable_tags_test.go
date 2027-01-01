package config

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/stretchr/testify/require"
)

func parseOptions(t *testing.T, ctx context.Context, content string) *option.Options {
	t.Helper()
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, []byte(content))
	require.NoError(t, err)
	return &options
}

// previousItems are the proxy items of a profile as last built, what StableProxyTags is given.
func previousItems(t *testing.T, ctx context.Context, options *option.Options) []ProxyItem {
	t.Helper()
	items, _, err := StableProxyTags(ctx, options, nil)
	require.NoError(t, err)
	return items
}

func itemTags(items []ProxyItem) []string {
	tags := make([]string, 0, len(items))
	for _, item := range items {
		tags = append(tags, item.Tag)
	}
	return tags
}

// ss is a shadowsocks outbound of a profile, as JSON; ssVia dials through detour.
func ss(tag, server string, port int) string {
	return fmt.Sprintf(`{"type": "shadowsocks", "tag": %q, "server": %q, "server_port": %d, "method": "aes-128-gcm", "password": "p"}`, tag, server, port)
}

func ssVia(tag, server string, port int, detour string) string {
	return ss(tag, server, port)[:len(ss(tag, server, port))-1] + fmt.Sprintf(`, "detour": %q}`, detour)
}

func tagsOf(options *option.Options) []string {
	var tags []string
	for _, out := range options.Outbounds {
		tags = append(tags, out.Tag)
	}
	return tags
}

// A subscription update that adds a link renumbers the links after it. The proxies that did not
// change keep the tags they had, so the hot reload keeps them and their pings, and the references
// to them follow.
func TestStableProxyTagsKeepTheOldTagsOfUnchangedProxies(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	previous := parseOptions(t, ctx, `{"outbounds": [`+ss("a § 0", "a.example.com", 443)+", "+ss("b § 1", "b.example.com", 443)+", "+ss("c § 2", "c.example.com", 443)+`, {"type": "selector", "tag": "g", "outbounds": ["a § 0", "b § 1", "c § 2"], "default": "b § 1"}]}`)
	// n is new and first, so every old link moved one up; c changed its port
	input := parseOptions(t, ctx, `{"outbounds": [`+ss("n § 0", "n.example.com", 443)+", "+ss("a § 1", "a.example.com", 443)+", "+ss("b § 2", "b.example.com", 443)+", "+ss("c § 3", "c.example.com", 8443)+`, {"type": "selector", "tag": "g", "outbounds": ["n § 0", "a § 1", "b § 2", "c § 3"], "default": "b § 2"}], "route": {"rules": [{"domain": ["x.example.com"], "outbound": "a § 1"}], "final": "b § 2"}}`)
	items, renamed, err := StableProxyTags(ctx, input, previousItems(t, ctx, previous))
	require.NoError(t, err)
	require.Equal(t, 2, renamed, "a and b take their old tags; n and the changed c keep theirs")
	require.Equal(t, []string{"n § 0", "a § 0", "b § 1", "c § 3"}, itemTags(items), "the items for the next time carry the tags as they are now")
	require.Equal(t, []string{"n § 0", "a § 0", "b § 1", "c § 3", "g"}, tagsOf(input))
	selector := input.Outbounds[4].Options.(*option.SelectorOutboundOptions)
	require.Equal(t, []string{"n § 0", "a § 0", "b § 1", "c § 3"}, option.OutboundTags(selector.Outbounds))
	require.Equal(t, "b § 1", selector.Default.Tag)
	require.Equal(t, "a § 0", input.Route.Rules[0].DefaultOptions.RouteOptions.Outbound.Tag)
	require.Equal(t, "b § 1", input.Route.Final.Tag)

	// nothing changed: nothing renamed
	again := parseOptions(t, ctx, `{"outbounds": [`+ss("a § 0", "a.example.com", 443)+`]}`)
	_, renamed, err = StableProxyTags(ctx, again, previousItems(t, ctx, parseOptions(t, ctx, `{"outbounds": [`+ss("a § 0", "a.example.com", 443)+`]}`)))
	require.NoError(t, err)
	require.Equal(t, 0, renamed)
}

// A server that the panel only renamed keeps its tag, and with it its connections, its ping and the user's
// pick. People read, and filter by, the name it has now (#280).
func TestProxyNamesAreThoseOfTheProfile(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	profile := func(outbounds ...string) *option.Options {
		return parseOptions(t, ctx, `{"outbounds": [`+strings.Join(outbounds, ", ")+`]}`)
	}
	items := previousItems(t, ctx, profile(ss("Germany § 0", "a.example.com", 443), ss("Netherlands § 1", "b.example.com", 443)))
	require.Empty(t, NamesOf(items))

	input := profile(ss("New § 0", "n.example.com", 443), ss("🇫🇷 Paris § 1", "a.example.com", 443), ss("Netherlands § 2", "b.example.com", 443))
	items, _, err := StableProxyTags(ctx, input, items)
	require.NoError(t, err)
	require.Equal(t, []string{"New § 0", "Germany § 0", "Netherlands § 1"}, tagsOf(input))
	names := NamesOf(items)
	require.Equal(t, ProxyNames{"Germany § 0": "🇫🇷 Paris § 1"}, names, "another number is no other name")

	named := WithProxyNames(ctx, names)
	for name, tc := range map[string]struct {
		hopt HiddifyOptions
		want map[string]bool
	}{
		"new name":    {HiddifyOptions{KeepNames: []string{"paris"}}, map[string]bool{"Germany § 0": true}},
		"old name":    {HiddifyOptions{KeepNames: []string{"germany"}}, map[string]bool{}},
		"new country": {HiddifyOptions{KeepCountries: []string{"FR"}}, map[string]bool{"Germany § 0": true}},
	} {
		require.Equal(t, tc.want, FilteredProxies(named, input, &tc.hopt), name)
	}

	// the next update knows them still, and a second new name replaces the first
	input = profile(ss("Lyon § 0", "a.example.com", 443), ss("New § 1", "n.example.com", 443))
	items, _, err = StableProxyTags(ctx, input, items)
	require.NoError(t, err)
	require.Equal(t, ProxyNames{"Germany § 0": "Lyon § 0"}, NamesOf(items))
	// and the old name again is none to tell
	input = profile(ss("Germany § 5", "a.example.com", 443))
	items, _, err = StableProxyTags(ctx, input, items)
	require.NoError(t, err)
	require.Equal(t, []string{"Germany § 0"}, tagsOf(input))
	require.Empty(t, NamesOf(items))
}

// Two names of one server, turned around: each keeps its own tag.
func TestStableProxyTagsGoWithTheirName(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	a, b := ss("A § 0", "x.example.com", 443), ss("B § 1", "x.example.com", 443)
	input := parseOptions(t, ctx, `{"outbounds": [`+ss("B § 0", "x.example.com", 443)+", "+ss("A § 1", "x.example.com", 443)+`]}`)
	items, _, err := StableProxyTags(ctx, input, previousItems(t, ctx, parseOptions(t, ctx, `{"outbounds": [`+a+", "+b+`]}`)))
	require.NoError(t, err)
	require.Equal(t, []string{"B § 1", "A § 0"}, tagsOf(input))
	require.Empty(t, NamesOf(items))
}

// A rule with a proxy filter goes by the name of now too.
func TestRouteRuleFiltersByTheNewName(t *testing.T) {
	ctx := WithProxyNames(libbox.BaseContext(nil), ProxyNames{"proxy-a": "Paris"})
	hopt := chainTestOptions(t, `{"strict-proxy-filter":true,"route-rule":{"rules":[{"enabled":true,"outbound":"proxy","domain_suffix":["x.test"],"proxy_filter":"^paris$"}]}}`)
	options, err := BuildConfig(ctx, hopt, &ReadOptions{Content: chainTestProfile})
	require.NoError(t, err)
	found := false
	for _, rule := range options.Route.Rules {
		if slices.Contains(rule.DefaultOptions.DomainSuffix, "x.test") && rule.DefaultOptions.RouteOptions.Outbound.Tag == "proxy-a" {
			found = true
		}
	}
	require.True(t, found, "the rule goes to the proxy with that name")
}

// A chain's links dial through the previous link: the tag of the detour is not part of the
// fingerprint, and it is renamed with the link it names.
func TestStableProxyTagsFollowTheDetourOfAChain(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	previous := parseOptions(t, ctx, `{"outbounds": [`+ss("first § 0", "1.example.com", 443)+", "+ssVia("second § 0", "2.example.com", 443, "first § 0")+`]}`)
	input := parseOptions(t, ctx, `{"outbounds": [`+ss("new § 0", "0.example.com", 443)+", "+ss("first § 1", "1.example.com", 443)+", "+ssVia("second § 1", "2.example.com", 443, "first § 1")+`]}`)
	_, _, err := StableProxyTags(ctx, input, previousItems(t, ctx, previous))
	require.NoError(t, err)
	require.Equal(t, []string{"new § 0", "first § 0", "second § 0"}, tagsOf(input))
	require.Equal(t, "first § 0", input.Outbounds[2].Options.(*option.ShadowsocksOutboundOptions).DialerOptions.Detour.Tag)
}

// A new proxy that got the tag an unchanged one had takes a free number instead.
func TestStableProxyTagsGiveANewProxyAFreeNumber(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	previous := parseOptions(t, ctx, `{"outbounds": [`+ss("x § 0", "a.example.com", 443)+`]}`)
	input := parseOptions(t, ctx, `{"outbounds": [`+ss("x § 0", "new.example.com", 443)+", "+ss("x § 1", "a.example.com", 443)+`]}`)
	_, renamed, err := StableProxyTags(ctx, input, previousItems(t, ctx, previous))
	require.NoError(t, err)
	require.Equal(t, 2, renamed)
	require.Equal(t, []string{"x § 2", "x § 0"}, tagsOf(input))
}

// References with parameters are renamed too, and keep the parameters.
func TestStableProxyTagsRenameReferencesWithParameters(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	const wireGuard = `{"type": "wireguard", "tag": %q, "address": ["10.0.0.2/32"], "private_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=", "peers": [{"tag": "home", "address": "192.0.2.1", "port": 51820, "public_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAI="}]}`
	previous := parseOptions(t, ctx, `{"endpoints": [`+fmt.Sprintf(wireGuard, "wg § 0")+`]}`)
	input := parseOptions(t, ctx, `{"endpoints": [`+fmt.Sprintf(wireGuard, "wg § 1")+`], "outbounds": [{"type": "selector", "tag": "g", "outbounds": [{"tag": "wg § 1", "peer": "home"}]}], "route": {"final": {"tag": "wg § 1", "peer": "home"}}}`)
	_, renamed, err := StableProxyTags(ctx, input, previousItems(t, ctx, previous))
	require.NoError(t, err)
	require.Equal(t, 1, renamed)
	for _, reference := range []option.OutboundReference{input.Route.Final, input.Outbounds[0].Options.(*option.SelectorOutboundOptions).Outbounds[0]} {
		require.Equal(t, "wg § 0", reference.Tag)
		require.JSONEq(t, `{"peer": "home"}`, string(reference.Parameters))
	}
}

// Two ways to one server: the update that turned their order around, or left one out, gave one the name of
// the other, and the user's pick went through another hop.
func TestStableProxyTagsTellTheWaysToOneServerApart(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	de, ir := ss("DE", "de.example.com", 443), ss("IR", "ir.example.com", 443)
	viaDE, viaIR := ssVia("via DE", "exit.example.com", 443, "DE"), ssVia("via IR", "exit.example.com", 443, "IR")
	config := func(outbounds ...string) *option.Options {
		return parseOptions(t, ctx, `{"outbounds": [`+strings.Join(outbounds, ", ")+`]}`)
	}
	for name, input := range map[string]*option.Options{
		"turned around": config(ir, viaIR, viaDE, de),
		"one left":      config(de, ir, viaIR),
	} {
		_, _, err := StableProxyTags(ctx, input, previousItems(t, ctx, config(de, ir, viaDE, viaIR)))
		require.NoError(t, err)
		for _, out := range input.Outbounds {
			if strings.HasPrefix(out.Tag, "via ") {
				require.Equal(t, strings.TrimPrefix(out.Tag, "via "), out.Options.(*option.ShadowsocksOutboundOptions).Detour.Tag, name)
			}
		}
	}
}

// The front server of a chain got another address while a new link moved the numbers: the proxy behind it is
// still the user's pick. Two that could be taken for each other are not guessed at.
func TestStableProxyTagsKeepAProxyWhoseHopChanged(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	config := func(outbounds ...string) *option.Options {
		return parseOptions(t, ctx, `{"outbounds": [`+strings.Join(outbounds, ", ")+`]}`)
	}
	previous := previousItems(t, ctx, config(ss("front § 0", "old.example.com", 443), ssVia("exit § 1", "exit.example.com", 443, "front § 0")))
	input := config(ss("new § 0", "new.example.com", 443), ss("front § 1", "moved.example.com", 443), ssVia("exit § 2", "exit.example.com", 443, "front § 1"))
	_, _, err := StableProxyTags(ctx, input, previous)
	require.NoError(t, err)
	require.Equal(t, []string{"new § 0", "front § 1", "exit § 1"}, tagsOf(input)[:3])

	previous = previousItems(t, ctx, config(ss("a § 0", "a.example.com", 443), ssVia("exit § 1", "exit.example.com", 443, "a § 0"),
		ss("b § 2", "b.example.com", 443), ssVia("exit § 3", "exit.example.com", 443, "b § 2")))
	input = config(ss("n § 0", "n.example.com", 443), ss("a § 1", "a2.example.com", 443), ssVia("exit § 2", "exit.example.com", 443, "a § 1"),
		ss("b § 3", "b2.example.com", 443), ssVia("exit § 4", "exit.example.com", 443, "b § 3"))
	_, _, err = StableProxyTags(ctx, input, previous)
	require.NoError(t, err)
	require.Equal(t, []string{"n § 0", "a § 1", "exit § 2", "b § 3", "exit § 4"}, tagsOf(input))
}

// A running proxy is found in the saved profile by what it is, not by its tag: an update may have renamed
// it, or given its tag to another proxy (hiddify-app#3154).
func TestTagInProfile(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	profile := func(outbounds ...string) *option.Options {
		return parseOptions(t, ctx, `{"outbounds": [`+strings.Join(outbounds, ", ")+`]}`)
	}
	running := previousItems(t, ctx, profile(
		ss("NL | 1", "a.example.com", 443),
		ss("x § 1", "b.example.com", 443),
		ss("x § 2", "c.example.com", 443),
		ssVia("via", "d.example.com", 443, "x § 2"),
		ss("moved", "e.example.com", 443),
		ss("gone", "f.example.com", 443),
		ss("same § 6", "g.example.com", 443),
		ss("same § 7", "g.example.com", 443),
	))
	saved := profile(
		ss("x § 0", "new.example.com", 443),
		ss("NL | 2", "a.example.com", 443), // renamed
		ss("x § 2", "b.example.com", 443),  // took the tag the next one runs with
		ss("x § 3", "c.example.com", 443),
		ssVia("via DE", "d.example.com", 443, "x § 3"),
		ss("moved § 5", "other.example.com", 443), // the server's address changed
		ss("same § 7", "g.example.com", 443),
		ss("same § 8", "g.example.com", 443),
	)
	for tag, want := range map[string]string{
		"NL | 1":   "NL | 2",
		"x § 1":    "x § 2",
		"x § 2":    "x § 3",
		"via":      "via DE",
		"moved":    "moved § 5",
		"same § 6": "same § 7",
		"same § 7": "same § 8",
		"gone":     "",
		"x § 0":    "", // of the profile, but not one that runs
		"":         "",
	} {
		found, err := TagInProfile(ctx, saved, running, tag)
		require.NoError(t, err)
		require.Equal(t, want, found, "the proxy that runs as %q", tag)
	}
	// a proxy of the same name with other options is not taken for one of several
	found, err := TagInProfile(ctx, profile(ss("x § 0", "z.example.com", 443)), running, "x § 1")
	require.NoError(t, err)
	require.Empty(t, found)
}
