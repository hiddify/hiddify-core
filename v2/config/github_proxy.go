package config

import (
	"fmt"
	"net/url"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// githubDownloadHosts are the hosts GitHub serves files from. A rule set downloaded from one of
// them goes through GithubProxy where GitHub is blocked or slow (hiddify-core#108).
var githubDownloadHosts = map[string]bool{
	"github.com":                           true,
	"raw.githubusercontent.com":            true,
	"gist.githubusercontent.com":           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
	"codeload.github.com":                  true,
}

// githubProxyPrefix checks GithubProxy and returns it as the prefix put before a GitHub URL, or
// "" when it is not set. The proxy is the common "GitHub proxy" kind that takes the whole original
// URL after its own: https://mirror.example/https://raw.githubusercontent.com/...
func githubProxyPrefix(proxy string) (string, error) {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return "", nil
	}
	u, err := url.Parse(proxy)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(proxy, "#") {
		// a bare "?" or "#" too: the GitHub URL put after it would be a query or a fragment
		return "", fmt.Errorf("github-proxy %q: give an http(s) address such as https://mirror.example/, without a query or fragment", proxy)
	}
	if !strings.HasSuffix(proxy, "/") {
		proxy += "/"
	}
	return proxy, nil
}

// viaGithubProxy puts prefix before rawURL when rawURL is a download from GitHub; any other URL,
// one already through a proxy included, stays as it is.
func viaGithubProxy(prefix, rawURL string) string {
	if prefix == "" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !githubDownloadHosts[strings.ToLower(u.Hostname())] {
		return rawURL
	}
	return prefix + rawURL
}

// useGithubProxy sends the downloads of the remote rule sets from GitHub (the region's, the block
// lists' and those of the app's rules) through the user's GitHub proxy.
func useGithubProxy(options *option.Options, prefix string) {
	if prefix == "" || options.Route == nil {
		return
	}
	for i := range options.Route.RuleSet {
		ruleSet := &options.Route.RuleSet[i]
		if ruleSet.Type == C.RuleSetTypeRemote {
			ruleSet.RemoteOptions.URL = viaGithubProxy(prefix, ruleSet.RemoteOptions.URL)
		}
	}
}
