package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

func manyProxies(n int) string {
	var outbounds []string
	for i := range n {
		outbounds = append(outbounds, fmt.Sprintf(`{"type":"socks","tag":"p § %d","server":"a%d.example.com","server_port":1080}`, i, i))
	}
	return `{"log":{"level":"warn"},"outbounds":[` + strings.Join(outbounds, ",") + `],"endpoints":[
		{"type":"wireguard","tag":"wg § 1","address":["10.0.0.2/32"],"private_key":"yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=","detour":"p § 3",
		 "peers":[{"address":"192.0.2.1","port":51820,"public_key":"xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=","allowed_ips":["0.0.0.0/0"]}]}]}`
}

// Written a few at a time, the proxies are the same and in the same order as in the whole config. Run with -race.
func TestOptionsTreeIsTheConfig(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	for _, content := range []string{manyProxies(500), `{"log":{"level":"warn"}}`} {
		options := parseOptions(t, ctx, content)
		raw, err := options.MarshalJSONContext(ctx)
		require.NoError(t, err)
		var want map[string]any
		require.NoError(t, json.Unmarshal(raw, &want))
		got, err := optionsTree(ctx, options)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestHashOptionsTellsAChange(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	hash := func(content string) string {
		sum, err := HashOptions(ctx, parseOptions(t, ctx, content))
		require.NoError(t, err)
		return string(sum)
	}
	base := manyProxies(50)
	require.Equal(t, hash(base), hash(base))
	for name, changed := range map[string]string{
		"a proxy":     strings.Replace(base, "a7.example.com", "b7.example.com", 1),
		"the order":   strings.NewReplacer("a7.", "a8.", "a8.", "a7.", "§ 7\"", "§ 8\"", "§ 8\"", "§ 7\"").Replace(base),
		"an endpoint": strings.Replace(base, "192.0.2.1", "192.0.2.2", 1),
		"the rest":    strings.Replace(base, "warn", "info", 1),
	} {
		require.NotEqual(t, hash(base), hash(changed), name)
	}
}

func TestEachItemJSONGivesUp(t *testing.T) {
	ctx, cancel := context.WithCancelCause(libbox.BaseContext(nil))
	options := parseOptions(t, ctx, manyProxies(500))
	_, _, _, err := eachItemJSON(ctx, options, func([]byte) (int, error) { panic("a bug") })
	require.ErrorContains(t, err, "a bug")

	why := errors.New("stopped")
	cancel(why)
	_, _, _, err = eachItemJSON(ctx, options, func([]byte) (int, error) { return 0, nil })
	require.ErrorIs(t, err, why)
	_, _, err = StableProxyTags(ctx, options, nil)
	require.ErrorIs(t, err, why)
}
