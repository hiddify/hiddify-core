package config

import (
	"context"
	"encoding/base64"
	"testing"
)

// FuzzParseConfigContent feeds the body of a subscription, as a hostile server could send it, to
// the parser the app uses on every profile: encodify and encrypted configs, sing-box JSON, Clash
// YAML, Xray JSON and share links (ray2sing). It must return an error, never panic or hang.
//
//	go test -run '^$' -fuzz FuzzParseConfigContent -fuzztime 5m ./v2/config
//
// A crash is saved under testdata/fuzz/FuzzParseConfigContent and replays with plain `go test`.
func FuzzParseConfigContent(f *testing.F) {
	links := "vless://8b1c3d2e-9f00-4a5b-8c7d-6e5f4a3b2c1d@1.2.3.4:443?security=reality&sni=example.com&fp=chrome&pbk=SbVKOEMjK0sIlbwg4akyBg5mL5KZwwB-ed4eEE7YnRc&sid=6ba85179e30d4fc2&type=tcp&flow=xtls-rprx-vision#reality\n" +
		"trojan://password@1.2.3.4:443?sni=example.com&type=ws&path=%2Fws#trojan\n" +
		"ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ@1.2.3.4:8388#ss\n" +
		"hysteria2://password@1.2.3.4:443?sni=example.com&obfs=salamander&obfs-password=x#hy2\n" +
		"tuic://8b1c3d2e-9f00-4a5b-8c7d-6e5f4a3b2c1d:password@1.2.3.4:443?congestion_control=bbr&alpn=h3#tuic\n" +
		"wg://1.2.3.4:51820?publicKey=SbVKOEMjK0sIlbwg4akyBg5mL5KZwwB-ed4eEE7YnRc&privateKey=SbVKOEMjK0sIlbwg4akyBg5mL5KZwwB-ed4eEE7YnRc&ip=10.0.0.2/32#wg\n"
	seeds := []string{
		links,
		base64.StdEncoding.EncodeToString([]byte(links)),
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"vmess","add":"1.2.3.4","port":"443","id":"8b1c3d2e-9f00-4a5b-8c7d-6e5f4a3b2c1d","aid":"0","net":"ws","type":"none","host":"example.com","path":"/","tls":"tls"}`)),
		`{"outbounds":[{"type":"vless","tag":"a","server":"1.2.3.4","server_port":443,"uuid":"8b1c3d2e-9f00-4a5b-8c7d-6e5f4a3b2c1d"}]}`,
		`{"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"1.2.3.4","port":443,"users":[{"id":"8b1c3d2e-9f00-4a5b-8c7d-6e5f4a3b2c1d"}]}]}}]}`,
		"proxies:\n  - name: a\n    type: ss\n    server: 1.2.3.4\n    port: 8388\n    cipher: aes-256-gcm\n    password: p\nproxy-groups:\n  - name: g\n    type: select\n    proxies: [a]\n",
		"[Interface]\nPrivateKey = SbVKOEMjK0sIlbwg4akyBg5mL5KZwwB-ed4eEE7YnRc=\nAddress = 10.0.0.2/32\n[Peer]\nPublicKey = SbVKOEMjK0sIlbwg4akyBg5mL5KZwwB-ed4eEE7YnRc=\nEndpoint = 1.2.3.4:51820\nAllowedIPs = 0.0.0.0/0\n",
		"<!DOCTYPE html><html></html>",
		"",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, content []byte) {
		if len(content) > 64<<10 {
			return // larger bodies only slow the fuzzer down; the parser sees no new paths in them
		}
		_, _ = parseConfigContent(context.Background(), content, false, nil, false)
	})
}
