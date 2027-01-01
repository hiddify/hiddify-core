package hcore

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/stretchr/testify/require"
)

// The app gets the links of a config, what they lack, and why there are none, always in the response: the text of a
// gRPC error is all that would arrive of it.
func TestExportLinks(t *testing.T) {
	service := &CoreService{}
	resp, err := service.ExportLinks(context.Background(), &ExportLinksRequest{Content: []byte(`{"outbounds": [
		{"type": "trojan", "tag": "a", "server": "192.0.2.1", "server_port": 443, "password": "p", "tls": {"enabled": true, "server_name": "a.example", "min_version": "1.3"}},
		{"type": "shadowtls", "tag": "b", "server": "192.0.2.1", "server_port": 443, "version": 3, "password": "p"}
	]}`)})
	require.NoError(t, err)
	require.Empty(t, resp.Error)
	require.Len(t, resp.Links, 1)
	require.Equal(t, "a", resp.Links[0].Name)
	require.Contains(t, resp.Links[0].Link, "trojan://p@192.0.2.1:443?")
	require.Equal(t, []string{"tls.min_version"}, resp.Links[0].Lost)
	require.EqualValues(t, 1, resp.SkippedLinks)
	require.Equal(t, "b", resp.Skipped[0].Name)

	resp, err = service.ExportLinks(context.Background(), &ExportLinksRequest{Content: []byte(confenc.FullPrefix + "AAAA")})
	require.NoError(t, err)
	require.Equal(t, config.ErrProtected.Error(), resp.Error)
}

// What the share dialog makes of links or a config is read by the app that gets it: in base64 (which is not taken for
// a locked encodify text), locked whole, and sealed for the app.
func TestSharedLinksAreReadAgain(t *testing.T) {
	const links = "trojan://p@192.0.2.1:443?sni=a.example#a\nvless://b831381d-6324-4d53-ad4f-8cda48b30811@192.0.2.2:443?security=tls#b"
	private, public, err := confenc.GenerateKeyPair()
	require.NoError(t, err)
	t.Cleanup(confenc.SetPrivateKeyForTest(private, public))
	service, ctx := &CoreService{}, context.Background()
	for _, content := range []string{links, `{"outbounds":[{"type":"trojan","tag":"a","server":"192.0.2.1","server_port":443,"password":"p"}]}`} {
		decoded, err := service.EncodifyDecode(ctx, &EncodifyDecodeRequest{Text: base64.StdEncoding.EncodeToString([]byte(content))})
		require.NoError(t, err)
		require.Equal(t, EncodifyStatus_ENCODIFY_NOT_ENCODED, decoded.Status)
	}
	for _, mode := range []string{"full", "open"} {
		sealed, err := service.ConfigEncrypt(ctx, &ConfigEncryptRequest{Content: []byte(links), Mode: mode})
		require.NoError(t, err)
		require.Empty(t, sealed.Error, mode)
		parsed, err := service.Parse(ctx, &ParseRequest{Content: sealed.Content})
		require.NoError(t, err)
		require.Empty(t, parsed.Message, mode)
	}
}
