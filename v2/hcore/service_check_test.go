package hcore

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// at is an address in country.
func at(country string) *ServiceCheckAddress {
	return &ServiceCheckAddress{Ip: "203.0.113.10", CountryCode: country, Source: ipquerySource}
}

func page(code int, body string) *servicePage {
	return &servicePage{code: code, body: body, final: &url.URL{Path: "/"}}
}

func TestServiceVerdicts(t *testing.T) {
	const (
		available = ServiceStatus_SERVICE_STATUS_AVAILABLE
		partial   = ServiceStatus_SERVICE_STATUS_PARTIAL
		blocked   = ServiceStatus_SERVICE_STATUS_BLOCKED
		unknown   = ServiceStatus_SERVICE_STATUS_UNKNOWN
		failed    = ServiceStatus_SERVICE_STATUS_FAILED
	)
	netflix := func(code int, path string) *servicePage {
		return &servicePage{code: code, final: &url.URL{Path: path}}
	}
	cases := []struct {
		name   string
		got    serviceVerdict
		status ServiceStatus
		region string
	}{
		{"chatgpt available", chatGPTVerdict("DE", nil, page(200, `{"cookie_consent_required": true}`), nil), available, "DE"},
		{"chatgpt unsupported", chatGPTVerdict("IR", nil, page(403, `{"error":{"code":"unsupported_country"}}`), nil), blocked, "IR"},
		{"chatgpt sanctioned by trace", chatGPTVerdict("RU", nil, nil, errors.New("timeout")), blocked, "RU"},
		{"chatgpt unreachable", chatGPTVerdict("", errors.New("reset"), nil, errors.New("reset")), failed, ""},
		{"claude redirected away", claudeVerdict("CN", nil, &servicePage{code: 307, location: "https://www.anthropic.com/app-unavailable-in-region"}, nil), blocked, "CN"},
		{"claude by trace", claudeVerdict("US", nil, page(403, "challenge"), nil), available, "US"},
		// the page's flag 45631641 is false in France too, where Gemini is offered: only the country counts
		{"gemini offered", geminiVerdict(page(200, `\"45631641\":false ,2,1,200,"FRA"`), at("FR"), nil), available, "FR"},
		// Gemini worked through a French exit Google takes for Iran, and not through a German one it
		// takes for Russia (hiddify-core#279): neither is proven
		{"gemini google elsewhere, not offered", geminiVerdict(page(200, `,2,1,200,"RUS"`), at("DE"), nil), unknown, "DE"},
		{"gemini google elsewhere, offered", geminiVerdict(page(200, `,2,1,200,"FRA"`), at("DE"), nil), available, "DE"},
		{"gemini google tells no country", geminiVerdict(page(200, ""), at("DE"), nil), available, "DE"},
		{"gemini address not offered, google elsewhere", geminiVerdict(page(200, `,2,1,200,"FRA"`), at("IR"), nil), blocked, "IR"},
		{"gemini hong kong", geminiVerdict(page(200, ""), at("HK"), nil), available, "HK"},
		{"gemini not offered", geminiVerdict(page(200, `,2,1,200,"IRN"`), at("IR"), nil), blocked, "IR"},
		{"gemini china", geminiVerdict(page(200, ""), at("CN"), nil), blocked, "CN"},
		{"gemini captcha", geminiVerdict(&servicePage{code: 429, final: &url.URL{Path: "/sorry/index"}}, at("FR"), nil), blocked, ""},
		{"gemini address unknown", geminiVerdict(page(200, ""), nil, errors.New("reset")), failed, ""},
		{"grok", grokVerdict(page(200, `{\"initialData\":{\"countryCode\":\"FR\"}}`)), available, "FR"},
		{"grok sanctioned", grokVerdict(page(200, `{"countryCode":"RU"}`)), blocked, "RU"},
		{"grok says not available", grokVerdict(page(200, `{"countryCode":"XY"} Grok is not available in your country`)), blocked, "XY"},
		{"grok challenge", grokVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}), unknown, ""},
		{"grok changed", grokVerdict(page(200, "<html>")), unknown, ""},
		{"antigravity", antigravityVerdict(page(200, ""), page(200, `,2,1,200,"DEU"`), nil, at("DE"), nil), available, "DE"},
		{"antigravity google elsewhere, not offered", antigravityVerdict(page(200, ""), page(200, `,2,1,200,"IRN"`), nil, at("FR"), nil), unknown, "FR"},
		{"antigravity moldova", antigravityVerdict(page(200, ""), page(200, ""), nil, at("MD"), nil), blocked, "MD"},
		{"antigravity iran", antigravityVerdict(page(200, ""), page(200, ""), nil, at("IR"), nil), blocked, "IR"},
		{"antigravity site refused", antigravityVerdict(page(403, ""), page(200, ""), nil, at("DE"), nil), blocked, ""},
		{"antigravity without google's page", antigravityVerdict(page(200, ""), nil, errors.New("reset"), at("DE"), nil), available, "DE"},
		{"antigravity address unknown", antigravityVerdict(page(200, ""), page(200, ""), nil, nil, errors.New("reset")), failed, ""},
		{"copilot", copilotVerdict(page(200, ""), "US"), available, "US"},
		{"copilot sanctioned", copilotVerdict(page(200, ""), "CN"), blocked, "CN"},
		{"copilot refused", copilotVerdict(page(451, ""), "US"), blocked, "US"},
		{"netflix full", netflixVerdict(netflix(200, "/de-en/title/81280792"), netflix(200, "/de-en/title/70143836")), available, "DE"},
		{"netflix us", netflixVerdict(netflix(200, "/title/81280792"), netflix(200, "/title/70143836")), available, "US"},
		{"netflix originals", netflixVerdict(netflix(200, "/jp/title/81280792"), netflix(404, "/jp/title/70143836")), partial, "JP"},
		{"netflix licensed silent", netflixVerdict(netflix(200, "/jp/title/81280792"), nil), partial, "JP"},
		{"netflix none", netflixVerdict(netflix(404, "/title/81280792"), netflix(404, "/title/70143836")), blocked, ""},
		{"netflix proxy", netflixVerdict(netflix(403, "/title/81280792"), netflix(403, "/title/70143836")), blocked, ""},
		{"youtube premium", youtubePremiumVerdict(page(200, "\"countryCode\":\"FR\" {\"text\":\"€7.99\u2060/\u2060month\"} \"accessibilityId\":\"id.ypc.offer.button\"")), available, "FR"},
		{"youtube premium, offer only", youtubePremiumVerdict(page(200, `"countryCode":"US" "accessibilityId":"id.ypc.offer.button"`)), available, "US"},
		// the description says ad-free and the page has a country everywhere: no plan, no verdict
		{"youtube page without a plan", youtubePremiumVerdict(page(200, `"countryCode":"IR" content="With YouTube Premium, enjoy ad-free access"`)), unknown, "IR"},
		{"youtube no premium", youtubePremiumVerdict(page(200, `"countryCode":"RU" Premium is not available in your country`)), blocked, "RU"},
		{"youtube no premium, other words", youtubePremiumVerdict(page(200, `"countryCode":"IR" YouTube Premium isn't available in your country ad-free`)), blocked, "IR"},
		{"youtube no premium, region from the context", youtubePremiumVerdict(page(200, `"INNERTUBE_CONTEXT_GL":"IR" YouTube Premium is not available in your country`)), blocked, "IR"},
		{"youtube china", youtubePremiumVerdict(page(200, `https://www.google.cn/`)), blocked, "CN"},
		{"spotify", spotifyVerdict(&servicePage{code: 302, location: "https://www.spotify.com/de/premium/"}), available, "DE"},
		{"spotify locale", spotifyVerdict(&servicePage{code: 302, location: "/hk-en/premium/"}), blocked, "HK"},
		{"spotify other", spotifyVerdict(page(200, "")), unknown, ""},
		{"prime video", primeVideoVerdict(page(200, `{"currentTerritory":"DE"}`)), available, "DE"},
		{"prime video restricted", primeVideoVerdict(page(200, `{"isServiceRestricted":true}`)), blocked, ""},
		{"prime video changed", primeVideoVerdict(page(200, `<html>`)), unknown, ""},
		{"tiktok", tiktokVerdict(page(200, `{"region":"US"}`), nil), available, "US"},
		{"tiktok page before the address", tiktokVerdict(page(200, `{"region":"US"}`), at("DE")), available, "US"},
		{"tiktok refused", tiktokVerdict(page(403, ``), at("DE")), blocked, ""},
		// hiddify-core#215: a short page of TikTok's own servers, with no region
		{"tiktok short page", tiktokVerdict(page(200, `<html><head><title>TikTok</title><script>`), at("DE")), available, "DE"},
		{"tiktok short page, india", tiktokVerdict(page(200, `<html><script>`), at("IN")), blocked, "IN"},
		{"tiktok short page, address unknown", tiktokVerdict(page(200, `<html><script>`), nil), unknown, ""},
		{"tiktok error page", tiktokVerdict(page(500, `<html>`), at("DE")), unknown, ""},
		{"discord", discordVerdict(page(200, `{"url":"wss://gateway.discord.gg"}`), at("DE")), available, "DE"},
		{"discord address unknown", discordVerdict(page(200, `{"url":"wss://gateway.discord.gg"}`), nil), available, ""},
		{"discord another page", discordVerdict(page(200, `<html><title>Sign in</title>`), at("DE")), unknown, "DE"},
		{"discord refused", discordVerdict(page(403, `Forbidden`), at("DE")), blocked, "DE"},
		{"discord legal", discordVerdict(page(451, ``), nil), blocked, ""},
		{"discord rate limited", discordVerdict(page(429, `error code: 1015`), at("DE")), unknown, "DE"},
		{"discord challenge", discordVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, at("DE")), unknown, "DE"},
		{"notebooklm", notebookLMVerdict(page(200, ""), page(200, `,2,1,200,"DEU"`), nil, at("DE"), nil), available, "DE"},
		{"notebooklm google elsewhere, not offered", notebookLMVerdict(page(200, ""), page(200, `,2,1,200,"RUS"`), nil, at("DE"), nil), unknown, "DE"},
		// hiddify-core#219: an exit in Russia
		{"notebooklm russia", notebookLMVerdict(page(200, ""), page(200, ""), nil, at("RU"), nil), blocked, "RU"},
		{"notebooklm captcha", notebookLMVerdict(&servicePage{code: 302, location: "https://www.google.com/sorry/index"}, page(200, ""), nil, at("DE"), nil), blocked, ""},
		{"notebooklm refused", notebookLMVerdict(page(403, ""), page(200, ""), nil, at("DE"), nil), blocked, ""},
		{"notebooklm address unknown", notebookLMVerdict(page(200, ""), page(200, ""), nil, nil, errors.New("reset")), failed, ""},
		{"qwen", qwenVerdict(page(200, "<html>"), at("DE")), available, "DE"},
		{"qwen address unknown", qwenVerdict(page(200, "<html>"), nil), available, ""},
		{"qwen not offered", qwenVerdict(page(200, "Qwen Chat is not available in your region"), at("XY")), blocked, "XY"},
		{"qwen refused", qwenVerdict(page(403, ""), at("IR")), blocked, "IR"},
		{"qwen challenge", qwenVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, at("DE")), unknown, "DE"},
		{"qwen error", qwenVerdict(page(502, ""), at("DE")), unknown, ""},
		{"perplexity", perplexityVerdict(page(200, "<html>"), nil, "DE"), available, "DE"},
		{"perplexity country unknown", perplexityVerdict(page(200, "<html>"), nil, ""), available, ""},
		{"perplexity not offered", perplexityVerdict(page(200, "Perplexity is not available in your region"), nil, "XY"), blocked, "XY"},
		{"perplexity refused", perplexityVerdict(page(403, ""), nil, "DE"), blocked, "DE"},
		{"perplexity legal", perplexityVerdict(page(451, ""), nil, "DE"), blocked, "DE"},
		{"perplexity error", perplexityVerdict(page(502, ""), nil, "DE"), unknown, ""},
		{"perplexity challenge, the API answers", perplexityVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, page(200, "{}"), "NL"), available, "NL"},
		{"perplexity challenge, the API too", perplexityVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, &servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, "NL"), unknown, "NL"},
		{"perplexity challenge, the API refuses", perplexityVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, page(403, ""), "NL"), blocked, "NL"},
		{"perplexity challenge, the API is a page", perplexityVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, page(200, "<html>"), "NL"), unknown, "NL"},
		{"perplexity challenge, the API down", perplexityVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, page(502, ""), "NL"), unknown, "NL"},
		{"perplexity challenge, the API silent", perplexityVerdict(&servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, nil, "NL"), unknown, "NL"},
		// hiddify-core#201: Muse is Meta AI's model, in the Meta AI app and on meta.ai
		{"meta ai", metaAIVerdict(page(200, "<html>"), at("DE"), nil), available, "DE"},
		{"meta ai iran", metaAIVerdict(page(200, "<html>"), at("IR"), nil), blocked, "IR"},
		{"meta ai says not available", metaAIVerdict(page(200, "Meta AI isn't available in your country yet"), at("XY"), nil), blocked, "XY"},
		{"meta ai refused", metaAIVerdict(page(403, ""), at("DE"), nil), blocked, "DE"},
		// hiddify-core#259: still Meta's browser check after it was passed once
		{"meta ai browser check", metaAIVerdict(page(403, metaChallengePage), at("FI"), nil), unknown, "FI"},
		{"meta ai error", metaAIVerdict(page(500, ""), at("DE"), nil), unknown, ""},
		{"meta ai address unknown", metaAIVerdict(page(200, "<html>"), nil, errors.New("reset")), failed, ""},
		{"playstation", playstationVerdict(&servicePage{code: 302, location: "https://www.playstation.com/en-gb/"}), available, "GB"},
		{"playstation relative", playstationVerdict(&servicePage{code: 301, location: "/de-de/"}), available, "DE"},
		{"playstation hong kong", playstationVerdict(&servicePage{code: 302, location: "/zh-hant-hk/"}), available, "HK"},
		{"playstation russia", playstationVerdict(&servicePage{code: 302, location: "/ru-ru/"}), blocked, "RU"},
		{"playstation iran", playstationVerdict(&servicePage{code: 302, location: "/en-ir/"}), blocked, "IR"},
		{"playstation akamai", playstationVerdict(page(403, "<HTML><HEAD><TITLE>Access Denied</TITLE>")), blocked, ""},
		{"playstation no redirect", playstationVerdict(page(200, "<html>")), unknown, ""},
		{"google", googleSearchVerdict(page(200, "")), available, ""},
		{"google captcha", googleSearchVerdict(&servicePage{code: 302, location: "https://www.google.com/sorry/index?continue="}), blocked, ""},
		{"wikipedia open", wikipediaVerdict(page(200, `<textarea id="wpTextbox1">`)), available, ""},
		{"wikipedia blocked", wikipediaVerdict(page(200, `<div class="blockedtext-range"><textarea id="wpTextbox1" readonly>`)), blocked, ""},
		{"steam", steamVerdict(page(200, `g_strCountryCode = "US";`)), available, "US"},
		{"steam json", steamVerdict(page(200, `{"countrycode":"DE"}`)), available, "DE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.status, tc.got.status, tc.got.detail)
			require.Equal(t, tc.region, tc.got.region)
		})
	}
}

// An answer a check cannot read keeps its title, so a report tells what came instead.
func TestUnexpectedKeepsTheTitle(t *testing.T) {
	answer := page(200, "<html><head>\n<title> Security\n check </title></head>")
	answer.step = &ServiceCheckStep{}
	require.Equal(t, ServiceStatus_SERVICE_STATUS_UNKNOWN, unexpected(answer).status)
	require.Equal(t, []string{"<title> Security check </title>"}, answer.step.Found)
}

func TestServiceProbeIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, probe := range serviceProbes {
		require.False(t, seen[probe.id], probe.id)
		seen[probe.id] = true
		require.NotEmpty(t, probe.about, probe.id)
	}
}

func TestYouTubePremiumPrice(t *testing.T) {
	verdict := youtubePremiumVerdict(page(200, "\"countryCode\":\"FR\" {\"text\":\"€7.99\u2060/\u2060month\"}"))
	require.Equal(t, "offered from €7.99/month", verdict.detail)
}

func TestIPTypeVerdict(t *testing.T) {
	scaleway, err := parseIPQuery(page(200, `{"ip":"203.0.113.10","isp":{"asn":"AS12876","org":"Scaleway SAS","isp":"Scaleway SAS"},"location":{"country":"France","country_code":"fr","city":"Paris","state":"Île-de-France","zipcode":"","latitude":48.86,"longitude":2.33,"timezone":"Europe/Paris","localtime":"2026-12-05T15:28:37"},"risk":{"is_mobile":false,"is_vpn":false,"is_tor":false,"is_proxy":false,"is_datacenter":true,"risk_score":0}}`))
	require.NoError(t, err)
	require.Equal(t, &ServiceCheckAddress{
		Ip: "203.0.113.10", CountryCode: "FR", Country: "France", Region: "Île-de-France", City: "Paris",
		Asn: "AS12876", Org: "Scaleway SAS", Isp: "Scaleway SAS", Timezone: "Europe/Paris", Latitude: 48.86, Longitude: 2.33,
		Datacenter: true, Source: ipquerySource,
	}, scaleway)
	datacenter := ipTypeVerdict(scaleway, nil)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_PARTIAL, datacenter.status)
	require.Equal(t, "FR", datacenter.region)
	require.Same(t, scaleway, datacenter.address)
	require.Equal(t, "datacenter · risk 0 · AS12876 Scaleway SAS", datacenter.detail)

	home, err := parseIPQuery(page(200, `{"ip":"5.5.5.5","location":{"country_code":"DE"},"risk":{"risk_score":3}}`))
	require.NoError(t, err)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_AVAILABLE, ipTypeVerdict(home, nil).status)
	require.Equal(t, "residential · risk 3", ipTypeVerdict(home, nil).detail)

	_, err = parseIPQuery(page(200, `not json`))
	require.Error(t, err)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_FAILED, ipTypeVerdict(nil, errors.New("reset")).status)
	// Cloudflare told the country only
	countryOnly := ipTypeVerdict(&ServiceCheckAddress{Ip: "1.2.3.4", CountryCode: "FR", Source: cloudflareSource}, errors.New("ipquery.io answered HTTP 502"))
	require.Equal(t, ServiceStatus_SERVICE_STATUS_FAILED, countryOnly.status)
	require.Equal(t, "FR", countryOnly.region)
}

// serviceTestTransport takes every request, whatever its host, to server, which holds a
// certificate for example.com.
func serviceTestTransport(t *testing.T, handler http.HandlerFunc) (http.RoundTripper, *int) {
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	dials := new(int)
	var lock sync.Mutex
	return chromeTransport{
		rootCAs: server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs,
		dial: func(ctx context.Context, address string) (net.Conn, error) {
			lock.Lock()
			*dials++
			lock.Unlock()
			var dialer net.Dialer
			return dialer.DialContext(ctx, "tcp", server.Listener.Addr().String())
		},
	}, dials
}

func TestServiceClientThroughDialer(t *testing.T) {
	transport, dials := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.SetCookie(w, &http.Cookie{Name: "seen", Value: "1"})
			http.Redirect(w, r, "/us-en/end", http.StatusFound)
		case "/us-en/end":
			cookie, _ := r.Cookie("seen")
			if cookie == nil || r.Header.Get("User-Agent") != serviceCheckAgent {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte("ok"))
		}
	})
	client := &serviceClient{transport: transport}
	client.jar, _ = newServiceJar()

	followed, err := client.get(context.Background(), "https://example.com/start", true)
	require.NoError(t, err)
	require.Equal(t, 200, followed.code)
	require.Equal(t, "ok", followed.body)
	require.Equal(t, "/us-en/end", followed.final.Path)

	first, err := client.get(context.Background(), "https://example.com/start", false)
	require.NoError(t, err)
	require.Equal(t, http.StatusFound, first.code)
	require.Equal(t, "/us-en/end", first.location)
	require.Equal(t, 3, *dials)
}

func TestRunServiceChecks(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Path))
	})
	probe := func(id, path string, verdict serviceVerdict) serviceProbe {
		return serviceProbe{id, ServiceCategory_SERVICE_CATEGORY_AI, "about " + id, func(ctx context.Context, c *serviceClient) serviceVerdict {
			page, err := c.get(ctx, "https://example.com"+path, false)
			if err != nil || page.body != path {
				return failed(errors.New("wrong page"))
			}
			return verdict
		}}
	}
	probes := []serviceProbe{
		probe("a", "/a", serviceVerdict{status: ServiceStatus_SERVICE_STATUS_AVAILABLE, region: "de"}),
		probe("b", "/b", serviceVerdict{status: ServiceStatus_SERVICE_STATUS_BLOCKED, address: &ServiceCheckAddress{Ip: "1.2.3.4", Source: ipquerySource}}),
		{"c", ServiceCategory_SERVICE_CATEGORY_SOCIAL, "", func(context.Context, *serviceClient) serviceVerdict { panic("boom") }},
	}
	var reports []*ServiceCheckReport
	err := runServiceChecks(context.Background(), "proxy", probes, transport, func(report *ServiceCheckReport) error {
		reports = append(reports, report)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, reports, 4)
	require.False(t, reports[0].Done)
	for _, result := range reports[0].Results {
		require.Equal(t, ServiceStatus_SERVICE_STATUS_CHECKING, result.Status)
		require.Empty(t, result.Steps)
	}
	require.Equal(t, "about a", reports[0].Results[0].About)
	last := reports[3]
	require.True(t, last.Done)
	require.Equal(t, "proxy", last.Tag)
	require.Equal(t, "1.2.3.4", last.Ip)
	require.Equal(t, "1.2.3.4", last.Address.Ip)
	require.Equal(t, []string{"a", "b", "c"}, []string{last.Results[0].Id, last.Results[1].Id, last.Results[2].Id})
	require.Equal(t, ServiceStatus_SERVICE_STATUS_AVAILABLE, last.Results[0].Status)
	require.Equal(t, "DE", last.Results[0].Region)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_BLOCKED, last.Results[1].Status)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_UNKNOWN, last.Results[2].Status)
	// each check shows the requests it made
	require.Len(t, last.Results[0].Steps, 1)
	require.Equal(t, "https://example.com/a", last.Results[0].Steps[0].Url)
	require.EqualValues(t, 200, last.Results[0].Steps[0].Code)
	require.Empty(t, last.Results[2].Steps)
	for _, report := range reports[1:3] {
		require.False(t, report.Done)
	}
}

func TestRunServiceChecksStopsWhenTheAppLeaves(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {})
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	probes := []serviceProbe{{"slow", ServiceCategory_SERVICE_CATEGORY_AI, "", func(ctx context.Context, _ *serviceClient) serviceVerdict {
		<-release
		return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_AVAILABLE}
	}}}
	sent := 0
	err := runServiceChecks(ctx, "proxy", probes, transport, func(*ServiceCheckReport) error {
		sent++
		cancel()
		return nil
	})
	close(release)
	require.Error(t, err)
	require.Equal(t, 1, sent)
}

// TestServiceChecksLive asks the real services, directly: HIDDIFY_SERVICE_CHECK_E2E=1.
func TestServiceChecksLive(t *testing.T) {
	if os.Getenv("HIDDIFY_SERVICE_CHECK_E2E") == "" {
		t.Skip("set HIDDIFY_SERVICE_CHECK_E2E=1 to ask the real services")
	}
	var last *ServiceCheckReport
	err := runServiceChecks(context.Background(), "direct", serviceProbes, chromeTransport{}, func(report *ServiceCheckReport) error {
		last = report
		return nil
	})
	require.NoError(t, err)
	require.True(t, last.Done)
	for _, result := range last.Results {
		t.Logf("%-18s %-26s %-3s %s", result.Id, result.Status, result.Region, result.Detail)
		for _, step := range result.Steps {
			t.Logf("    %d %s %dms %v %s", step.Code, step.Url, step.DurationMs, step.Found, step.Error)
		}
		require.NotEqual(t, ServiceStatus_SERVICE_STATUS_CHECKING, result.Status)
	}
	t.Logf("ip %s", last.Ip)
}

func TestServiceCheckSteps(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/fr-en/title/81280792", http.StatusFound)
		case "/fr-en/title/81280792":
			w.Header().Set("Server", "envoy")
			_, _ = w.Write([]byte(`<html>"requestCountry":{"id":"FR"}</html>`))
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\n  \"ip\": \"1.2.3.4\"\n}"))
		}
	})
	client := &serviceClient{transport: transport}
	client.jar, _ = newServiceJar()

	page, err := client.get(context.Background(), "https://example.com/start", true)
	require.NoError(t, err)
	require.Equal(t, "fr", netflixRegion(page))
	_, err = client.get(context.Background(), "https://example.com/json", false)
	require.NoError(t, err)

	steps := client.takeSteps()
	require.Len(t, steps, 2)
	followed := steps[0]
	require.Equal(t, "https://example.com/start", followed.Url)
	require.EqualValues(t, 200, followed.Code)
	require.Equal(t, []string{"https://example.com/fr-en/title/81280792"}, followed.Redirects)
	require.Equal(t, "envoy", followed.Server)
	// what the verdict rests on: the path the region came from
	require.Equal(t, []string{"/fr-en/title/"}, followed.Found)
	require.Empty(t, followed.Excerpt, "a page is not quoted")
	require.Equal(t, `{ "ip": "1.2.3.4" }`, steps[1].Excerpt)
	require.Positive(t, steps[1].Size)
}

func TestServiceCheckStepOfAFailedRequest(t *testing.T) {
	client := &serviceClient{transport: chromeTransport{dial: func(context.Context, string) (net.Conn, error) {
		return nil, errors.New("proxy refused")
	}}}
	_, err := client.get(context.Background(), "https://example.com/", false)
	require.Error(t, err)
	steps := client.takeSteps()
	require.Len(t, steps, 1)
	require.Zero(t, steps[0].Code)
	require.Contains(t, steps[0].Error, "proxy refused")
}

func TestAddressFallsBackOnCloudflare(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/trace" {
			_, _ = w.Write([]byte("fl=1\nip=203.0.113.10\nloc=FR\n"))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	})
	defer func(ipquery, trace string) { ipqueryURL, addressTraceURL = ipquery, trace }(ipqueryURL, addressTraceURL)
	ipqueryURL, addressTraceURL = "https://example.com/ipquery", "https://example.com/trace"
	client := &serviceClient{transport: transport}
	address, err := client.exitAddress(context.Background())
	require.ErrorContains(t, err, "HTTP 502")
	require.True(t, proto.Equal(&ServiceCheckAddress{Ip: "203.0.113.10", CountryCode: "FR", Source: cloudflareSource}, address), address.String())
	require.Len(t, client.takeSteps(), 2)
}

func TestGooglePageIsFetchedOnceARun(t *testing.T) {
	var lock sync.Mutex
	asked := 0
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		asked++
		lock.Unlock()
		switch r.URL.Path {
		case "/gemini":
			_, _ = w.Write([]byte(`,2,1,200,"IRN"`))
		case "/ipquery":
			_, _ = w.Write([]byte(`{"ip":"203.0.113.10","location":{"country_code":"DE"},"risk":{"is_datacenter":true}}`))
		}
	})
	defer func(gemini, ipquery string) { geminiPage, ipqueryURL = gemini, ipquery }(geminiPage, ipqueryURL)
	geminiPage, ipqueryURL = "https://example.com/gemini", "https://example.com/ipquery"
	run := &serviceRun{}
	var wait sync.WaitGroup
	verdicts := make([]serviceVerdict, 4)
	for i := range verdicts {
		wait.Add(1)
		go func() {
			defer wait.Done()
			verdicts[i] = checkService(context.Background(), serviceProbe{check: checkGemini}, transport, run)
		}()
	}
	wait.Wait()
	require.Equal(t, 2, asked, "Google's page and the address, once each")
	for _, verdict := range verdicts {
		require.Equal(t, ServiceStatus_SERVICE_STATUS_UNKNOWN, verdict.status)
		require.Equal(t, "DE", verdict.region)
		require.Equal(t, "Google places the address in IR", verdict.detail)
		require.Len(t, verdict.steps, 2)
		require.Equal(t, []string{`,2,1,200,"IRN"`}, verdict.steps[0].Found)
	}
	// each its own copy
	require.NotSame(t, verdicts[0].steps[0], verdicts[1].steps[0])
}

// metaChallengePage is the page Meta serves with HTTP 403 to an address it does not trust yet.
const metaChallengePage = `<!DOCTYPE html>
<html>
<head>
<title>Meta AI</title>
</head>
<body>
<script>
(function() {
  function executeChallenge() {
    fetch('/__rd_verify_Q_6hBQVnrPzC?challenge=3', {
      method: 'POST',
    })
    .finally(() => window.location.reload());
  }
})();
</script>
</body>
</html>`

// hiddify-core#259: Meta answers a hosting provider's address with its browser check, which a
// browser passes; the check passes it too and reads the site that comes after.
func TestMetaAIPassesTheBrowserCheck(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/meta":
			if cookie, _ := r.Cookie("rd_challenge"); cookie == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(metaChallengePage))
				return
			}
			_, _ = w.Write([]byte("<html><title>Meta AI - Your AI Assistant</title></html>"))
		case r.URL.Path == "/__rd_verify_Q_6hBQVnrPzC" && r.Method == http.MethodPost && r.URL.Query().Get("challenge") == "3":
			http.SetCookie(w, &http.Cookie{Name: "rd_challenge", Value: "1", Path: "/"})
		case r.URL.Path == "/ipquery":
			_, _ = w.Write([]byte(`{"ip":"203.0.113.10","location":{"country_code":"FI"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	defer func(site, ipquery string) { metaAISite, ipqueryURL = site, ipquery }(metaAISite, ipqueryURL)
	metaAISite, ipqueryURL = "https://example.com/meta", "https://example.com/ipquery"
	client := &serviceClient{transport: transport}
	client.jar, _ = newServiceJar()

	verdict := checkMetaAI(context.Background(), client)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_AVAILABLE, verdict.status, verdict.detail)
	require.Equal(t, "FI", verdict.region)
	steps := client.takeSteps()
	require.Len(t, steps, 3)
	require.EqualValues(t, http.StatusForbidden, steps[0].Code)
	require.NotEmpty(t, steps[0].Found, "the report shows the browser check")
	require.EqualValues(t, http.StatusOK, steps[1].Code)
}

// A site that keeps answering with the browser check is not called blocked.
func TestMetaAIBrowserCheckThatStays(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(metaChallengePage))
		case "/ipquery":
			_, _ = w.Write([]byte(`{"ip":"203.0.113.10","location":{"country_code":"FI"}}`))
		}
	})
	defer func(site, ipquery string) { metaAISite, ipqueryURL = site, ipquery }(metaAISite, ipqueryURL)
	metaAISite, ipqueryURL = "https://example.com/meta", "https://example.com/ipquery"
	client := &serviceClient{transport: transport}
	client.jar, _ = newServiceJar()

	verdict := checkMetaAI(context.Background(), client)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_UNKNOWN, verdict.status)
	require.Equal(t, "FI", verdict.region)
}

// telegramAnswer is a Telegram server's resPQ to hello, a req_pq_multi.
func telegramAnswer(hello []byte) string {
	answer := binary.LittleEndian.AppendUint64(nil, 0)
	answer = binary.LittleEndian.AppendUint64(answer, 1)
	answer = binary.LittleEndian.AppendUint32(answer, 80)
	answer = binary.LittleEndian.AppendUint32(answer, telegramResPQ)
	answer = append(answer, hello[24:]...)
	return string(append(answer, make([]byte, 60)...))
}

func TestTelegramVerdict(t *testing.T) {
	nonce := telegramNonce{1, 2, 3}
	resPQ := telegramAnswer(telegramHello(nonce, time.Now()))
	site := `<html><title>Telegram Messenger</title>`
	reset := errors.New("reset")
	for _, tc := range []struct {
		name      string
		server    *servicePage
		serverErr error
		site      *servicePage
		siteErr   error
		status    ServiceStatus
		detail    string
	}{
		{"both", page(200, resPQ), nil, page(200, site), nil, ServiceStatus_SERVICE_STATUS_AVAILABLE, ""},
		{"server only", page(200, resPQ), nil, nil, reset, ServiceStatus_SERVICE_STATUS_PARTIAL, "the apps connect"},
		{"another page for the site", page(200, resPQ), nil, page(200, "<title>Sign in</title>"), nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "the apps connect"},
		{"site only", nil, reset, page(200, site), nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "t.me opens"},
		{"another nonce", page(200, telegramAnswer(telegramHello(telegramNonce{9}, time.Now()))), nil, page(200, site), nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "t.me opens"},
		{"a filter's page for the server", page(200, "<title>Blocked by the network, call your provider</title>"), nil, nil, reset, ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 200"},
		{"short answer", page(404, "\x6c\xfe\xff\xff"), nil, nil, reset, ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 404"},
		{"site refuses", nil, reset, page(403, ""), nil, ServiceStatus_SERVICE_STATUS_BLOCKED, "403"},
		{"none", nil, reset, nil, reset, ServiceStatus_SERVICE_STATUS_FAILED, "reset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := telegramVerdict(tc.server, tc.serverErr, nonce, tc.site, tc.siteErr, at("DE"))
			require.Equal(t, tc.status, got.status, got.detail)
			require.Contains(t, got.detail, tc.detail)
			if tc.status != ServiceStatus_SERVICE_STATUS_FAILED {
				require.Equal(t, "DE", got.region)
			}
		})
	}
}

func TestCheckTelegram(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			hello, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || len(hello) != 40 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(telegramAnswer(hello)))
		case "/t.me":
			_, _ = w.Write([]byte("<title>Telegram Messenger</title>"))
		case "/ipquery":
			_, _ = w.Write([]byte(`{"ip":"203.0.113.10","location":{"country_code":"FR"}}`))
		}
	})
	defer func(server, site, ipquery string) { telegramServer, telegramSite, ipqueryURL = server, site, ipquery }(telegramServer, telegramSite, ipqueryURL)
	telegramServer, telegramSite, ipqueryURL = "https://example.com/api", "https://example.com/t.me", "https://example.com/ipquery"
	client := &serviceClient{transport: transport}
	client.jar, _ = newServiceJar()

	verdict := checkTelegram(context.Background(), client)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_AVAILABLE, verdict.status, verdict.detail)
	require.Equal(t, "FR", verdict.region)
	methods := map[string]string{}
	steps := client.takeSteps()
	for _, step := range steps {
		methods[step.Url] = step.Method
	}
	require.Equal(t, http.MethodPost, methods[telegramServer])
	require.Equal(t, http.MethodGet, methods[telegramSite])
	// the binary answer does not go into the report, whose strings must be UTF-8
	_, err := proto.Marshal(&ServiceCheckResult{Steps: steps})
	require.NoError(t, err)
}

// A site whose packets are dropped takes the whole time of the check; the address, which the other
// checks of the run use too, is still looked up.
func TestTelegramSiteThatHangsLeavesTheAddress(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			hello, _ := io.ReadAll(r.Body)
			_, _ = w.Write([]byte(telegramAnswer(hello)))
		case "/t.me":
			<-r.Context().Done()
		case "/ipquery":
			_, _ = w.Write([]byte(`{"ip":"203.0.113.10","location":{"country_code":"FR"}}`))
		}
	})
	defer func(server, site, ipquery string) { telegramServer, telegramSite, ipqueryURL = server, site, ipquery }(telegramServer, telegramSite, ipqueryURL)
	telegramServer, telegramSite, ipqueryURL = "https://example.com/api", "https://example.com/t.me", "https://example.com/ipquery"
	run := &serviceRun{}
	client := &serviceClient{transport: transport, run: run}
	client.jar, _ = newServiceJar()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	verdict := checkTelegram(ctx, client)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_PARTIAL, verdict.status, verdict.detail)
	require.Equal(t, "FR", verdict.region)
	require.NotNil(t, run.exit)
}

// awsPage is an answer that came from link.
func awsPage(code int, link, body string) *servicePage {
	final, _ := url.Parse(link)
	return &servicePage{code: code, body: body, final: final}
}

func TestAWSVerdict(t *testing.T) {
	const (
		site   = "https://aws.amazon.com/"
		signIn = "https://us-east-2.signin.aws.amazon.com/oauth"
	)
	home := awsPage(200, site, "<title>Cloud Computing &amp; AI Services - Amazon Web Services (AWS)</title>")
	console := awsPage(200, signIn, `<title>Amazon Web Services Sign-In</title>`)
	reset := errors.New("reset")
	for _, tc := range []struct {
		name       string
		site       *servicePage
		siteErr    error
		console    *servicePage
		consoleErr error
		status     ServiceStatus
		detail     string
	}{
		{"both", home, nil, console, nil, ServiceStatus_SERVICE_STATUS_AVAILABLE, ""},
		{"site only", home, nil, nil, reset, ServiceStatus_SERVICE_STATUS_PARTIAL, "aws.amazon.com opens"},
		{"console refuses", home, nil, awsPage(403, signIn, ""), nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "aws.amazon.com opens"},
		{"console sends back to the site", home, nil, home, nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "aws.amazon.com opens"},
		{"a host that only looks like the sign-in", home, nil, awsPage(200, "https://evilsignin.aws.amazon.com/", "<title>AWS</title>"), nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "aws.amazon.com opens"},
		{"console only", nil, reset, console, nil, ServiceStatus_SERVICE_STATUS_PARTIAL, "sign-in page opens"},
		{"both refuse", awsPage(403, site, "<title>ERROR</title>"), nil, awsPage(403, signIn, ""), nil, ServiceStatus_SERVICE_STATUS_BLOCKED, "403"},
		{"site refuses, console hangs", awsPage(451, site, ""), nil, nil, reset, ServiceStatus_SERVICE_STATUS_BLOCKED, "451"},
		{"console refuses, a filter's page for the site", awsPage(200, site, "<title>Blocked by the network</title>"), nil, awsPage(403, signIn, ""), nil, ServiceStatus_SERVICE_STATUS_BLOCKED, "403"},
		{"a filter's page for both", awsPage(200, site, "<title>Filter</title>"), nil, awsPage(200, signIn, "<title>Filter</title>"), nil, ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 200"},
		{"a browser check for the console", nil, reset, awsPage(202, signIn, ""), nil, ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 202"},
		{"none", nil, reset, nil, reset, ServiceStatus_SERVICE_STATUS_FAILED, "reset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := awsVerdict(tc.site, tc.siteErr, tc.console, tc.consoleErr, at("DE"))
			require.Equal(t, tc.status, got.status, got.detail)
			require.Contains(t, got.detail, tc.detail)
			if tc.status != ServiceStatus_SERVICE_STATUS_FAILED {
				require.Equal(t, "DE", got.region)
			}
		})
	}
}

// A console whose packets are dropped takes the whole time of the check; the site and the address,
// asked at the same time, still answer.
func TestAWSConsoleThatHangsLeavesTheRest(t *testing.T) {
	transport, _ := serviceTestTransport(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/site":
			_, _ = w.Write([]byte("<title>Amazon Web Services</title>"))
		case "/console":
			<-r.Context().Done()
		case "/ipquery":
			_, _ = w.Write([]byte(`{"ip":"203.0.113.10","location":{"country_code":"FR"}}`))
		}
	})
	defer func(site, console, ipquery string) { awsSite, awsConsole, ipqueryURL = site, console, ipquery }(awsSite, awsConsole, ipqueryURL)
	awsSite, awsConsole, ipqueryURL = "https://example.com/site", "https://example.com/console", "https://example.com/ipquery"
	client := &serviceClient{transport: transport, run: &serviceRun{}}
	client.jar, _ = newServiceJar()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	verdict := checkAWS(ctx, client)
	require.Equal(t, ServiceStatus_SERVICE_STATUS_PARTIAL, verdict.status, verdict.detail)
	require.Contains(t, verdict.detail, "aws.amazon.com opens")
	require.Equal(t, "FR", verdict.region)
}

// TestCheckAWSLive asks AWS itself, with no proxy.
func TestCheckAWSLive(t *testing.T) {
	if os.Getenv("HIDDIFY_SERVICE_CHECK_E2E") == "" {
		t.Skip("set HIDDIFY_SERVICE_CHECK_E2E=1 to ask the real services")
	}
	client := &serviceClient{transport: chromeTransport{}, run: &serviceRun{}}
	client.jar, _ = newServiceJar()
	ctx, cancel := context.WithTimeout(context.Background(), serviceCheckTimeout)
	defer cancel()
	verdict := checkAWS(ctx, client)
	for _, step := range client.takeSteps() {
		t.Logf("%d %s %dms %v %v %s", step.Code, step.Url, step.DurationMs, step.Redirects, step.Found, step.Error)
	}
	require.Equal(t, ServiceStatus_SERVICE_STATUS_AVAILABLE, verdict.status, verdict.detail)
}

func TestLinkedInVerdict(t *testing.T) {
	const (
		site = "https://www.linkedin.com/"
		home = "<title>LinkedIn: Log In or Sign Up</title>"
	)
	for _, tc := range []struct {
		name   string
		page   *servicePage
		status ServiceStatus
		detail string
	}{
		{"opens", awsPage(200, site, home), ServiceStatus_SERVICE_STATUS_AVAILABLE, ""},
		{"a country's site", awsPage(200, "https://nl.linkedin.com/", "<title>Meld u aan of schrijf u in | LinkedIn</title>"), ServiceStatus_SERVICE_STATUS_AVAILABLE, ""},
		{"LinkedIn's own refusal", awsPage(999, site, ""), ServiceStatus_SERVICE_STATUS_BLOCKED, "refused (HTTP 999)"},
		{"forbidden", awsPage(403, site, ""), ServiceStatus_SERVICE_STATUS_BLOCKED, "403"},
		{"legal reasons", awsPage(451, site, ""), ServiceStatus_SERVICE_STATUS_BLOCKED, "451"},
		{"cloudflare challenge", &servicePage{code: 403, header: http.Header{"Cf-Mitigated": {"challenge"}}}, ServiceStatus_SERVICE_STATUS_UNKNOWN, "person"},
		{"a CAPTCHA", awsPage(200, site, "<title>Checking your browser - reCAPTCHA</title>"), ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 200"},
		{"a filter's page", awsPage(200, "https://filter.example/", "<title>LinkedIn is blocked</title>"), ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 200"},
		{"a host that only looks like it", awsPage(200, "https://evillinkedin.com/", home), ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 200"},
		{"down", awsPage(502, site, home), ServiceStatus_SERVICE_STATUS_UNKNOWN, "HTTP 502"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := linkedInVerdict(tc.page, at("DE"))
			require.Equal(t, tc.status, got.status, got.detail)
			require.Contains(t, got.detail, tc.detail)
			require.Equal(t, "DE", got.region)
			// the country is only shown: without it the verdict is the same
			require.Equal(t, tc.status, linkedInVerdict(tc.page, nil).status)
		})
	}
}

// TestCheckLinkedInLive asks LinkedIn itself, with no proxy.
func TestCheckLinkedInLive(t *testing.T) {
	if os.Getenv("HIDDIFY_SERVICE_CHECK_E2E") == "" {
		t.Skip("set HIDDIFY_SERVICE_CHECK_E2E=1 to ask the real services")
	}
	client := &serviceClient{transport: chromeTransport{}, run: &serviceRun{}}
	client.jar, _ = newServiceJar()
	ctx, cancel := context.WithTimeout(context.Background(), serviceCheckTimeout)
	defer cancel()
	verdict := checkLinkedIn(ctx, client)
	for _, step := range client.takeSteps() {
		t.Logf("%d %s %dms %v %v %s", step.Code, step.Url, step.DurationMs, step.Redirects, step.Found, step.Error)
	}
	require.Equal(t, ServiceStatus_SERVICE_STATUS_AVAILABLE, verdict.status, verdict.detail)
}
