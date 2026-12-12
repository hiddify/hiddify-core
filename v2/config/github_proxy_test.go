package config

import (
	"encoding/json"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
)

const githubProxyTestProfile = `{"outbounds":[
	{"type":"vless","tag":"a","server":"1.2.3.4","server_port":443,"uuid":"b831381d-6324-4d53-ad4f-8cda48b30811"},
	{"type":"vless","tag":"b","server":"1.2.3.5","server_port":443,"uuid":"b831381d-6324-4d53-ad4f-8cda48b30811"}]}`

func buildGithubProxyConfig(t *testing.T, settings string) (map[string]string, error) {
	t.Helper()
	opts := DefaultHiddifyOptions()
	if err := json.Unmarshal([]byte(settings), opts); err != nil {
		t.Fatal(err)
	}
	options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: githubProxyTestProfile})
	if err != nil {
		return nil, err
	}
	urls := map[string]string{}
	for _, ruleSet := range options.Route.RuleSet {
		if ruleSet.Type == C.RuleSetTypeRemote {
			urls[ruleSet.Tag[0]] = ruleSet.RemoteOptions.URL
		}
	}
	return urls, nil
}

// hiddify-core#108: with a GitHub proxy, the region's rule sets (and the block lists) are
// downloaded through it; without one, from GitHub as before.
func TestGithubProxyRuleSets(t *testing.T) {
	const raw = "https://raw.githubusercontent.com/hiddify/hiddify-geo/rule-set/country/geoip-cn.srs"
	urls, err := buildGithubProxyConfig(t, `{"region":"cn","block-ads":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if urls["geoip-cn"] != raw {
		t.Fatalf("without a proxy: %q", urls["geoip-cn"])
	}

	urls, err = buildGithubProxyConfig(t, `{"region":"cn","block-ads":true,"github-proxy":" https://mirror.example "}`)
	if err != nil {
		t.Fatal(err)
	}
	if urls["geoip-cn"] != "https://mirror.example/"+raw {
		t.Fatalf("region rule set not through the proxy: %q", urls["geoip-cn"])
	}
	if len(urls) < 3 {
		t.Fatalf("expected the region and block-list rule sets, got %v", urls)
	}
	for tag, u := range urls {
		if !strings.HasPrefix(u, "https://mirror.example/https://raw.githubusercontent.com/") {
			t.Fatalf("%s not through the proxy: %q", tag, u)
		}
	}
}

// The app's own rule sets from GitHub go through the proxy too; other hosts stay as they are.
func TestGithubProxyAppRuleSets(t *testing.T) {
	urls, err := buildGithubProxyConfig(t, `{"github-proxy":"https://mirror.example/","route-rule":{"rules":[
		{"enabled":true,"outbound":"direct","rule_sets":["https://github.com/x/y/raw/main/a.srs"]},
		{"enabled":true,"outbound":"direct","rule_sets":["https://example.com/b.srs"]}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if urls["a"] != "https://mirror.example/https://github.com/x/y/raw/main/a.srs" {
		t.Fatalf("app rule set from GitHub: %q (all: %v)", urls["a"], urls)
	}
	if urls["b"] != "https://example.com/b.srs" {
		t.Fatalf("app rule set elsewhere changed: %q (all: %v)", urls["b"], urls)
	}
}

func TestGithubProxyInvalid(t *testing.T) {
	for _, proxy := range []string{"mirror.example", "ftp://mirror.example/", "https://", "https://m.example/?u=", "https://m.example/?", "https://m.example/#"} {
		if _, err := buildGithubProxyConfig(t, `{"github-proxy":"`+proxy+`"}`); err == nil || !strings.Contains(err.Error(), "github-proxy") {
			t.Fatalf("%q: want a github-proxy error, got %v", proxy, err)
		}
	}
}

func TestViaGithubProxy(t *testing.T) {
	for in, want := range map[string]string{
		"https://raw.githubusercontent.com/a/b/c.srs":    "https://p.example/https://raw.githubusercontent.com/a/b/c.srs",
		"https://GitHub.com/a/b/releases/download/x.srs": "https://p.example/https://GitHub.com/a/b/releases/download/x.srs",
		"https://p.example/https://github.com/a":         "https://p.example/https://github.com/a",
		"https://notgithub.com/a":                        "https://notgithub.com/a",
		"https://github.com.evil.example/a":              "https://github.com.evil.example/a",
	} {
		if got := viaGithubProxy("https://p.example/", in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}
