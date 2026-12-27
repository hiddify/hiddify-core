package hcore

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/stretchr/testify/require"
)

// A profile that can not be read comes back over gRPC as a FAILED response with its reason, not as
// an error of the call, which drops the response: the app showed it as an unexpected error.
func TestParseOverGrpcTellsAnInvalidProfileInTheResponse(t *testing.T) {
	response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{Content: "<html><body>login</body></html>"})
	require.NoError(t, err)
	require.Equal(t, hcommon.ResponseCode_FAILED, response.ResponseCode)
	require.Contains(t, response.Message, "web page")
}

// A subscription some links of which can not be read is a valid profile, and the response tells how
// many are missing from it and why (hiddify-app#3016).
func TestParseOverGrpcTellsTheLinksLeftOut(t *testing.T) {
	const good = "vless://b831381d-6324-4d53-ad4f-8cda48b30811@203.0.113.1:4443?type=kcp&seed=x#good\n"
	parse := func(content string) *ParseResponse {
		response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{Content: content})
		require.NoError(t, err)
		require.Equal(t, hcommon.ResponseCode_OK, response.ResponseCode, response.Message)
		return response
	}
	response := parse(good)
	require.Zero(t, response.SkippedLinks)
	require.Contains(t, response.Content, `"mkcp"`)
	require.Contains(t, response.Content, `"mkcp-legacy"`)
	response = parse(good + "vless://secret-uuid@secret.example.com:443?type=nosuch#me")
	require.EqualValues(t, 1, response.SkippedLinks)
	require.Contains(t, response.SkippedReason, "nosuch")
	require.NotContains(t, response.SkippedReason, "secret")

	// each link left out is told, and none of them fails the rest: an obfs the engine does not know made
	// the whole subscription one that can not be stored (hiddify-core#284)
	response = parse(good + "hysteria2://secret@203.0.113.5:443?obfs=nosuch#me\n" + good + "vless://secret@203.0.113.6:80?type=ws&fm={#me")
	require.EqualValues(t, 2, response.SkippedLinks)
	require.Len(t, response.Skipped, 2)
	require.EqualValues(t, 2, response.Skipped[0].Number)
	require.Equal(t, "hysteria2:// unknown obfs type: nosuch", response.Skipped[0].Reason)
	require.EqualValues(t, 4, response.Skipped[1].Number)
	require.Equal(t, "vless:// parse fm: unexpected end of JSON input", response.Skipped[1].Reason)
}

// Each of these links alone is a profile the engine takes: the values that only Xray knows have
// become the engine's (hiddify-app#3016).
func TestParseTakesTheFormsOfOtherApps(t *testing.T) {
	const link = "vless://b831381d-6324-4d53-ad4f-8cda48b30811@203.0.113.1:443?"
	const reality = "security=reality&sni=example.com&pbk=jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0"
	for _, content := range []string{
		link + "security=TLS&type=WS&fp=chrome131#a",
		link + "security=tls&fp=none&alpn=h2,http/1.1#a",
		link + reality + "=&sid=ab,cd&fp=randomize&flow=none#a",
		link + reality + "&flow=xtls-rprx-vision-udp443#a",
		link + "type=kcp&headerType=weird&seed=x#a",
		link + "type=h2&security=tls#a",
		link + "type=ws&path=/50%#a",
		link + "type=httpupgrade&path=/50%#a",
		link + "type=grpc&serviceName=a%zz&security=tls#a",
		link + "type=splithttp&security=tls&extra=notjson#a",
		link + "type=xhttp&security=tls&extra=%7B%22noGRPCHeader%22%3A%22x%22%7D#a",
		"vless://my-name@203.0.113.1:443?type=ws#a",
		"vmess://b831381d-6324-4d53-ad4f-8cda48b30811@203.0.113.1:443?type=ws&security=tls#a",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"203.0.113.3","port":443,"id":"b831381d-6324-4d53-ad4f-8cda48b30811","net":"kcp","type":"utp","path":"s","scy":"AUTO","ps":"n"}`)),
		"trojan://p@ss#w@203.0.113.2:443?type=tcp#a",
		"ss://CHACHA20-POLY1305:p/w@203.0.113.2:443#a",
		"ss://aes-256-gcm:pw@203.0.113.2:443?plugin=simple-obfs;obfs=http;obfs-host=x#a",
	} {
		response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{Content: content})
		if err != nil || response.ResponseCode != hcommon.ResponseCode_OK || response.SkippedLinks != 0 {
			t.Errorf("%s: %v %s", content, err, response.GetMessage())
		}
	}
	response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{Content: link + "security=tls&fp=hellonothing#a"})
	require.NoError(t, err)
	require.Equal(t, hcommon.ResponseCode_FAILED, response.ResponseCode, "the engine is asked")
}

// An update that came without a server is refused, and the profile keeps the servers it has
// (hiddify-app#3030).
func TestParseKeepsTheProfileWhenAnUpdateHasNoServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	const stored = `{"outbounds":[{"type":"socks","tag":"a","server":"203.0.113.1","server_port":1080}]}`
	require.NoError(t, os.WriteFile(path, []byte(stored), 0o600))

	response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{Content: `{"outbounds":[]}`, ConfigPath: path})
	require.NoError(t, err)
	require.Equal(t, hcommon.ResponseCode_FAILED, response.ResponseCode)
	require.Contains(t, response.Message, "no proxy server")
	kept, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, stored, string(kept))
}
