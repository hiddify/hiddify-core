package hcore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sagernet/sing-box/hiddify/redact"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"golang.org/x/text/language"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// Service check: whether services that limit where they work, or that turn away the addresses of
// datacenters and proxies, take a proxy, and where they place it. It runs only when the user asks,
// for one proxy: every service is asked through that proxy alone, with the TLS handshake of Chrome,
// as a browser would. Nothing of it runs in the background.

const (
	// serviceCheckTimeout is how long one service may take, its redirects and second requests
	// included
	serviceCheckTimeout = 15 * time.Second
	// serviceCheckParallel services are asked at once
	serviceCheckParallel = 6
	// serviceCheckBodyMax is as much of a page as a check reads: the marks it looks for come early
	serviceCheckBodyMax = 4 << 20
	// serviceCheckRedirects is as many redirects as a check follows
	serviceCheckRedirects = 10
	serviceCheckAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

func (s *CoreService) CheckServices(in *ServiceCheckRequest, stream grpc.ServerStreamingServer[ServiceCheckReport]) error {
	return static.CheckServices(stream.Context(), in, stream.Send)
}

// CheckServices asks every service through the proxy of in, or the one its group uses now, or,
// with no tag, the way the user's traffic leaves (extra security hop included), and sends the
// report as each answers; it returns once all have, or ctx or the core ends.
func (h *HiddifyInstance) CheckServices(ctx context.Context, in *ServiceCheckRequest, send func(*ServiceCheckReport) error) error {
	box, coreCtx := h.running()
	if box == nil || coreCtx == nil {
		return status.Error(codes.FailedPrecondition, "the core is not running")
	}
	tag := in.Tag
	if tag == "" {
		tag = h.activeSpeedTestTag()
	} else {
		tag = resolveActiveOutbound(box, tag, h.UrlTestHistory())
	}
	outbound, loaded := box.Outbound().Outbound(tag)
	if !loaded {
		return status.Error(codes.NotFound, "outbound not found: "+tag)
	}
	if in.Tag == "" {
		// the connection in use is the way the user's traffic leaves: the route's final outbound,
		// which is the extra security hop (Psiphon, WARP) in front of the proxy when one is on. The
		// sites see its exit, not the proxy's; the report still names the proxy.
		if final := box.Outbound().Default(); final != nil {
			outbound = final
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(coreCtx, cancel)
	defer stop()
	transport := chromeTransport{dial: func(ctx context.Context, address string) (net.Conn, error) {
		return outbound.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(address))
	}}
	Log(LogLevel_DEBUG, LogType_CORE, "checking services through ", outbound.Tag(), " for ", tag)
	return runServiceChecks(ctx, tag, serviceProbes, transport, send)
}

// serviceProbe checks one service.
type serviceProbe struct {
	id       string
	category ServiceCategory
	// what the check asks and what it reads, for the user who opens it
	about string
	check func(ctx context.Context, c *serviceClient) serviceVerdict
}

type serviceVerdict struct {
	status ServiceStatus
	region string
	detail string
	// the address the services see, when the check looked it up
	address *ServiceCheckAddress
	// the requests the check made
	steps []*ServiceCheckStep
}

// runServiceChecks runs probes through transport, a few at a time, and sends the whole report at
// the start and after each answer.
func runServiceChecks(ctx context.Context, tag string, probes []serviceProbe, transport http.RoundTripper, send func(*ServiceCheckReport) error) error {
	report := &ServiceCheckReport{Tag: tag}
	for _, probe := range probes {
		report.Results = append(report.Results, &ServiceCheckResult{Id: probe.id, Category: probe.category, Status: ServiceStatus_SERVICE_STATUS_CHECKING, About: probe.about})
	}
	report.Done = len(probes) == 0
	if err := send(proto.Clone(report).(*ServiceCheckReport)); err != nil || report.Done {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type answer struct {
		index   int
		verdict serviceVerdict
	}
	answers := make(chan answer, len(probes))
	slots := make(chan struct{}, serviceCheckParallel)
	run := &serviceRun{}
	for i, probe := range probes {
		go func() {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				answers <- answer{i, serviceVerdict{status: ServiceStatus_SERVICE_STATUS_FAILED, detail: "cancelled"}}
				return
			}
			defer func() { <-slots }()
			answers <- answer{i, checkService(ctx, probe, transport, run)}
		}()
	}
	for range probes {
		var a answer
		select {
		case a = <-answers:
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()
		}
		result := report.Results[a.index]
		result.Status, result.Region, result.Detail = a.verdict.status, strings.ToUpper(a.verdict.region), a.verdict.detail
		result.Steps = a.verdict.steps
		if address := a.verdict.address; address != nil && (report.Address == nil || report.Address.Source != ipquerySource && address.Source == ipquerySource) {
			report.Address = address
			report.Ip = address.Ip
		}
		report.Done = !hasChecking(report.Results)
		if err := send(proto.Clone(report).(*ServiceCheckReport)); err != nil {
			return err
		}
	}
	return nil
}

func hasChecking(results []*ServiceCheckResult) bool {
	for _, result := range results {
		if result.Status == ServiceStatus_SERVICE_STATUS_CHECKING {
			return true
		}
	}
	return false
}

// checkService runs probe in its time, with a client of its own: its cookies are its own.
func checkService(ctx context.Context, probe serviceProbe, transport http.RoundTripper, run *serviceRun) (verdict serviceVerdict) {
	ctx, cancel := context.WithTimeout(ctx, serviceCheckTimeout)
	defer cancel()
	jar, _ := newServiceJar()
	client := &serviceClient{transport: transport, jar: jar, run: run}
	defer func() {
		// a probe that panics is a bug in the probe (a page it did not expect): it must not take the
		// VPN down with it, and it must not pass for an unknown answer either. Its stack goes to
		// the log as an error, and the result says it is a bug of the check.
		if r := recover(); r != nil {
			Log(LogLevel_ERROR, LogType_CORE, fmt.Sprintf("service check %s panicked: %v\n%s", probe.id, r, debug.Stack()))
			verdict = serviceVerdict{status: ServiceStatus_SERVICE_STATUS_UNKNOWN, detail: fmt.Sprint("the check has a bug (it panicked, see the log): ", r)}
		}
		verdict.steps = client.takeSteps()
	}()
	return probe.check(ctx, client)
}

// serviceRun is what the checks of one run share: a page more than one of them reads.
type serviceRun struct {
	googleOnce sync.Once
	google     *servicePage
	googleStep *ServiceCheckStep
	googleErr  error

	exitOnce  sync.Once
	exit      *ServiceCheckAddress
	exitSteps []*ServiceCheckStep
	exitErr   error // why ipquery.io told nothing, even when Cloudflare told the country
}

func newServiceJar() (http.CookieJar, error) { return cookiejar.New(nil) }

// serviceClient fetches pages for a check, and keeps a step for each.
type serviceClient struct {
	transport http.RoundTripper
	jar       http.CookieJar
	run       *serviceRun

	lock  sync.Mutex
	steps []*ServiceCheckStep
}

func (c *serviceClient) addStep(step *ServiceCheckStep) {
	c.lock.Lock()
	defer c.lock.Unlock()
	c.steps = append(c.steps, step)
}

func (c *serviceClient) takeSteps() []*ServiceCheckStep {
	c.lock.Lock()
	defer c.lock.Unlock()
	steps := c.steps
	c.steps = nil
	return steps
}

// servicePage is what a check reads of an answer.
type servicePage struct {
	code     int
	location string   // where a redirect that was not followed points
	final    *url.URL // where the redirects that were followed ended
	header   http.Header
	body     string
	// the request's step, where what the verdict rests on is kept
	step *ServiceCheckStep
}

// find is the first group of pattern in the body, or "", and keeps what it matched.
func (p *servicePage) find(pattern *regexp.Regexp) string { return p.findIn(pattern, p.body) }

// findIn is the first group of pattern in text, or "", and keeps what it matched.
func (p *servicePage) findIn(pattern *regexp.Regexp, text string) string {
	found := pattern.FindStringSubmatch(text)
	if len(found) < 2 {
		return ""
	}
	p.keep(found[0])
	return found[1]
}

// matches is whether pattern is in text, and keeps what it matched.
func (p *servicePage) matches(pattern *regexp.Regexp, text string) bool {
	found := pattern.FindString(text)
	if found == "" {
		return false
	}
	p.keep(found)
	return true
}

// has is whether the body holds text, and keeps it when it does.
func (p *servicePage) has(text string) bool {
	if !strings.Contains(p.body, text) {
		return false
	}
	p.keep(text)
	return true
}

// keep adds text to what the verdict rests on.
func (p *servicePage) keep(text string) {
	if p.step == nil {
		return
	}
	text = clip(text, 160)
	for _, kept := range p.step.Found {
		if kept == text {
			return
		}
	}
	p.step.Found = append(p.step.Found, text)
}

var spaces = regexp.MustCompile(`\s+`)

// clip is text in one line, cut to at most n bytes on a rune.
func clip(text string, n int) string {
	text = strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	if len(text) <= n {
		return text
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// get fetches link; follow takes the redirects to their end, else the first answer comes back.
func (c *serviceClient) get(ctx context.Context, link string, follow bool, headers ...string) (*servicePage, error) {
	return c.fetch(ctx, http.MethodGet, link, nil, follow, headers...)
}

// fetch sends body to link with method and reads the answer, as a step of the report.
func (c *serviceClient) fetch(ctx context.Context, method, link string, body io.Reader, follow bool, headers ...string) (*servicePage, error) {
	request, err := http.NewRequestWithContext(ctx, method, link, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", serviceCheckAgent)
	request.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	request.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	step := &ServiceCheckStep{Url: link, Method: method}
	c.addStep(step)
	start := time.Now()
	client := &http.Client{Transport: c.transport, Jar: c.jar}
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if !follow {
			return http.ErrUseLastResponse
		}
		if len(via) >= serviceCheckRedirects {
			return E.New("stopped after ", serviceCheckRedirects, " redirects")
		}
		step.Redirects = append(step.Redirects, next.URL.String())
		return nil
	}
	fail := func(err error) (*servicePage, error) {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		step.DurationMs = time.Since(start).Milliseconds()
		step.Error = redact.String(err.Error())
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return fail(err)
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, serviceCheckBodyMax))
	if err != nil && len(answer) == 0 {
		return fail(err)
	}
	step.DurationMs = time.Since(start).Milliseconds()
	step.Code = int32(response.StatusCode)
	step.Location = response.Header.Get("Location")
	step.Size = int64(len(answer))
	step.ContentType = response.Header.Get("Content-Type")
	step.Server = response.Header.Get("Server")
	// a short answer meant to be read, not a page
	if kind := step.ContentType; strings.Contains(kind, "json") || strings.HasPrefix(kind, "text/plain") {
		step.Excerpt = clip(string(answer), 400)
	}
	return &servicePage{
		code:     response.StatusCode,
		location: step.Location,
		final:    response.Request.URL,
		header:   response.Header,
		body:     string(answer),
		step:     step,
	}, nil
}

// post sends an empty POST to link, as a page's script does, and keeps the cookies it sets; the
// answer is not read. It is not a step of the report, which shows only the pages fetched.
func (c *serviceClient) post(ctx context.Context, link string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, link, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", serviceCheckAgent)
	request.Header.Set("Accept", "*/*")
	client := &http.Client{Transport: c.transport, Jar: c.jar}
	response, err := client.Do(request)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, serviceCheckBodyMax))
	return nil
}

func failed(err error) serviceVerdict {
	return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_FAILED, detail: redact.String(err.Error())}
}

// pageTitle is the title of an HTML page.
var pageTitle = regexp.MustCompile(`(?is)<title[^>]*>([^<]{1,200})</title>`)

// unexpected is the verdict of an answer the check cannot read; the page's title is kept, so the
// report tells what came instead.
func unexpected(page *servicePage) serviceVerdict {
	page.find(pageTitle)
	return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_UNKNOWN, detail: fmt.Sprintf("unexpected response (HTTP %d)", page.code)}
}

func available(region string) serviceVerdict {
	return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_AVAILABLE, region: strings.ToUpper(region)}
}

func blocked(region, detail string) serviceVerdict {
	return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_BLOCKED, region: strings.ToUpper(region), detail: detail}
}

// challenged is whether Cloudflare asks the browser to prove it is a person.
func challenged(page *servicePage) bool { return page.header.Get("Cf-Mitigated") == "challenge" }

// refused is the verdict of an answer that turns the address away outright, or that asks the
// browser to prove it is a person first, which a browser passes and a check cannot.
func refused(page *servicePage) (serviceVerdict, bool) {
	if challenged(page) {
		page.keep("cf-mitigated: challenge")
		return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_UNKNOWN, detail: "Cloudflare asks the browser to prove it is a person"}, true
	}
	switch page.code {
	case http.StatusForbidden, http.StatusUnavailableForLegalReasons:
		return blocked("", fmt.Sprintf("refused (HTTP %d)", page.code)), true
	}
	return serviceVerdict{}, false
}

// sanctioned are the countries where the services checked here do not offer themselves, by their
// own lists: what decides when a service only tells the region.
var sanctioned = map[string]bool{"CN": true, "HK": true, "MO": true, "RU": true, "BY": true, "IR": true, "KP": true, "CU": true, "SY": true}

func byRegion(region string) serviceVerdict {
	if sanctioned[strings.ToUpper(region)] {
		return blocked(region, "not offered in this region")
	}
	return available(region)
}

// byAbsence is blocked where the service is absent, available elsewhere.
func byAbsence(region string, absent map[string]bool) serviceVerdict {
	if absent[strings.ToUpper(region)] {
		return blocked(region, "not offered in this region")
	}
	return available(region)
}

// byList is available where the service lists region, blocked elsewhere.
func byList(region string, offered map[string]bool) serviceVerdict {
	if !offered[strings.ToUpper(region)] {
		return blocked(region, "not offered in this region")
	}
	return available(region)
}

func countries(codes string) map[string]bool {
	set := make(map[string]bool)
	for _, code := range strings.Fields(codes) {
		set[code] = true
	}
	return set
}

var traceLocation = regexp.MustCompile(`(?m)^loc=([A-Z]{2})$`)

// cloudflareTrace is the country Cloudflare places the address in, at a site behind it.
func cloudflareTrace(ctx context.Context, c *serviceClient, host string) (string, error) {
	page, err := c.get(ctx, "https://"+host+"/cdn-cgi/trace", false)
	if err != nil {
		return "", err
	}
	if region := page.find(traceLocation); region != "" && region != "XX" && region != "T1" {
		return region, nil
	}
	return "", E.New("no location in the trace (HTTP ", page.code, ")")
}

var serviceProbes = []serviceProbe{
	{"chatgpt", ServiceCategory_SERVICE_CATEGORY_AI,
		"Asks OpenAI's API (api.openai.com/compliance/cookie_requirements) whether the country is supported; it answers unsupported_country where ChatGPT is not offered. Reads the country Cloudflare places the address in from chatgpt.com/cdn-cgi/trace (loc=).",
		checkChatGPT},
	{"claude", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens claude.ai without following its redirect: where Claude is not offered it sends the visitor to anthropic.com/app-unavailable-in-region. Reads the country Cloudflare places the address in from claude.ai/cdn-cgi/trace (loc=).",
		checkClaude},
	{"gemini", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens gemini.google.com, which must answer without a CAPTCHA (/sorry/), looks up the country of the address the services see (ipquery.io), and finds it in Google's list of countries where the Gemini web app is offered. When the country Google's page is served for (,2,1,200,\"XXX\") is another, it says so, and when that one is not in the list the result is unknown: Google often places the exits of VPNs in their users' countries, and Gemini works through some of them and not through others.",
		checkGemini},
	{"grok", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens grok.com and reads the country xAI places the address in from the page (countryCode), and whether the page says Grok is not available there. A Cloudflare challenge means the site wants a browser to prove it is a person.",
		checkGrok},
	{"copilot", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens copilot.microsoft.com, which must answer, and reads the region Bing, whose services Copilot shares, places the address in (Region:\"XX\" on a Bing search).",
		checkCopilot},
	{"antigravity", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens antigravity.google, which must answer, looks up the country of the address the services see (ipquery.io), and finds it in Google's list of countries where Antigravity is offered. When Google serves gemini.google.com for a country not in the list, the result is unknown. Antigravity also goes by the country of the Google account, which no check can see.",
		checkAntigravity},
	{"notebooklm", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens notebooklm.google.com, which must answer without a CAPTCHA (/sorry/), looks up the country of the address the services see (ipquery.io), and finds it in Google's list of countries where NotebookLM is offered, those of the Gemini web app. When Google serves gemini.google.com for a country not in the list, the result is unknown. NotebookLM also goes by the country of the Google account, which no check can see.",
		checkNotebookLM},
	{"qwen", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens chat.qwen.ai, which must answer without turning the address away or saying Qwen is not available in the region. Qwen publishes no list of countries, so nothing else decides; the country shown is the address's (ipquery.io).",
		checkQwen},
	{"meta_ai", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens meta.ai, Meta AI with its Muse models, the site of the Meta AI app, which must answer without turning the address away or saying Meta AI is not available in the region; Meta offers it nowhere in the sanctioned countries, Russia and China (by the country of the address, ipquery.io).",
		checkMetaAI},
	{"perplexity", ServiceCategory_SERVICE_CATEGORY_AI,
		"Opens perplexity.ai, which must answer without turning the address away or saying Perplexity is not available in the region. When Cloudflare first asks the browser to prove it is a person, as it does for many addresses of datacenters, Perplexity's own API (/api/auth/session), which needs no account, must answer instead. No list of countries decides; the country shown is the one Cloudflare places the address in (/cdn-cgi/trace, loc=).",
		checkPerplexity},
	{"netflix", ServiceCategory_SERVICE_CATEGORY_STREAMING,
		"Opens a Netflix original (title 81280792), offered wherever Netflix is, and a licensed title (70143836), offered only where Netflix takes the address for a home. The region is in the path Netflix redirects to (/xx/title/). Only the original: originals only.",
		checkNetflix},
	{"youtube_premium", ServiceCategory_SERVICE_CATEGORY_STREAMING,
		"Opens youtube.com/premium and looks for a plan to buy (its price, the trial button): YouTube sells Premium only where it places the address (countryCode), and says \"Premium is not available in your country\" elsewhere. The page's \"ad-free\" text and its country are there everywhere, so they decide nothing alone.",
		checkYouTubePremium},
	{"youtube_music", ServiceCategory_SERVICE_CATEGORY_STREAMING,
		"Opens youtube.com/musicpremium and looks for a plan to buy (its price, the trial button), as for YouTube Premium: YouTube sells Music Premium only where it places the address (countryCode), and says \"Premium is not available in your country\" elsewhere.",
		checkYouTubeMusic},
	{"spotify", ServiceCategory_SERVICE_CATEGORY_STREAMING,
		"Opens spotify.com/premium/ without following its redirect, and reads the country it sends the visitor to (/xx/premium/).",
		checkSpotify},
	{"prime_video", ServiceCategory_SERVICE_CATEGORY_STREAMING,
		"Opens primevideo.com and reads the territory of the page (currentTerritory), and whether it says the service is restricted there (isServiceRestricted).",
		checkPrimeVideo},
	{"tiktok", ServiceCategory_SERVICE_CATEGORY_SOCIAL,
		"Opens tiktok.com and reads the region of the page (\"region\"). When the page tells none, as the short page TikTok first serves some addresses does, the country of the address (ipquery.io) decides: TikTok is not offered in China, Hong Kong and India.",
		checkTikTok},
	{"discord", ServiceCategory_SERVICE_CATEGORY_SOCIAL,
		"Asks Discord's API where its apps connect (discord.com/api/v10/gateway), which needs no account and must answer with the gateway's address. Discord publishes no list of countries, so nothing else decides; the country shown is the address's (ipquery.io). Voice and video calls go over UDP, which this does not check.",
		checkDiscord},
	{"telegram", ServiceCategory_SERVICE_CATEGORY_SOCIAL,
		"Sends one of Telegram's servers (149.154.167.50), at the address its apps connect to, the first message of every connection (req_pq_multi), which needs no account and which only a Telegram server answers (resPQ with the number sent), and opens t.me, which leads to telegram.org. Both: available; one of them: partly. The country shown is the address's (ipquery.io). Voice and video calls go over UDP, which this does not check.",
		checkTelegram},
	{"linkedin", ServiceCategory_SERVICE_CATEGORY_SOCIAL,
		"Opens www.linkedin.com, which must answer with LinkedIn's own page. LinkedIn turns away addresses it distrusts with a code of its own, HTTP 999. No list of countries decides; the country shown is the address's (ipquery.io). LinkedIn may still ask for a verification when signing in, which no check can see.",
		checkLinkedIn},
	{"google_search", ServiceCategory_SERVICE_CATEGORY_IP_REPUTATION,
		"Searches Google without following its redirect: Google sends an address it takes for a bot to a CAPTCHA (/sorry/) or answers 429.",
		checkGoogleSearch},
	{"wikipedia_editing", ServiceCategory_SERVICE_CATEGORY_IP_REPUTATION,
		"Opens the edit page of Wikipedia's sandbox, which says when edits from the address are blocked (blockedtext), as Wikipedia blocks open proxies and hosting networks.",
		checkWikipediaEditing},
	{"steam", ServiceCategory_SERVICE_CATEGORY_IP_REPUTATION,
		"Opens the Steam store and reads the country it prices for (g_strCountryCode).",
		checkSteam},
	{"playstation", ServiceCategory_SERVICE_CATEGORY_IP_REPUTATION,
		"Opens playstation.com without following its redirect: Sony's CDN turns away addresses it distrusts (HTTP 403, Access Denied), and sends the others to the site of their country (/xx-yy/). PlayStation Network is not offered in Russia, Belarus and the sanctioned countries.",
		checkPlayStation},
	{"aws", ServiceCategory_SERVICE_CATEGORY_IP_REPUTATION,
		"Opens aws.amazon.com, and the AWS console (console.aws.amazon.com), which sends a visitor with no account to its sign-in page (signin.aws.amazon.com). Both: available; one of them: partly. The country shown is the address's (ipquery.io). AWS also goes by the country and the payment card of the account, which no check can see.",
		checkAWS},
	{"ip_type", ServiceCategory_SERVICE_CATEGORY_IP_REPUTATION,
		"Asks ipquery.io (api.ipquery.io) where the address the services see is, and whether it belongs to a datacenter, a VPN, a proxy or Tor, which is what makes sites turn it away, with its risk score and network. Cloudflare tells the country when ipquery.io does not answer.",
		checkIPType},
}

// checkChatGPT asks OpenAI's API whether the country is supported, and Cloudflare in front of
// chatgpt.com where the address is.
func checkChatGPT(ctx context.Context, c *serviceClient) serviceVerdict {
	region, traceErr := cloudflareTrace(ctx, c, "chatgpt.com")
	page, err := c.get(ctx, "https://api.openai.com/compliance/cookie_requirements", false, "Authorization", "Bearer null")
	return chatGPTVerdict(region, traceErr, page, err)
}

func chatGPTVerdict(region string, traceErr error, page *servicePage, err error) serviceVerdict {
	switch {
	case err == nil && page.has("unsupported_country"):
		return blocked(region, "unsupported country")
	case traceErr == nil:
		return byRegion(region)
	case err != nil:
		return failed(err)
	case page.code == http.StatusOK:
		return available("")
	}
	return unexpected(page)
}

var claudeUnavailable = regexp.MustCompile(`unavailable-in-region|app-unavailable`)

// checkClaude reads where claude.ai sends the visitor, and the region Cloudflare places it in.
func checkClaude(ctx context.Context, c *serviceClient) serviceVerdict {
	region, traceErr := cloudflareTrace(ctx, c, "claude.ai")
	page, err := c.get(ctx, "https://claude.ai/", false)
	return claudeVerdict(region, traceErr, page, err)
}

func claudeVerdict(region string, traceErr error, page *servicePage, err error) serviceVerdict {
	if err == nil && page.matches(claudeUnavailable, page.location) {
		return blocked(region, "unavailable in this region")
	}
	if traceErr == nil {
		return byRegion(region)
	}
	if err != nil {
		return failed(err)
	}
	return unexpected(page)
}

// googleSorry is Google's CAPTCHA page, for addresses it takes for a bot.
func googleSorry(page *servicePage) bool {
	switch {
	case strings.Contains(page.location, "/sorry/"):
		page.keep(page.location)
	case page.final != nil && strings.HasPrefix(page.final.Path, "/sorry/"):
		page.keep(page.final.String())
	case page.code == http.StatusTooManyRequests:
		page.keep("HTTP 429")
	default:
		return false
	}
	return true
}

// geminiPage is where Google's apps tell the country they are served for.
var geminiPage = "https://gemini.google.com/"

// googleRegionPattern is the country, ISO 3166 alpha-3, Google's apps are served for.
var googleRegionPattern = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)

// googleRegion is the country Google places the address in, alpha-2, or "".
func googleRegion(page *servicePage) string {
	if found, err := language.ParseRegion(page.find(googleRegionPattern)); err == nil {
		return found.String()
	}
	return ""
}

// googlePage is Gemini's page, fetched once a run: Gemini and Antigravity both read the country
// Google places the address in from it. Each check gets its own copy of the request's step.
func (c *serviceClient) googlePage(ctx context.Context) (*servicePage, error) {
	run := c.run
	if run == nil {
		run = &serviceRun{}
	}
	run.googleOnce.Do(func() {
		fetch := &serviceClient{transport: c.transport, jar: c.jar}
		run.google, run.googleErr = fetch.get(ctx, geminiPage, true, "Cookie", "SOCS=CAI")
		run.googleStep = fetch.takeSteps()[0]
	})
	// what the verdict rests on is kept in each check's own copy
	step := proto.Clone(run.googleStep).(*ServiceCheckStep)
	c.addStep(step)
	if run.googleErr != nil {
		return nil, run.googleErr
	}
	page := *run.google
	page.step = step
	return &page, nil
}

// checkGemini opens Gemini, and goes by the country of the address the services see and Google's
// list of where Gemini is offered. The country Google's own page is served for cannot decide alone:
// Google often places the exits of VPNs in the countries their users come from, and Gemini works
// through some of them (a French exit taken for Iran) and not through others (hiddify-core#279, a
// German one taken for Russia).
func checkGemini(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.googlePage(ctx)
	if err != nil {
		return failed(err)
	}
	address, err := c.exitAddress(ctx)
	return geminiVerdict(page, address, err)
}

func geminiVerdict(page *servicePage, address *ServiceCheckAddress, err error) serviceVerdict {
	if googleSorry(page) {
		return blocked("", "Google asks for a CAPTCHA")
	}
	if verdict, ok := refused(page); ok {
		return verdict
	}
	if page.code != http.StatusOK {
		return unexpected(page)
	}
	return byAddress(page, address, err, geminiCountries)
}

// byAddress is available where the service lists the country of address, blocked elsewhere, with
// the country Google's page is served for when it is another. When the service does not list that
// one, the two contradict each other and nothing seen here tells which the service goes by: unknown.
func byAddress(google *servicePage, address *ServiceCheckAddress, err error, offered map[string]bool) serviceVerdict {
	if address == nil || address.CountryCode == "" {
		if err == nil {
			err = E.New("the address's country is not known")
		}
		return failed(err)
	}
	verdict := byList(address.CountryCode, offered)
	if verdict.status == ServiceStatus_SERVICE_STATUS_AVAILABLE {
		if region := googleRegion(google); region != "" && region != address.CountryCode {
			verdict.detail = "Google places the address in " + region
			if !offered[region] {
				verdict.status = ServiceStatus_SERVICE_STATUS_UNKNOWN
			}
		}
	}
	return verdict
}

// checkAntigravity opens Antigravity's site, and goes by the country of the address the services
// see and Google's list of where Antigravity is offered.
func checkAntigravity(ctx context.Context, c *serviceClient) serviceVerdict {
	site, err := c.get(ctx, "https://antigravity.google/", true)
	if err != nil {
		return failed(err)
	}
	google, googleErr := c.googlePage(ctx)
	address, err := c.exitAddress(ctx)
	return antigravityVerdict(site, google, googleErr, address, err)
}

func antigravityVerdict(site, google *servicePage, googleErr error, address *ServiceCheckAddress, err error) serviceVerdict {
	return googleAppVerdict(site, google, googleErr, address, err, antigravityCountries)
}

// googleAppVerdict is the verdict of a Google app whose site must answer, by the country of the
// address and Google's list of where the app is offered.
func googleAppVerdict(site, google *servicePage, googleErr error, address *ServiceCheckAddress, err error, offered map[string]bool) serviceVerdict {
	if verdict, ok := refused(site); ok {
		return verdict
	}
	if site.code != http.StatusOK {
		return unexpected(site)
	}
	if googleErr != nil {
		// the address's country decides alone
		google = &servicePage{}
	}
	return byAddress(google, address, err, offered)
}

// checkNotebookLM opens NotebookLM, and goes by the country of the address the services see and
// Google's list of where NotebookLM is offered.
func checkNotebookLM(ctx context.Context, c *serviceClient) serviceVerdict {
	site, err := c.get(ctx, "https://notebooklm.google.com/", true)
	if err != nil {
		return failed(err)
	}
	google, googleErr := c.googlePage(ctx)
	address, err := c.exitAddress(ctx)
	return notebookLMVerdict(site, google, googleErr, address, err)
}

func notebookLMVerdict(site, google *servicePage, googleErr error, address *ServiceCheckAddress, err error) serviceVerdict {
	if googleSorry(site) {
		return blocked("", "Google asks for a CAPTCHA")
	}
	return googleAppVerdict(site, google, googleErr, address, err, notebooklmCountries)
}

// serviceUnavailable is a page saying the service is not offered where the address is.
var serviceUnavailable = regexp.MustCompile(`(?i)(?:not|isn't|is not) (?:yet |currently )?(?:available|supported|offered) in your (?:country|region|location)`)

// checkQwen opens Qwen's chat, which must answer. Qwen lists no countries, so the country shown is
// the address's.
func checkQwen(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://chat.qwen.ai/", true)
	if err != nil {
		return failed(err)
	}
	address, _ := c.exitAddress(ctx)
	return qwenVerdict(page, address)
}

func qwenVerdict(page *servicePage, address *ServiceCheckAddress) serviceVerdict {
	region := ""
	if address != nil {
		region = address.CountryCode
	}
	if verdict, ok := refused(page); ok {
		verdict.region = strings.ToUpper(region)
		return verdict
	}
	switch {
	case page.matches(serviceUnavailable, page.body):
		return blocked(region, "not offered in this region")
	case page.code == http.StatusOK:
		return available(region)
	}
	return unexpected(page)
}

// perplexitySite is Perplexity's site, which its API is on too.
const perplexitySite = "https://www.perplexity.ai/"

// checkPerplexity opens Perplexity's site. Cloudflare challenges the browser there for many
// addresses of datacenters, which tells nothing of Perplexity itself: the check then asks the API
// that tells the site who is signed in, which Cloudflare does not challenge and which answers {}
// without an account.
func checkPerplexity(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, perplexitySite, true)
	if err != nil {
		return failed(err)
	}
	var session *servicePage
	if challenged(page) {
		// without an answer the challenge is all that is known; the request's step tells the error
		session, _ = c.get(ctx, perplexitySite+"api/auth/session", false, "Accept", "application/json")
	}
	// the country is only shown, it decides nothing
	region, _ := cloudflareTrace(ctx, c, "www.perplexity.ai")
	return perplexityVerdict(page, session, region)
}

// perplexityVerdict goes by the site's page, or, where Cloudflare challenged it, by session, the
// API's answer, which is nil when there is none.
func perplexityVerdict(page, session *servicePage, region string) serviceVerdict {
	verdict, ok := refused(page)
	if challenged(page) && session != nil {
		if session.code == http.StatusOK && json.Valid([]byte(session.body)) {
			session.keep(session.body)
			// Perplexity serves the address; the detail still tells that a browser meets the challenge
			verdict.status = ServiceStatus_SERVICE_STATUS_AVAILABLE
		} else if refusal, refusedToo := refused(session); refusedToo {
			verdict = refusal
		}
	}
	switch {
	case ok:
		verdict.region = region
		return verdict
	case page.matches(serviceUnavailable, page.body):
		return blocked(region, "not offered in this region")
	case page.code == http.StatusOK:
		return available(region)
	}
	return unexpected(page)
}

// linkedInRefusal is the code LinkedIn turns away with, one of its own and in no standard.
const linkedInRefusal = 999

// linkedInHost is LinkedIn's site, in any country (nl.linkedin.com).
var linkedInHost = regexp.MustCompile(`(?i)^(?:[a-z0-9-]+\.)*linkedin\.com$`)

// linkedInTitle is the title of LinkedIn's own pages, in any language; a browser check or a
// filter's page, which answer with HTTP 200 too, have another.
var linkedInTitle = regexp.MustCompile(`(?i)<title[^>]*>[^<]*LinkedIn[^<]*</title>`)

// checkLinkedIn opens LinkedIn's site, which must answer. It asks www.linkedin.com:
// linkedin.com answers with a CAPTCHA where www opens. The country, the address's, is only shown.
func checkLinkedIn(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.linkedin.com/", true)
	if err != nil {
		return failed(err)
	}
	address, _ := c.exitAddress(ctx)
	return linkedInVerdict(page, address)
}

func linkedInVerdict(page *servicePage, address *ServiceCheckAddress) serviceVerdict {
	verdict, ok := refused(page)
	switch {
	case ok:
	case page.code == linkedInRefusal:
		verdict = blocked("", fmt.Sprintf("refused (HTTP %d)", page.code))
	case page.code == http.StatusOK && linkedInHost.MatchString(page.final.Hostname()) && page.matches(linkedInTitle, page.body):
		verdict = available("")
	default:
		verdict = unexpected(page)
	}
	if address != nil {
		verdict.region = strings.ToUpper(address.CountryCode)
	}
	return verdict
}

var (
	grokRegion      = regexp.MustCompile(`countryCode\\?"\s*:\s*\\?"([A-Z]{2})`)
	grokUnavailable = regexp.MustCompile(`(?i)(?:not|isn't|is not) (?:yet |currently )?available in your (?:country|region|location)`)
)

// checkGrok reads the country grok.com is served for, and whether it says Grok is not offered.
func checkGrok(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://grok.com/", true)
	if err != nil {
		return failed(err)
	}
	return grokVerdict(page)
}

func grokVerdict(page *servicePage) serviceVerdict {
	if verdict, ok := refused(page); ok {
		return verdict
	}
	region := page.find(grokRegion)
	switch {
	case page.matches(grokUnavailable, page.body):
		return blocked(region, "not offered in this region")
	case page.code == http.StatusOK && region != "":
		return byRegion(region)
	}
	return unexpected(page)
}

var bingRegion = regexp.MustCompile(`Region:"([A-Z]{2})"`)

// checkCopilot opens Copilot, and reads the region Bing, whose services it shares, puts the address
// in.
func checkCopilot(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://copilot.microsoft.com/", true)
	if err != nil {
		return failed(err)
	}
	region := ""
	if bing, err := c.get(ctx, "https://www.bing.com/search?q=hiddify", true); err == nil {
		region = bing.find(bingRegion)
	}
	return copilotVerdict(page, region)
}

func copilotVerdict(page *servicePage, region string) serviceVerdict {
	if verdict, ok := refused(page); ok {
		verdict.region = region
		return verdict
	}
	if page.code != http.StatusOK {
		return unexpected(page)
	}
	return byRegion(region)
}

var (
	netflixPathRegion    = regexp.MustCompile(`^/([a-z]{2})(?:-[a-z]{2})?/title/`)
	netflixRequestRegion = regexp.MustCompile(`"requestCountry":\{"id":"([A-Z]{2})"`)
)

// checkNetflix opens a Netflix original, offered wherever Netflix is, and a licensed title,
// offered only where Netflix takes the address for a home: the region is in the path it redirects
// to.
func checkNetflix(ctx context.Context, c *serviceClient) serviceVerdict {
	// both titles are asked at once: each has the whole time of the check, so a slow proxy that
	// takes most of it for the first page does not fail the second
	var licensed *servicePage
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		licensed, _ = c.get(ctx, "https://www.netflix.com/title/70143836", true)
	}()
	original, err := c.get(ctx, "https://www.netflix.com/title/81280792", true)
	<-done
	if err != nil {
		return failed(err)
	}
	return netflixVerdict(original, licensed)
}

func netflixRegion(page *servicePage) string {
	if page.final != nil {
		if region := page.findIn(netflixPathRegion, page.final.Path); region != "" {
			return region
		}
	}
	if region := page.find(netflixRequestRegion); region != "" {
		return region
	}
	if page.code == http.StatusOK && page.final != nil && strings.HasPrefix(page.final.Path, "/title/") {
		page.keep(page.final.Path)
		return "US"
	}
	return ""
}

func netflixVerdict(original, licensed *servicePage) serviceVerdict {
	region := netflixRegion(original)
	switch {
	case original.code == http.StatusForbidden:
		return blocked(region, "Netflix refuses the address")
	case original.code == http.StatusNotFound:
		return blocked(region, "not available")
	case original.code != http.StatusOK:
		return unexpected(original)
	case licensed == nil:
		// the original is served; the licensed title did not answer, so nothing is known of it
		return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_PARTIAL, region: strings.ToUpper(region), detail: "licensed title did not answer"}
	case licensed.code == http.StatusOK:
		return available(region)
	}
	return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_PARTIAL, region: strings.ToUpper(region), detail: "originals only"}
}

var (
	youtubeCountry = regexp.MustCompile(`"countryCode":"([A-Z]{2})"`)
	youtubeGL      = regexp.MustCompile(`"INNERTUBE_CONTEXT_GL":"([A-Z]{2})"`)
	// a plan's price, "€7.99/month", with the joiners YouTube puts around the slash
	youtubePrice = regexp.MustCompile(`"text":"([^"]{0,16}?\d[^"]{0,16}?/[\x{2060}\x{200b}]?month)"`)
	// the button that starts a trial or a purchase: only where Premium is sold
	youtubeOffer       = regexp.MustCompile(`"accessibilityId":"id\.ypc\.offer\.button"`)
	youtubeUnavailable = regexp.MustCompile(`(?i)Premium (?:is not|isn't|isn\\u0026#39;t) available in your (?:country|region)`)
)

// checkYouTubePremium reads the Premium page, which says when Premium is not offered.
func checkYouTubePremium(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.youtube.com/premium", true, "Cookie", "SOCS=CAI; CONSENT=YES+")
	if err != nil {
		return failed(err)
	}
	return youtubePremiumVerdict(page)
}

// youtubePremiumVerdict goes by whether the Premium page offers a plan to buy: its description
// says "ad-free" everywhere, and the country it is served for is there even where Premium is not
// sold. The country is YouTube's own placing of the address, which is what decides.
func youtubePremiumVerdict(page *servicePage) serviceVerdict {
	region := page.find(youtubeCountry)
	if region == "" {
		region = page.find(youtubeGL)
	}
	switch {
	case page.has("www.google.cn"):
		return blocked("CN", "not available")
	case googleSorry(page):
		return blocked(region, "Google asks for a CAPTCHA")
	case page.matches(youtubeUnavailable, page.body):
		return blocked(region, "not available")
	}
	if verdict, ok := refused(page); ok {
		return verdict
	}
	if page.code != http.StatusOK {
		return unexpected(page)
	}
	price := strings.NewReplacer("\u2060", "", "\u200b", "").Replace(page.find(youtubePrice))
	if offer := page.matches(youtubeOffer, page.body); offer || price != "" {
		verdict := available(region)
		if price != "" {
			verdict.detail = "offered from " + price
		}
		return verdict
	}
	return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_UNKNOWN, region: strings.ToUpper(region), detail: "the Premium page offers no plan and gives no reason"}
}

// metaAISite is Meta AI's site; tests point it elsewhere.
var metaAISite = "https://www.meta.ai/"

// metaChallenge is the path Meta's browser check posts to before it reloads the page. Meta serves
// this check, with HTTP 403, to addresses it does not trust yet, such as a hosting provider's.
var metaChallenge = regexp.MustCompile(`fetch\(\s*'(/__rd_verify_[^'\s]+)'`)

// checkMetaAI opens Meta AI's site, which must answer; where the page says nothing, the country of
// the address decides. When Meta answers with its browser check, the check does what the page's
// script does: it posts to the check's path, which sets a cookie, and opens the site again.
func checkMetaAI(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, metaAISite, true)
	if err != nil {
		return failed(err)
	}
	if verify := page.find(metaChallenge); page.code == http.StatusForbidden && verify != "" {
		next, err := page.final.Parse(verify)
		if err != nil {
			return failed(err)
		}
		if err = c.post(ctx, next.String()); err != nil {
			return failed(err)
		}
		if page, err = c.get(ctx, metaAISite, true); err != nil {
			return failed(err)
		}
	}
	address, addressErr := c.exitAddress(ctx)
	return metaAIVerdict(page, address, addressErr)
}

func metaAIVerdict(page *servicePage, address *ServiceCheckAddress, err error) serviceVerdict {
	region := ""
	if address != nil {
		region = address.CountryCode
	}
	if page.code == http.StatusForbidden && page.find(metaChallenge) != "" {
		// still the browser check after it was passed once: Meta did not say whether it serves here
		return serviceVerdict{status: ServiceStatus_SERVICE_STATUS_UNKNOWN, region: strings.ToUpper(region), detail: "Meta asks the browser to prove it is a person"}
	}
	if verdict, ok := refused(page); ok {
		verdict.region = strings.ToUpper(region)
		return verdict
	}
	switch {
	case page.matches(serviceUnavailable, page.body):
		return blocked(region, "not offered in this region")
	case page.code != http.StatusOK:
		return unexpected(page)
	case region == "":
		if err == nil {
			err = E.New("the address's country is not known")
		}
		return failed(err)
	}
	return byRegion(region)
}

// checkYouTubeMusic reads the Music Premium page, which offers a plan where it is sold and says
// when it is not, as the Premium page does.
func checkYouTubeMusic(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.youtube.com/musicpremium", true, "Cookie", "SOCS=CAI; CONSENT=YES+")
	if err != nil {
		return failed(err)
	}
	return youtubePremiumVerdict(page)
}

var spotifyRegion = regexp.MustCompile(`^/([a-z]{2})(?:-[a-z]{2})?/premium`)

// checkSpotify reads the country Spotify's site redirects to.
func checkSpotify(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.spotify.com/premium/", false)
	if err != nil {
		return failed(err)
	}
	return spotifyVerdict(page)
}

func spotifyVerdict(page *servicePage) serviceVerdict {
	if verdict, ok := refused(page); ok {
		return verdict
	}
	if location, err := url.Parse(page.location); err == nil && page.location != "" {
		if region := page.findIn(spotifyRegion, location.Path); region != "" {
			return byRegion(region)
		}
	}
	return unexpected(page)
}

var primeVideoTerritory = regexp.MustCompile(`"currentTerritory":"([A-Z]{2})"`)

// checkPrimeVideo reads the territory Prime Video's page is for.
func checkPrimeVideo(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.primevideo.com/", true)
	if err != nil {
		return failed(err)
	}
	return primeVideoVerdict(page)
}

func primeVideoVerdict(page *servicePage) serviceVerdict {
	switch region := page.find(primeVideoTerritory); {
	case page.has(`"isServiceRestricted":true`) || page.has(`isServiceRestricted\":true`):
		return blocked(region, "not available")
	case region != "":
		return available(region)
	}
	if verdict, ok := refused(page); ok {
		return verdict
	}
	return unexpected(page)
}

var tiktokRegion = regexp.MustCompile(`"region":"([A-Z]{2})"`)

// tiktokAbsent are the countries TikTok is not offered in: China has Douyin instead, TikTok left
// Hong Kong, and India bans it.
var tiktokAbsent = countries("CN HK IN")

// regionOfAddress is the detail of a verdict that goes by the country of the address, as the page
// told none.
const regionOfAddress = "the page tells no region: the country of the address"

// checkTikTok reads the region TikTok's page is for, or, when the page tells none, the country of
// the address.
func checkTikTok(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.tiktok.com/", true)
	if err != nil {
		return failed(err)
	}
	var address *ServiceCheckAddress
	if page.code == http.StatusOK && !tiktokRegion.MatchString(page.body) {
		address, _ = c.exitAddress(ctx)
	}
	return tiktokVerdict(page, address)
}

// tiktokVerdict goes by the region of TikTok's page. Some addresses first get a short page that
// tells none, which a browser passes by running its script: there the country of the address
// decides.
func tiktokVerdict(page *servicePage, address *ServiceCheckAddress) serviceVerdict {
	if verdict, ok := refused(page); ok {
		return verdict
	}
	if region := page.find(tiktokRegion); region != "" {
		return available(region)
	}
	if page.code == http.StatusOK && address != nil && address.CountryCode != "" {
		page.find(pageTitle)
		verdict := byAbsence(address.CountryCode, tiktokAbsent)
		if verdict.status == ServiceStatus_SERVICE_STATUS_AVAILABLE {
			verdict.detail = regionOfAddress
		}
		return verdict
	}
	return unexpected(page)
}

// discordGateway is where Discord's API tells its apps where to connect.
const discordGateway = "https://discord.com/api/v10/gateway"

// checkDiscord asks Discord's API, which answers without an account. The country shown is the
// address's: discord.com refuses /cdn-cgi/trace.
func checkDiscord(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, discordGateway, false, "Accept", "application/json")
	if err != nil {
		return failed(err)
	}
	address, _ := c.exitAddress(ctx)
	return discordVerdict(page, address)
}

func discordVerdict(page *servicePage, address *ServiceCheckAddress) serviceVerdict {
	verdict, ok := refused(page)
	switch {
	case ok:
	case page.code == http.StatusOK && page.has(`"url":"wss://`):
		verdict = available("")
	default:
		verdict = unexpected(page)
	}
	if address != nil {
		verdict.region = strings.ToUpper(address.CountryCode)
	}
	return verdict
}

// where Telegram is asked; tests point them elsewhere.
var (
	// telegramServer is a production server of Telegram's datacenter 2, which its apps have built in.
	// They connect to addresses like it, not to telegram.org, so a site that opens does not prove that
	// they connect. The servers take their messages over plain HTTP too, on the same port: the message
	// sent here is public, and holds nothing of the user.
	// https://core.telegram.org/mtproto/transports#http
	telegramServer = "http://149.154.167.50:443/api"
	// telegramSite sends the visitor to telegram.org
	telegramSite = "https://t.me/"
)

// the message that begins the exchange of keys with a Telegram server, and its answer:
// https://core.telegram.org/mtproto/auth_key
const (
	telegramReqPQ = 0xbe7e8ef1 // req_pq_multi nonce:int128 = ResPQ
	telegramResPQ = 0x05162463 // resPQ nonce:int128 server_nonce:int128 ...
)

// telegramNonce is the random number a message carries and its answer returns.
type telegramNonce [16]byte

// telegramHello is req_pq_multi in an unencrypted message: no key (8 bytes), the message's id, which
// is the time (8), the length of what follows (4), then the constructor and the nonce.
func telegramHello(nonce telegramNonce, now time.Time) []byte {
	message := binary.LittleEndian.AppendUint64(nil, 0)
	message = binary.LittleEndian.AppendUint64(message, uint64(now.Unix())<<32)
	message = binary.LittleEndian.AppendUint32(message, uint32(4+len(nonce)))
	message = binary.LittleEndian.AppendUint32(message, telegramReqPQ)
	return append(message, nonce[:]...)
}

// telegramAnswers is whether page is a Telegram server's answer to the message with nonce.
func telegramAnswers(page *servicePage, nonce telegramNonce) bool {
	const head = 8 + 8 + 4
	body := page.body
	if page.code != http.StatusOK || len(body) < head+4+len(nonce) ||
		binary.LittleEndian.Uint32([]byte(body[head:head+4])) != telegramResPQ ||
		body[head+4:head+4+len(nonce)] != string(nonce[:]) {
		return false
	}
	// the answer is binary: its name is what the report shows
	page.keep("resPQ")
	return true
}

// checkTelegram asks a Telegram server, opens Telegram's site and looks up the address at once: each
// has the whole time of the check. A network that drops the packets of one of them takes all of it,
// and the address, which the checks of a run share, must not be looked up with no time left.
func checkTelegram(ctx context.Context, c *serviceClient) serviceVerdict {
	var nonce telegramNonce
	_, _ = rand.Read(nonce[:])
	var (
		wait    sync.WaitGroup
		site    *servicePage
		siteErr error
		address *ServiceCheckAddress
	)
	wait.Go(func() { site, siteErr = c.get(ctx, telegramSite, true) })
	wait.Go(func() { address, _ = c.exitAddress(ctx) })
	server, serverErr := c.fetch(ctx, http.MethodPost, telegramServer, bytes.NewReader(telegramHello(nonce, time.Now())), false,
		"Content-Type", "application/octet-stream", "Accept", "*/*")
	wait.Wait()
	return telegramVerdict(server, serverErr, nonce, site, siteErr, address)
}

func telegramVerdict(server *servicePage, serverErr error, nonce telegramNonce, site *servicePage, siteErr error, address *ServiceCheckAddress) (verdict serviceVerdict) {
	connects := serverErr == nil && telegramAnswers(server, nonce)
	opens := siteErr == nil && site.code == http.StatusOK && site.has("<title>Telegram")
	switch {
	case connects && opens:
		verdict = available("")
	case connects:
		verdict = serviceVerdict{status: ServiceStatus_SERVICE_STATUS_PARTIAL, detail: "the apps connect, but t.me does not open"}
	case opens:
		verdict = serviceVerdict{status: ServiceStatus_SERVICE_STATUS_PARTIAL, detail: "t.me opens, but Telegram's server does not answer the apps"}
	case serverErr == nil:
		verdict = unexpected(server)
	case siteErr == nil:
		refusal, ok := refused(site)
		if !ok {
			refusal = unexpected(site)
		}
		verdict = refusal
	default:
		return failed(serverErr)
	}
	if address != nil {
		verdict.region = strings.ToUpper(address.CountryCode)
	}
	return verdict
}

// checkGoogleSearch searches, as Google sends an address it takes for a bot to a CAPTCHA.
func checkGoogleSearch(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.google.com/search?q=hiddify", false, "Cookie", "SOCS=CAI")
	if err != nil {
		return failed(err)
	}
	return googleSearchVerdict(page)
}

func googleSearchVerdict(page *servicePage) serviceVerdict {
	switch {
	case googleSorry(page):
		return blocked("", "Google asks for a CAPTCHA")
	case page.code == http.StatusOK:
		return available("")
	}
	return unexpected(page)
}

// checkWikipediaEditing opens an edit page, which says when edits from the address are blocked,
// as Wikipedia blocks open proxies and hosting networks.
func checkWikipediaEditing(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://en.wikipedia.org/w/index.php?title=Wikipedia:Sandbox&action=edit", true)
	if err != nil {
		return failed(err)
	}
	return wikipediaVerdict(page)
}

func wikipediaVerdict(page *servicePage) serviceVerdict {
	switch {
	case page.has("blockedtext"):
		return blocked("", "editing blocked")
	case page.has(`id="wpTextbox1"`):
		return available("")
	}
	if verdict, ok := refused(page); ok {
		return verdict
	}
	return unexpected(page)
}

var (
	steamCountry     = regexp.MustCompile(`g_strCountryCode\s*=\s*"([A-Z]{2})"`)
	steamCountryJSON = regexp.MustCompile(`"countrycode":"([A-Z]{2})"`)
)

// checkSteam reads the country Steam's store prices for.
func checkSteam(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://store.steampowered.com/", true)
	if err != nil {
		return failed(err)
	}
	return steamVerdict(page)
}

func steamVerdict(page *servicePage) serviceVerdict {
	if verdict, ok := refused(page); ok {
		return verdict
	}
	region := page.find(steamCountry)
	if region == "" {
		region = page.find(steamCountryJSON)
	}
	if page.code == http.StatusOK && region != "" {
		return available(region)
	}
	return unexpected(page)
}

// playstationLocale is the country of a locale path, with or without a script (/zh-hant-hk/).
var playstationLocale = regexp.MustCompile(`^/[a-z]{2}(?:-[a-z]{4})?-([a-z]{2})(?:/|$)`)

// playstationAbsent are the countries PlayStation Network is not offered in: Sony stopped it in
// Russia and Belarus, and the sanctioned countries never had it.
var playstationAbsent = countries("RU BY IR KP CU SY")

// checkPlayStation reads whether Sony's CDN turns the address away, and the country site it sends
// the visitor to.
func checkPlayStation(ctx context.Context, c *serviceClient) serviceVerdict {
	page, err := c.get(ctx, "https://www.playstation.com/", false)
	if err != nil {
		return failed(err)
	}
	return playstationVerdict(page)
}

func playstationVerdict(page *servicePage) serviceVerdict {
	if verdict, ok := refused(page); ok {
		page.find(pageTitle)
		return verdict
	}
	if location, err := url.Parse(page.location); err == nil && page.location != "" {
		if region := page.findIn(playstationLocale, location.Path); region != "" {
			return byAbsence(region, playstationAbsent)
		}
	}
	return unexpected(page)
}

const (
	ipquerySource    = "ipquery.io"
	cloudflareSource = "cloudflare.com"
)

// where the address the services see is looked up, and where Cloudflare tells its country
var (
	ipqueryURL      = "https://api.ipquery.io/?format=json"
	addressTraceURL = "https://www.cloudflare.com/cdn-cgi/trace"
)

// where AWS is asked; tests point them elsewhere.
var (
	awsSite = "https://aws.amazon.com/"
	// awsConsole answers a visitor first with a page whose script adds hashArgs, the part of the
	// address after #, and loads it again; asked with it (an empty one, "#"), it sends a visitor who
	// is not signed in on to the sign-in page.
	awsConsole = "https://console.aws.amazon.com/console/home?hashArgs=%23"
)

// awsTitle is the title of AWS's own pages; an error page of its CDN or a filter's page has another.
var awsTitle = regexp.MustCompile(`(?i)<title[^>]*>[^<]*(?:Amazon Web Services|\bAWS\b)[^<]*</title>`)

// awsSignIn is the host of the console's sign-in page, in any AWS region (us-east-2.signin.…).
var awsSignIn = regexp.MustCompile(`(?i)^(?:[a-z0-9-]+\.)?signin\.aws\.amazon\.com$`)

// checkAWS opens AWS's site and its console, and looks up the address at once: each has the whole
// time of the check, as in checkTelegram.
func checkAWS(ctx context.Context, c *serviceClient) serviceVerdict {
	var (
		wait       sync.WaitGroup
		console    *servicePage
		consoleErr error
		address    *ServiceCheckAddress
	)
	wait.Go(func() { console, consoleErr = c.get(ctx, awsConsole, true) })
	wait.Go(func() { address, _ = c.exitAddress(ctx) })
	site, siteErr := c.get(ctx, awsSite, true)
	wait.Wait()
	return awsVerdict(site, siteErr, console, consoleErr, address)
}

func awsVerdict(site *servicePage, siteErr error, console *servicePage, consoleErr error, address *ServiceCheckAddress) (verdict serviceVerdict) {
	opens := siteErr == nil && site.code == http.StatusOK && site.matches(awsTitle, site.body)
	// the sign-in page sends a request it does not take to aws.amazon.com, whose title is AWS's too:
	// the host tells them apart
	signsIn := consoleErr == nil && console.code == http.StatusOK && awsSignIn.MatchString(console.final.Hostname()) &&
		console.matches(awsTitle, console.body)
	switch {
	case opens && signsIn:
		verdict = available("")
	case opens:
		verdict = serviceVerdict{status: ServiceStatus_SERVICE_STATUS_PARTIAL, detail: "aws.amazon.com opens, but the console's sign-in page does not"}
	case signsIn:
		verdict = serviceVerdict{status: ServiceStatus_SERVICE_STATUS_PARTIAL, detail: "the console's sign-in page opens, but aws.amazon.com does not"}
	case siteErr != nil && consoleErr != nil:
		return failed(siteErr)
	default:
		verdict = awsRefusal(site, siteErr, console, consoleErr)
	}
	if address != nil {
		verdict.region = strings.ToUpper(address.CountryCode)
	}
	return verdict
}

// awsRefusal is the verdict when neither page opened and at least one answered: a refusal by either
// tells more than an answer the check cannot read.
func awsRefusal(site *servicePage, siteErr error, console *servicePage, consoleErr error) serviceVerdict {
	var answered *servicePage
	if consoleErr == nil {
		if verdict, ok := refused(console); ok {
			return verdict
		}
		answered = console
	}
	if siteErr == nil {
		if verdict, ok := refused(site); ok {
			return verdict
		}
		answered = site
	}
	return unexpected(answered)
}

// exitAddress is the address the services see, looked up once a run: ipquery.io, or the country
// Cloudflare places it in when ipquery.io does not answer. Each check gets its own copy of the
// requests' steps.
func (c *serviceClient) exitAddress(ctx context.Context) (*ServiceCheckAddress, error) {
	run := c.run
	if run == nil {
		run = &serviceRun{}
	}
	run.exitOnce.Do(func() {
		fetch := &serviceClient{transport: c.transport, jar: c.jar}
		run.exit, run.exitErr = lookUpAddress(ctx, fetch)
		run.exitSteps = fetch.takeSteps()
	})
	for _, step := range run.exitSteps {
		c.addStep(proto.Clone(step).(*ServiceCheckStep))
	}
	if run.exit == nil {
		return nil, run.exitErr
	}
	// with the error of ipquery.io when only Cloudflare told
	return proto.Clone(run.exit).(*ServiceCheckAddress), run.exitErr
}

var traceIP = regexp.MustCompile(`(?m)^ip=(\S+)$`)

// lookUpAddress asks ipquery.io about the address the services see; if it does not answer, the
// address is what Cloudflare tells, with the error of ipquery.io.
func lookUpAddress(ctx context.Context, c *serviceClient) (*ServiceCheckAddress, error) {
	page, err := c.get(ctx, ipqueryURL, false, "Accept", "application/json")
	if err == nil {
		var address *ServiceCheckAddress
		if address, err = parseIPQuery(page); err == nil {
			return address, nil
		}
	}
	trace, traceErr := c.get(ctx, addressTraceURL, false)
	if traceErr != nil {
		return nil, err
	}
	address := &ServiceCheckAddress{Ip: trace.find(traceIP), CountryCode: trace.find(traceLocation), Source: cloudflareSource}
	if address.CountryCode == "" || address.CountryCode == "XX" || address.CountryCode == "T1" {
		return nil, err
	}
	return address, err
}

// parseIPQuery reads what ipquery.io knows of the address.
func parseIPQuery(page *servicePage) (*ServiceCheckAddress, error) {
	var answer struct {
		IP  string `json:"ip"`
		ISP struct {
			ASN string `json:"asn"`
			Org string `json:"org"`
			ISP string `json:"isp"`
		} `json:"isp"`
		Location struct {
			Country     string  `json:"country"`
			CountryCode string  `json:"country_code"`
			State       string  `json:"state"`
			City        string  `json:"city"`
			Timezone    string  `json:"timezone"`
			Latitude    float64 `json:"latitude"`
			Longitude   float64 `json:"longitude"`
		} `json:"location"`
		Risk struct {
			Mobile     bool `json:"is_mobile"`
			VPN        bool `json:"is_vpn"`
			Tor        bool `json:"is_tor"`
			Proxy      bool `json:"is_proxy"`
			Datacenter bool `json:"is_datacenter"`
			Score      int  `json:"risk_score"`
		} `json:"risk"`
	}
	if page.code != http.StatusOK {
		return nil, E.New("ipquery.io answered HTTP ", page.code)
	}
	if err := json.Unmarshal([]byte(page.body), &answer); err != nil || answer.IP == "" {
		return nil, E.New("ipquery.io answered something else than its JSON")
	}
	page.keep(`"ip":"` + answer.IP + `"`)
	return &ServiceCheckAddress{
		Ip:          answer.IP,
		CountryCode: strings.ToUpper(answer.Location.CountryCode),
		Country:     answer.Location.Country,
		Region:      answer.Location.State,
		City:        answer.Location.City,
		Asn:         answer.ISP.ASN,
		Org:         answer.ISP.Org,
		Isp:         answer.ISP.ISP,
		Timezone:    answer.Location.Timezone,
		Latitude:    answer.Location.Latitude,
		Longitude:   answer.Location.Longitude,
		Datacenter:  answer.Risk.Datacenter,
		Vpn:         answer.Risk.VPN,
		Proxy:       answer.Risk.Proxy,
		Tor:         answer.Risk.Tor,
		Mobile:      answer.Risk.Mobile,
		RiskScore:   int32(answer.Risk.Score),
		Source:      ipquerySource,
	}, nil
}

// checkIPType looks the address up, whether it belongs to a datacenter, a VPN, a proxy or Tor,
// which is what makes sites turn it away.
func checkIPType(ctx context.Context, c *serviceClient) serviceVerdict {
	address, err := c.exitAddress(ctx)
	return ipTypeVerdict(address, err)
}

func ipTypeVerdict(address *ServiceCheckAddress, err error) serviceVerdict {
	if address == nil {
		return failed(err)
	}
	if address.Source != ipquerySource {
		// the country alone: nothing of the address's kind
		if err == nil {
			err = E.New("only the country is known")
		}
		verdict := failed(err)
		verdict.region, verdict.address = address.CountryCode, address
		return verdict
	}
	var kinds []string
	for _, kind := range []struct {
		is   bool
		name string
	}{
		{address.Datacenter, "datacenter"},
		{address.Vpn, "vpn"},
		{address.Proxy, "proxy"},
		{address.Tor, "tor"},
		{address.Mobile, "mobile"},
	} {
		if kind.is {
			kinds = append(kinds, kind.name)
		}
	}
	if len(kinds) == 0 {
		kinds = append(kinds, "residential")
	}
	detail := strings.Join(kinds, ", ") + fmt.Sprintf(" · risk %d", address.RiskScore)
	if network := strings.TrimSpace(address.Asn + " " + address.Org); network != "" {
		detail += " · " + network
	}
	verdict := serviceVerdict{status: ServiceStatus_SERVICE_STATUS_AVAILABLE, region: address.CountryCode, detail: detail, address: address}
	if address.Datacenter || address.Vpn || address.Proxy || address.Tor {
		verdict.status = ServiceStatus_SERVICE_STATUS_PARTIAL
	}
	return verdict
}

// geminiCountries are where Google offers the Gemini web app, from
// support.google.com/gemini/answer/13575153 (2026-12); mainland China only to Workspace.
var geminiCountries = countries(`AD AE AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BW BZ
CA CC CD CF CG CH CI CK CL CM CO CR CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR
GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IS IT JE JM JO JP
KE KG KH KI KM KN KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT
MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RW
SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG
UM US UY UZ VA VC VE VG VI VN VU WF WS XK YE YT ZA ZM ZW`)

// notebooklmCountries are where Google offers NotebookLM to personal accounts: the countries of
// the Gemini web app (NotebookLM Help, "Where NotebookLM is available").
var notebooklmCountries = geminiCountries

// antigravityCountries are where Google offers Antigravity, from antigravity.google/docs/faq
// (2026-12).
var antigravityCountries = countries(`AE AG AI AL AM AO AQ AR AS AT AU AW AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BW BZ
CA CC CD CF CG CH CI CK CL CM CO CR CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR
GA GB GD GE GG GH GI GL GM GN GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IS IT JE JM JO JP
KE KG KH KI KM KN KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA ME MG MH MK ML MN MO MP MR MS MT MU MV MW MX
MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PG PH PK PL PM PN PR PS PT PW PY QA RO RS RW SA SB SC SD SE
SG SH SI SK SL SN SO SR SS ST SV SZ TC TD TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VC VE VG VI
VN VU WF WS XK YE ZA ZM ZW`)
