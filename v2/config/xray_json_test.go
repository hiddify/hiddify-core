package config

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestXraySubscriptionUsesNodeRemarksWithoutDuplicatingAggregate(t *testing.T) {
	proxy := func(protocol, tag, address string) map[string]any {
		return map[string]any{
			"protocol": protocol,
			"tag":      tag,
			"settings": map[string]any{
				"vnext": []map[string]any{{
					"address": address, "port": 443,
					"users": []map[string]any{{"id": "11111111-1111-4111-8111-111111111111", "encryption": "none"}},
				}},
			},
		}
	}
	config := func(remarks string, outbounds ...any) map[string]any {
		return map[string]any{"remarks": remarks, "outbounds": outbounds}
	}
	input := []any{
		config("Automatic",
			proxy("vless", "proxy", "first.example.com"),
			proxy("vmess", "proxy-2", "second.example.com"),
			proxy("vless", "Custom", "third.example.com"),
		),
		config(" 🇷🇸 Belgrade #2 ", proxy("vless", "proxy", "first.example.com"),
			map[string]any{"protocol": "freedom", "tag": "direct"}),
		config("🇨🇭 Basel", proxy("vmess", "proxy", "second.example.com")),
		config("   ", proxy("vless", "Fallback", "fourth.example.com")),
	}

	text, ok := xrayJSONShareLinks(input)
	links := strings.Split(text, "\n")
	if !ok || len(links) != 4 {
		t.Fatalf("got %d links, want 4 unique nodes", len(links))
	}
	assertFragment := func(link, want string) {
		t.Helper()
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		if u.Fragment != want {
			t.Errorf("fragment = %q, want %q", u.Fragment, want)
		}
	}
	assertFragment(links[0], "🇷🇸 Belgrade #2")
	assertFragment(links[2], "Custom")
	assertFragment(links[3], "Fallback")

	vmess, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(links[1], "vmess://"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err := json.Unmarshal(vmess, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["ps"] != "🇨🇭 Basel" {
		t.Errorf("VMess display name = %q, want 🇨🇭 Basel", fields["ps"])
	}
}
