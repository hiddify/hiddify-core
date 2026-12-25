package config

import (
	"context"
	"errors"
	"testing"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// Content that is not a config says what it is instead: empty, a web page, or links none of which
// could be read, and why; before, all of them failed with "unable to determine config format"
// alone. The error carries no part of a link.
func TestParseTellsWhyContentIsNotAConfig(t *testing.T) {
	parse := func(content string) error {
		_, err := parseConfigContent(context.Background(), []byte(content), false, nil, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unable to determine config format")
		return err
	}

	require.ErrorIs(t, parse("  \n\t"), ErrEmptyContent)
	require.ErrorIs(t, parse("<!DOCTYPE html>\n<html><body>Sign in</body></html>"), ErrHTMLContent)
	require.ErrorIs(t, parse("\xef\xbb\xbf  <html lang=\"ru\"><head></head></html>"), ErrHTMLContent)

	err := parse("happ://crypt4/c2VjcmV0LWhvc3QtYW5kLXBhc3N3b3Jk\nvless://secret-uuid@secret.example.com:bad?type=tcp#me")
	var why *ray2sing.NoOutboundsError
	require.True(t, errors.As(err, &why), "%v", err)
	require.Equal(t, map[string]int{"happ://": 1}, why.Unsupported)
	require.Equal(t, 1, why.Failed)
	for _, secret := range []string{"secret", "c2VjcmV0"} {
		require.NotContains(t, err.Error(), secret)
	}
}

// A config without a proxy is not a profile: it was stored and failed only at connect, with
// "profile has no usable outbound" (hiddify-app#3030).
func TestParseRefusesAConfigWithoutProxies(t *testing.T) {
	const direct = `{"type":"direct","tag":"direct"}`
	const wireguard = `{"type":"wireguard","tag":"wg","address":["10.0.0.2/32"],"private_key":"YNXtAzepDqRv9H52osJVDQnznT5AM11eCK3ESpwSt04=","peers":[{"address":"203.0.113.1","port":51820,"public_key":"Z1XXLsKYkYxuiYjJIkRvtIKFepCYHTgON+GwPq7SOV4=","allowed_ips":["0.0.0.0/0"]}]}`
	parse := func(content string) error {
		_, err := ParseConfigBytes(libbox.BaseContext(nil), &ReadOptions{Content: content}, false, nil, false)
		return err
	}

	for name, content := range map[string]string{
		"no outbounds": `{"outbounds":[]}`,
		"no endpoints": `{"outbounds":[],"endpoints":[]}`,
		"direct only":  `{"outbounds":[` + direct + `]}`,
		"group only":   `{"outbounds":[{"type":"selector","tag":"g","outbounds":["direct"]},` + direct + `]}`,
	} {
		require.ErrorIs(t, parse(content), ErrNoProxies, name)
	}
	for name, content := range map[string]string{
		"one server":            `{"outbounds":[{"type":"socks","tag":"a","server":"203.0.113.1","server_port":1080}]}`,
		"no tag":                `{"outbounds":[{"type":"socks","server":"203.0.113.1","server_port":1080}]}`,
		"WireGuard only":        `{"endpoints":[` + wireguard + `]}`,
		"WARP only":             `{"endpoints":[{"type":"warp","tag":"warp"}]}`,
		"Psiphon only":          `{"outbounds":[{"type":"psiphon","tag":"psiphon"}]}`,
		"a direct of its own":   `{"outbounds":[{"type":"direct","tag":"my fragment"}]}`,
		"tailnet, no exit node": `{"endpoints":[{"type":"tailscale","tag":"ts"}]}`,
		"a link":                "trojan://p@203.0.113.2:443?type=tcp#a",
	} {
		if name == "tailnet, no exit node" && !tailscaleIncluded {
			require.ErrorContains(t, parse(content), "Tailscale is not included", name)
			continue
		}
		require.NoError(t, parse(content), name)
	}
}
