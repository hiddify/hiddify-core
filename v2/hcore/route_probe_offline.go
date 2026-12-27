package hcore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/common/json/badoption"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/service"

	"github.com/hiddify/hiddify-core/v2/config"
)

// The route test before connecting: the config a start would build, of which only what decides a
// route is made, and nothing of it listens, dials or asks DNS. The proxies are stand-ins with their
// tags, as only the tag of the outbound a rule picks matters here.

// ruleSetDownloadTimeout bounds the download of the rule sets an offline test lacks.
const ruleSetDownloadTimeout = 15 * time.Second

// ruleSetRetryAfter is how long the tests go on without a rule set whose download failed: on a network
// that blocks it, each test would wait for it again.
const ruleSetRetryAfter = 2 * time.Minute

// ruleSetFailures is when the download of each URL last failed; offlineRouteTest guards it.
var ruleSetFailures = make(map[string]time.Time)

// offlineRouteTest is held by the one offline test that runs: two would fight over the cache file.
var offlineRouteTest sync.Mutex

var errCoreBusy = errors.New("the core is starting or stopping, try again")

// testRouteOffline is TestRoute with no core running, on the config of req's profile.
func (h *HiddifyInstance) testRouteOffline(ctx context.Context, req *RouteTestRequest, target routeTarget, response *RouteTestResponse) {
	offlineRouteTest.Lock()
	defer offlineRouteTest.Unlock()
	response.Offline = true
	err := func() (err error) {
		defer config.DeferPanicToError("testRoute", func(recovered error) { err = recovered })
		missing, err := probeOffline(ctx, req, target, response, nil)
		if err != nil || len(missing) == 0 {
			return err
		}
		// not under the core's lock: a start does not wait for the downloads
		if downloaded := downloadRuleSets(ctx, missing); len(downloaded) > 0 {
			if missing, err = probeOffline(ctx, req, target, response, downloaded); err != nil {
				return err
			}
		}
		for _, ruleSet := range missing {
			response.MissingRuleSets = append(response.MissingRuleSets, ruleSet.tag)
		}
		return nil
	}()
	if err != nil {
		// a panic's has its stack below, which is for the log
		Log(LogLevel_WARNING, LogType_CORE, "route test: ", err.Error())
		response.Error, _, _ = strings.Cut(err.Error(), "\n")
	}
}

// probeOffline builds the config, routes the connection by its rules, and returns the rule sets that
// have no content yet. The downloaded ones go to the cache file first, where the next start finds
// them too.
func probeOffline(ctx context.Context, req *RouteTestRequest, target routeTarget, response *RouteTestResponse, downloaded []remoteRuleSet) ([]remoteRuleSet, error) {
	// the operations (start, stop) hold it: the cache file and the builder's state are theirs too
	if !static.lock.TryLock() {
		return nil, errCoreBusy
	}
	defer static.lock.Unlock()
	if currentCoreState() != CoreStates_STOPPED {
		return nil, errCoreBusy
	}

	hopt := static.HiddifyOptions
	if req.GetHiddifySettingsJson() != "" {
		hopt = config.DefaultHiddifyOptions()
		if err := readHiddifySettings(req.GetHiddifySettingsJson(), hopt); err != nil {
			return nil, err
		}
	}
	start := &StartRequest{ConfigPath: req.GetConfigPath()}
	options, err := buildConfigToRunUnprotected(static.BaseContext, start, hopt)
	if err != nil {
		if isProtectedContent(static.BaseContext, start) {
			err = protectedConfigError(static.BaseContext, start, err)
		}
		return nil, err
	}
	metadata := adapter.InboundContext{
		Network:     target.network,
		Protocol:    probeProtocol(target),
		ProcessInfo: probeProcess(req.GetProcess()),
		Domain:      target.domain,
		Destination: M.SocksaddrFrom(target.address, target.port),
	}
	if !target.address.IsValid() {
		metadata.Destination = M.Socksaddr{Fqdn: target.domain, Port: target.port}
	}
	metadata.Inbound, metadata.InboundType = offlineInbound(options.Inbounds)
	response.Inbound = metadata.Inbound

	keepOnlyRouting(options)
	content, err := json.MarshalContext(static.BaseContext, options)
	if err != nil {
		return nil, err
	}
	routes, err := openRoutes(ctx, content)
	if err != nil {
		return nil, err
	}
	defer func() { routes.close() }()
	missing := missingRuleSets(routes.cacheFile, options.Route.RuleSet)
	saved := false
	for _, ruleSet := range missing {
		index := slices.IndexFunc(downloaded, func(it remoteRuleSet) bool { return it.tag == ruleSet.tag && it.url == ruleSet.url })
		if index < 0 {
			continue
		}
		if err := routes.cacheFile.SaveRuleSet(ruleSet.tag, &adapter.SavedBinary{
			Content:     downloaded[index].content,
			LastUpdated: time.Now(),
			URLHash:     ruleSet.urlHash(),
		}); err != nil {
			return nil, err
		}
		saved = true
	}
	if saved {
		// the router reads its rule sets from the cache file once, as it starts
		routes.close()
		if routes, err = openRoutes(ctx, content); err != nil {
			return nil, err
		}
		missing = missingRuleSets(routes.cacheFile, options.Route.RuleSet)
	}
	destination := metadata.Destination
	response.setRoute(routes.prober.ProbeRoute(routes.ctx, metadata), destination)
	return missing, nil
}

// routes is a box of which only the router and what it needs has started.
type routes struct {
	ctx       context.Context
	cancel    context.CancelFunc
	box       *box.Box
	prober    adapter.RouteProber
	cacheFile adapter.CacheFile
}

// openRoutes makes the box of a config that has only the routing (keepOnlyRouting) and starts it as
// far as PreStart: the cache file is open, and the rules and rule sets are read. What would test
// proxies, download or listen comes after that.
func openRoutes(ctx context.Context, content []byte) (*routes, error) {
	boxCtx, cancel := context.WithCancel(config.WithoutPrograms(service.ExtendContext(libbox.FromContext(static.BaseContext, static.globalPlatformInterface))))
	stop := context.AfterFunc(ctx, cancel)
	opened := &routes{ctx: boxCtx, cancel: func() { stop(); cancel() }}
	options, err := json.UnmarshalExtendedContext[option.Options](boxCtx, content)
	if err != nil {
		opened.close()
		return nil, err
	}
	service.MustRegister[adapter.PlatformInterface](boxCtx, offlinePlatform{})
	instance, err := box.New(box.Options{Context: boxCtx, Options: options})
	if err != nil {
		opened.close()
		return nil, err
	}
	opened.box = instance
	if err := instance.PreStart(); err != nil {
		opened.box = nil // it closed itself
		opened.close()
		return nil, err
	}
	opened.cacheFile = service.FromContext[adapter.CacheFile](boxCtx)
	var ok bool
	if opened.prober, ok = instance.Router().(adapter.RouteProber); !ok {
		opened.close()
		return nil, errors.New("this core cannot test routes")
	}
	return opened, nil
}

func (r *routes) close() {
	if r == nil {
		return
	}
	if r.box != nil {
		if err := r.box.Close(); err != nil {
			Log(LogLevel_DEBUG, LogType_CORE, "route test: closing: ", err.Error())
		}
		r.box = nil
	}
	r.cancel()
}

// offlineInbound is the tag and type of the inbound a program's connection would come in on, as
// probeInbound finds it in a running core.
func offlineInbound(inbounds []option.Inbound) (tag string, kind string) {
	for _, inbound := range inbounds {
		switch inbound.Type {
		case C.TypeTun:
			return inbound.Tag, inbound.Type
		case C.TypeMixed, C.TypeSOCKS, C.TypeHTTP:
			if tag == "" {
				tag, kind = inbound.Tag, inbound.Type
			}
		}
	}
	return tag, kind
}

// keepOnlyRouting leaves of options what the route rules need, in a form that opens nothing:
//   - no inbounds, services, tests or controllers;
//   - every outbound and endpoint is a plain direct one with its tag, but for the selectors, which
//     know what the user selected (the other groups pick by tests that did not run);
//   - every DNS server knows no name, so a resolve rule finds nothing, and the connection goes on by
//     its domain as after any failed lookup;
//   - only the rule sets the route rules use, as those of the DNS rules are not needed.
func keepOnlyRouting(options *option.Options) {
	options.Log = &option.LogOptions{Disabled: true}
	options.NTP, options.Certificate, options.CertificateProviders = nil, nil, nil
	options.Inbounds, options.Services, options.NetworkNamespaces = nil, nil, nil

	cache := option.CacheFileOptions{}
	if options.Experimental != nil && options.Experimental.CacheFile != nil {
		cache = *options.Experimental.CacheFile
	}
	cache.Enabled, cache.StoreFakeIP, cache.StoreDNS, cache.StoreRDRC = true, false, false, false
	options.Experimental = &option.ExperimentalOptions{CacheFile: &cache}

	standIn := func(tag string) option.Outbound {
		return option.Outbound{Type: C.TypeDirect, Tag: tag, Options: &option.DirectOutboundOptions{}}
	}
	var outbounds []option.Outbound
	for _, outbound := range options.Outbounds {
		if outbound.Type != C.TypeSelector && outbound.Type != C.TypeBlock {
			outbound = standIn(outbound.Tag)
		}
		outbounds = append(outbounds, outbound)
	}
	for _, endpoint := range options.Endpoints {
		outbounds = append(outbounds, standIn(endpoint.Tag))
	}
	options.Outbounds, options.Endpoints = outbounds, nil

	knowsNothing := func(tag string) option.DNSServerOptions {
		return option.DNSServerOptions{Type: C.DNSTypeHosts, Tag: tag, Options: &option.HostsDNSServerOptions{
			Path: badoption.Listable[string]{"data/no-hosts"}, // a file that is not there, for the system's own not to be read
		}}
	}
	servers := []option.DNSServerOptions{knowsNothing("dns-offline")}
	if options.DNS != nil {
		for _, server := range options.DNS.Servers {
			servers = append(servers, knowsNothing(server.Tag))
		}
	}
	options.DNS = &option.DNSOptions{RawDNSOptions: option.RawDNSOptions{
		Servers:          servers,
		Final:            "dns-offline",
		DNSClientOptions: option.DNSClientOptions{DisableCache: true},
	}}

	if options.Route == nil {
		options.Route = &option.RouteOptions{}
	}
	route := options.Route
	options.HTTPClients = nil
	options.Route = &option.RouteOptions{Rules: route.Rules, Final: route.Final}
	used := make(map[string]bool)
	collectRuleSets(route.Rules, used)
	for _, ruleSet := range route.RuleSet {
		var tags badoption.Listable[string]
		for _, tag := range ruleSet.Tag {
			if used[tag] {
				tags = append(tags, tag)
			}
		}
		if len(tags) == 0 {
			continue
		}
		ruleSet.Tag = tags
		// they are downloaded by downloadRuleSets, not by the box
		ruleSet.RemoteOptions.HTTPClient = nil
		ruleSet.RemoteOptions.DownloadDetour = option.OutboundReference{} //nolint:staticcheck
		options.Route.RuleSet = append(options.Route.RuleSet, ruleSet)
	}
}

func collectRuleSets(rules []option.Rule, used map[string]bool) {
	for _, rule := range rules {
		for _, tag := range rule.DefaultOptions.RuleSet {
			used[tag] = true
		}
		collectRuleSets(rule.LogicalOptions.Rules, used)
	}
}

// remoteRuleSet is a rule set of the config that is downloaded.
type remoteRuleSet struct {
	tag     string
	url     string
	format  string
	content []byte
}

// urlHash is how the cache file tells which URL a rule set is of.
func (r remoteRuleSet) urlHash() []byte {
	hash := sha256.Sum256([]byte(r.url))
	return hash[:]
}

// missingRuleSets are the remote rule sets with nothing of theirs in the cache file.
func missingRuleSets(cacheFile adapter.CacheFile, ruleSets []option.RuleSet) []remoteRuleSet {
	var missing []remoteRuleSet
	for _, ruleSet := range ruleSets {
		if ruleSet.Type != C.RuleSetTypeRemote {
			continue
		}
		for _, tag := range ruleSet.Tag {
			remote := remoteRuleSet{
				tag:    tag,
				url:    strings.ReplaceAll(ruleSet.RemoteOptions.URL, C.RuleSetTagPlaceholder, tag),
				format: ruleSet.Format,
			}
			saved := cacheFile.LoadRuleSet(tag)
			if saved == nil || len(saved.URLHash) > 0 && !bytes.Equal(saved.URLHash, remote.urlHash()) {
				missing = append(missing, remote)
			}
		}
	}
	return missing
}

// downloadRuleSets downloads ruleSets directly, as the app's own files are while it is not connected,
// and returns those that came and can be read.
func downloadRuleSets(ctx context.Context, ruleSets []remoteRuleSet) []remoteRuleSet {
	ctx, cancel := context.WithTimeout(ctx, ruleSetDownloadTimeout)
	defer cancel()
	ruleSets = slices.DeleteFunc(slices.Clone(ruleSets), func(it remoteRuleSet) bool {
		failed, ok := ruleSetFailures[it.url]
		return ok && time.Since(failed) < ruleSetRetryAfter
	})
	var group sync.WaitGroup
	for i := range ruleSets {
		ruleSet := &ruleSets[i]
		group.Go(func() {
			content, err := downloadRuleSet(ctx, *ruleSet)
			if err != nil {
				Log(LogLevel_WARNING, LogType_CORE, "route test: rule set ", ruleSet.tag, ": ", err.Error())
				return
			}
			ruleSet.content = content
		})
	}
	group.Wait()
	return slices.DeleteFunc(ruleSets, func(it remoteRuleSet) bool {
		if it.content == nil {
			ruleSetFailures[it.url] = time.Now()
		}
		return it.content == nil
	})
}

func downloadRuleSet(ctx context.Context, ruleSet remoteRuleSet) (content []byte, err error) {
	defer config.DeferPanicToError("testRoute/rule-set", func(recovered error) { err = recovered })
	request, err := newFetchURLRequest(ctx, ruleSet.url, "", nil)
	if err != nil {
		return nil, err
	}
	response, err := runFetchWays(ctx, request, false, "", connectionRoute{}, true, fetchURLWith)
	if err != nil {
		return nil, err
	}
	if response.Error != FetchUrlError_FETCH_URL_ERROR_NONE {
		return nil, errors.New(response.ErrorDetail)
	}
	if response.StatusCode != http.StatusOK {
		return nil, errors.New(http.StatusText(int(response.StatusCode)))
	}
	// a filtered network may answer with a page of its own
	if ruleSet.format == C.RuleSetFormatBinary {
		_, err = srs.Read(bytes.NewReader(response.Body), false)
	} else {
		_, err = json.UnmarshalExtended[option.PlainRuleSetCompat](response.Body)
	}
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}

// offlinePlatform keeps the box of an offline test off the system: no network or process monitor,
// which some platforms refuse to an app.
type offlinePlatform struct{}

func (offlinePlatform) Initialize(adapter.NetworkManager) error         { return nil }
func (offlinePlatform) UsePlatformAutoDetectInterfaceControl() bool     { return false }
func (offlinePlatform) UsePlatformInterface() bool                      { return false }
func (offlinePlatform) UsePlatformDefaultInterfaceMonitor() bool        { return true }
func (offlinePlatform) UsePlatformNetworkInterfaces() bool              { return false }
func (offlinePlatform) UnderNetworkExtension() bool                     { return false }
func (offlinePlatform) UnderAppStore() bool                             { return false }
func (offlinePlatform) NetworkExtensionIncludeAllNetworks() bool        { return false }
func (offlinePlatform) ClearDNSCache()                                  {}
func (offlinePlatform) RequestPermissionForWIFIState() error            { return nil }
func (offlinePlatform) ReadWIFIState(context.Context) adapter.WIFIState { return adapter.WIFIState{} }
func (offlinePlatform) SystemCertificates() []string                    { return nil }
func (offlinePlatform) UsePlatformConnectionOwnerFinder() bool          { return true }
func (offlinePlatform) UsePlatformWIFIMonitor() bool                    { return true }
func (offlinePlatform) UsePlatformNotification() bool                   { return false }
func (offlinePlatform) UsePlatformNeighborResolver() bool               { return false }
func (offlinePlatform) UsePlatformShell() bool                          { return false }
func (offlinePlatform) UsePlatformBridge() bool                         { return false }
func (offlinePlatform) UsePlatformAutoRedirect() bool                   { return false }
func (offlinePlatform) CreateDefaultInterfaceMonitor(logger.Logger) tun.DefaultInterfaceMonitor {
	return nil
}
func (offlinePlatform) FindConnectionOwner(*adapter.FindConnectionOwnerRequest) (*adapter.ConnectionOwner, error) {
	return nil, os.ErrInvalid
}
func (offlinePlatform) AutoDetectInterfaceControl(int) error { return nil }
func (offlinePlatform) OpenInterface(*tun.Options, option.TunPlatformOptions) (tun.Tun, error) {
	return nil, os.ErrInvalid
}
func (offlinePlatform) ProcessPlatformOptions(option.TunPlatformOptions) error { return nil }
func (offlinePlatform) NetworkInterfaces() ([]adapter.NetworkInterface, error) {
	return nil, os.ErrInvalid
}
func (offlinePlatform) SendNotification(*adapter.Notification) error { return nil }
func (offlinePlatform) CancelNotification(string, int32) error       { return nil }
func (offlinePlatform) MyInterfaceAddress() []netip.Addr             { return nil }
func (offlinePlatform) StartNeighborMonitor(adapter.NeighborUpdateListener) error {
	return os.ErrInvalid
}
func (offlinePlatform) CloseNeighborMonitor(adapter.NeighborUpdateListener) error { return nil }
func (offlinePlatform) CheckPlatformShell() error                                 { return os.ErrInvalid }
func (offlinePlatform) OpenShellSession(*adapter.PlatformUser, string, []string, string, int32, int32) (adapter.ShellSession, error) {
	return nil, os.ErrInvalid
}
func (offlinePlatform) LookupUser(string) (*adapter.PlatformUser, error) { return nil, os.ErrInvalid }
func (offlinePlatform) LookupSFTPServer() (string, error)                { return "", os.ErrInvalid }
func (offlinePlatform) ReadSystemSSHHostKey() ([]byte, error)            { return nil, os.ErrInvalid }
func (offlinePlatform) TailscaleHostname() string                        { return "" }
func (offlinePlatform) CreateBridge(adapter.BridgeOptions) (adapter.BridgeSession, error) {
	return nil, os.ErrInvalid
}
func (offlinePlatform) CreateAutoRedirect(adapter.AutoRedirectOptions) (adapter.AutoRedirectSession, error) {
	return nil, os.ErrInvalid
}
