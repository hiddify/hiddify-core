package hcore

import (
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// The VPN service starts from a profile's content, without its path: every profile counted as the same
// one, and got the tags of the one before.
func TestStableTagsTellProfilesByTheirName(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	build := func(name, path string, outbounds ...string) []string {
		options, err := buildConfigToRunUnprotected(ctx, &StartRequest{ConfigContent: profile(outbounds...), ConfigName: name, ConfigPath: path}, config.DefaultHiddifyOptions())
		require.NoError(t, err)
		return config.UserProxyTags(&option.Options{Outbounds: options.Outbounds})
	}
	require.Contains(t, build("A", "", socks("A DE § 1", 1080)), "A DE § 1")
	tags := build("B", "", socks("B DE § 1", 1080))
	require.Contains(t, tags, "B DE § 1")
	require.NotContains(t, tags, "A DE § 1")
	// an update of the same profile that renamed the proxy keeps its tag, as before
	require.Contains(t, build("B", "", socks("B DE § 2", 1080)), "B DE § 1")
	// by its file, a renamed profile is the same one
	require.Contains(t, build("C", "c.json", socks("C § 1", 1080)), "C § 1")
	require.Contains(t, build("renamed", "c.json", socks("C § 2", 1080)), "C § 1")
}

// The app finds a proxy that runs in the profile it saved, to share or edit it (hiddify-app#3154).
func TestTagInProfileAfterAnUpdateRenamedTheProxy(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	if static.BaseContext == nil {
		static.BaseContext = ctx
		t.Cleanup(func() { static.BaseContext = nil })
	}
	build := func(content string) {
		_, err := buildConfigToRunUnprotected(ctx, &StartRequest{ConfigContent: content, ConfigName: "tag in profile"}, config.DefaultHiddifyOptions())
		require.NoError(t, err)
	}
	build(profile(socks("NL | 12357", 1080), socks("DE", 1081)))
	updated := profile(socks("NL | 12358", 1080), socks("DE", 1081))
	build(updated)
	ask := func(tag, content string) *TagInProfileResponse {
		response, err := new(CoreService).TagInProfile(t.Context(), &TagInProfileRequest{Tag: tag, ConfigContent: content})
		require.NoError(t, err)
		return response
	}
	require.Equal(t, "NL | 12358", ask("NL | 12357", updated).Tag)
	require.Equal(t, "DE", ask("DE", updated).Tag)
	for _, response := range []*TagInProfileResponse{ask("NL | 12358", updated), ask("DE", ""), ask("DE", "not a config")} {
		require.Empty(t, response.Tag)
		require.NotEmpty(t, response.Error)
	}
}

// A proxy of a chain hop was looked up by its running tag, and the hop's profile may have been updated since,
// as nothing reconnects for it: it was not found, or another one was given for it.
func TestTagInProfileOfAChainHopAfterItsProfileWasUpdated(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	if static.BaseContext == nil {
		static.BaseContext = ctx
		t.Cleanup(func() { static.BaseContext = nil })
	}
	hopt := config.DefaultHiddifyOptions()
	hopt.ChainStatus = config.ChainStatusUnblocker
	hopt.Unblocker.Mode = config.ChainModeProfile
	hopt.Unblocker.Profile.Content = profile(socks("NL § 1", 1080), socks("NL § 2", 1081))
	main := &StartRequest{ConfigContent: profile(socks("NL § 1", 1090)), ConfigName: "tag of a hop"}
	_, err := buildConfigToRunUnprotected(ctx, main, hopt)
	require.NoError(t, err)

	tagOf := func(tag, content string) string {
		response, err := new(CoreService).TagInProfile(t.Context(), &TagInProfileRequest{Tag: tag, ConfigContent: content})
		require.NoError(t, err)
		return response.Tag
	}
	running := func(tag string) string {
		return config.ChainProfileMemberTag(config.ChainHopTag(config.ChainStatusUnblocker, config.ChainModeProfile), tag)
	}
	updated := profile(socks("NL § 1", 1082), socks("NL § 2", 1080), socks("NL § 3", 1081))
	require.Equal(t, "NL § 2", tagOf(running("NL § 1"), updated))
	require.Equal(t, "NL § 3", tagOf(running("NL § 2"), updated))
	require.Empty(t, tagOf(running("NL § 1"), profile(socks("NL § 1", 1082), socks("NL § 2", 1081))))
	require.Equal(t, "NL § 1", tagOf("NL § 1", main.ConfigContent), "the main profile's")

	_, err = buildConfigToRunUnprotected(ctx, main, config.DefaultHiddifyOptions())
	require.NoError(t, err)
	require.Empty(t, tagOf(running("NL § 1"), updated), "no hop runs")
}
