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
