package config

import (
	"encoding/base64"
	"testing"

	"github.com/hiddify/hiddify-core/v2/encodify"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

func TestCountUsableProxies(t *testing.T) {
	const vless = "vless://b831381d-6324-4d53-ad4f-8cda48b30811@"
	const links = vless + "203.0.113.1:443?type=tcp#a\ntrojan://p@203.0.113.2:443?type=tcp#b\n"
	locked, err := encodify.Encode([]byte(links), encodify.Options{Method: encodify.Methods[0], Lang: encodify.Langs[0], Secret: "secret"})
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		content string
		count   int
		known   bool
	}{
		"links":                  {links, 2, true},
		"links in base64":        {base64.StdEncoding.EncodeToString([]byte(links)), 2, true},
		"links listed twice":     {links + links, 2, true},
		"one link, two names":    {vless + "203.0.113.1:443?type=tcp#a\n" + vless + "203.0.113.1:443?type=tcp#b", 1, true},
		"one name, two servers":  {vless + "203.0.113.1:443?type=tcp#a\n" + vless + "203.0.113.2:443?type=tcp#a", 2, true},
		"one server, two ports":  {vless + "203.0.113.1:443?type=tcp#a\n" + vless + "203.0.113.1:8443?type=tcp#a", 2, true},
		"a clash config":         {"proxies:\n  - {name: a, type: ss, server: 203.0.113.1, port: 8388, cipher: aes-256-gcm, password: p}\n", 1, true},
		"a WireGuard endpoint":   {`{"endpoints":[{"type":"wireguard","tag":"wg","address":["10.0.0.2/32"],"private_key":"YNXtAzepDqRv9H52osJVDQnznT5AM11eCK3ESpwSt04=","peers":[{"address":"203.0.113.1","port":51820,"public_key":"Z1XXLsKYkYxuiYjJIkRvtIKFepCYHTgON+GwPq7SOV4=","allowed_ips":["0.0.0.0/0"]}]}]}`, 1, true},
		"empty":                  {"", 0, true},
		"no outbounds":           {`{"outbounds":[]}`, 0, true},
		"a web page":             {"<html><body>login</body></html>", 0, true},
		"links of another app":   {"happ://crypt4/c2VjcmV0", 0, true},
		"a message at 0.0.0.0":   {vless + "0.0.0.0:1?type=tcp#App%20not%20supported", 0, true},
		"a message at localhost": {vless + "127.0.0.1:443?type=tcp#Expired", 0, true},
		"a message at port 1":    {vless + "example.com:1?type=tcp#Expired", 0, true},
		"groups and direct only": {`{"outbounds":[{"type":"selector","tag":"g","outbounds":["d"]},{"type":"direct","tag":"d"}]}`, 0, true},
		"other subscriptions":    {"https://203.0.113.1/sub/a\nhttps://203.0.113.1/sub/b", 0, false},
		"locked":                 {locked, 0, false},
	} {
		count, known := CountUsableProxies(libbox.BaseContext(nil), []byte(tc.content))
		require.Equal(t, tc.count, count, name)
		require.Equal(t, tc.known, known, name)
	}
}
