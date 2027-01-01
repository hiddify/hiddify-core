package config

import (
	"fmt"
	reflect "reflect"
	"strconv"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// The values of HiddifyOptions.DefaultProxy that do not start on the balance group; the others are
// in auto_mode.go.
const (
	DefaultProxyLowest = "lowest"
	DefaultProxyFirst  = "first"
)

type HiddifyOptions struct {
	EnableFullConfig bool   `json:"enable-full-config,omitempty" overridable:"true"`
	LogLevel         string `json:"log-level,omitempty"`
	LogLevelUntil    string `json:"log-level-until,omitempty"` // RFC 3339: LogLevel ends then, back to LogLevelAfter, also with the app closed (a trace session from Report a problem)
	LogLevelAfter    string `json:"log-level-after,omitempty"`
	LogFile          string `json:"log-file,omitempty"`
	EnableClashApi   bool   `json:"enable-clash-api,omitempty"`
	ClashApiPort     uint16 `json:"clash-api-port,omitempty"`
	ClashApiSecret   string `json:"web-secret,omitempty"`
	// FindProcess makes the route look for the program of each connection, which the connection
	// list (ConnectionsListener) shows. It costs a lookup per connection, so it is off by default.
	// Not overridable: a subscription must not make the core watch which programs connect.
	FindProcess             bool   `json:"find-process,omitempty"`
	Region                  string `json:"region,omitempty"`
	BlockAds                bool   `json:"block-ads,omitempty" overridable:"true"`
	UseXrayCoreWhenPossible bool   `json:"use-xray-core-when-possible,omitempty" overridable:"true"`
	BalancerStrategy        string `json:"balancer-strategy,omitempty" overridable:"true"`
	// BalancerStrategy, when set, is the advanced strategy of the balance group with spread (or
	// balance), in place of its sticky pool: round-robin, consistent-hashing, sticky-sessions, ...
	// The app no longer sets it; a subscription may.
	// DefaultProxy is the auto mode, what the select group starts on while the user has picked
	// nothing in it yet: DefaultProxyLowest (the fastest proxy; also when unset),
	// DefaultProxyFirst (the profile's first proxy, or its §default§ one), or one of the goals
	// of auto_mode.go, which set the balance group and start on it.
	DefaultProxy string `json:"default-proxy,omitempty" overridable:"true"`
	// KeepTop, when above 0, runs only that many of a profile's proxies, the fastest by their first
	// pings, once the profile has more (see hcore's keep top); KeepTopAnswering runs the ones that
	// answer their first ping; 0 or -1 runs them all. The profile sets it, from its `keep-top`
	// header or the user's choice.
	KeepTop int `json:"keep-top,omitempty" overridable:"true"`
	// KeepTopMax, above 0, is the most proxies KeepTopAnswering runs: the first so many that answer, and the
	// test stops there; when no more than that are in the profile, every one that answers. It says nothing of
	// the other values of KeepTop.
	KeepTopMax int `json:"keep-top-max,omitempty"`
	// KeepTopQuick lets keep top pick before every proxy has its first ping: once the proxies
	// still to test were slower in their last ping, and every one without a ping of the last day
	// has been tested (see hcore's pickTopEarly).
	KeepTopQuick bool `json:"keep-top-quick,omitempty" overridable:"true"`
	// KeepTopFirstFound ends keep top's pick once KeepTop proxies answer, without testing the
	// others (see hiddify-sing-box's keep_top.first_found): for a large profile of which few work.
	// The hourly refresh still looks at the others, and a faster one takes a place.
	KeepTopFirstFound bool `json:"keep-top-first-found,omitempty" overridable:"true"`
	// KeepTopBatch is how many proxies keep top tests at a time, beside the best found so far: 0
	// for the core's default (10), below 0 for all of them at once.
	KeepTopBatch int `json:"keep-top-batch,omitempty" overridable:"true"`
	// KeepTopCountries, when set, keeps only proxies of these countries (two-letter codes), by
	// where their IP is, else by the flag in their name; with keep-top 0 or -1, all of them.
	KeepTopCountries []string `json:"keep-top-countries,omitempty"`
	// KeepTopSameCountry keeps only proxies whose server is in the country of their exit, by where
	// their IPs are (sing-box keep_top.same_country); with keep-top 0 or -1, all of them.
	KeepTopSameCountry bool `json:"keep-top-same-country,omitempty"`
	// KeepTopProtocols, when set, runs only the profile's proxies of these protocols (sing-box
	// types: vless, hysteria2, ...), and KeepTopTransports only those of these transports (tcp, ws,
	// grpc, xhttp, ..., see ProxyTransport); the others are dropped from the config, whatever keep
	// top does with the rest. A protocol with no transport of its own (shadowsocks, hysteria2, ...)
	// stays when KeepTopProtocols names it, whatever the transports. None of them left, they all run
	// (see KindProxies).
	KeepTopProtocols  []string `json:"keep-top-protocols,omitempty"`
	KeepTopTransports []string `json:"keep-top-transports,omitempty"`
	// KeepTopSecurity, when set, runs only the profile's proxies of this security: "reality" or
	// "tls" (ProxySecurity); a proxy with no security of its own to choose is of none, and
	// stays only when KeepTopProtocols names its protocol. Like the
	// protocols and transports, the others are dropped, and none left, they all run.
	KeepTopSecurity []string `json:"keep-top-security,omitempty"`
	// KeepTopPorts, when set, runs only the profile's proxies whose server is on one of these ports
	// (ProxyPort); one with no single port (WARP, port hopping) is on none, and stays only when
	// KeepTopProtocols names its protocol. Like the protocols and transports, the others are
	// dropped, and none left, they all run.
	KeepTopPorts []int `json:"keep-top-ports,omitempty"`
	// KeepTopMaxPing, above 0, is the user's ping limit in milliseconds: keep top keeps only the
	// proxies that answer within it (sing-box keep_top.max_delay), the slower ones rest like dead
	// ones. With keep-top 0 or -1, it keeps all that are fast enough.
	KeepTopMaxPing int `json:"keep-top-max-ping,omitempty"`
	// The profile's filter (see FilteredProxies): KeepNames, when set, runs only the proxies whose
	// name matches one of them, and DropNames drops those whose name matches one (a regular
	// expression without case, or plain text when it is not a valid one); KeepProtocols runs only
	// the proxies of these protocols (sing-box types) and DropProtocols drops them; KeepCountries
	// runs only those with the flag of one of these countries in their name and DropCountries drops
	// them; DropInsecure drops those the app marks insecure (option.InsecureReason)
	// and DropDuplicates every proxy the same as one before it under another name. None left,
	// they all run.
	KeepNames      []string `json:"keep-names,omitempty"`
	DropNames      []string `json:"drop-names,omitempty"`
	KeepProtocols  []string `json:"keep-protocols,omitempty"`
	DropProtocols  []string `json:"drop-protocols,omitempty"`
	KeepCountries  []string `json:"keep-countries,omitempty"`
	DropCountries  []string `json:"drop-countries,omitempty"`
	DropInsecure   bool     `json:"drop-insecure,omitempty"`
	DropDuplicates bool     `json:"drop-duplicates,omitempty"`
	// KeepTopPinned are the tags of the profile's proxies keep top always uses, whatever their
	// ping, beside the fastest: the ones the user asked to keep loaded.
	KeepTopPinned []string `json:"keep-top-pinned,omitempty"`
	// KeepTags are the tags of the profile's proxies the user chose to run: while any of them is in
	// the profile, only those run, whatever KeepTop says; none of them left, KeepTop decides again.
	KeepTags []string `json:"keep-tags,omitempty"`
	// GeoIPPath        string      `json:"geoip-path"`
	// GeoSitePath      string      `json:"geosite-path"`
	Rules []Rule `json:"rules,omitempty" overridable:"true"`
	// StrictProxyFilter blocks a filtered proxy rule when its filter cannot be applied.
	StrictProxyFilter bool `json:"strict-proxy-filter,omitempty"`
	// the app's rule list; when set it replaces block-ads, bypass-lan and the region rules
	RouteRule *RouteRuleOptions `json:"route-rule,omitempty"`
	Warp      WarpOptions       `json:"warp,omitempty"`
	Warp2     WarpOptions       `json:"warp2,omitempty"`
	Mux       MuxOptions        `json:"mux,omitempty" overridable:"true"`
	TLSTricks TLSTricks         `json:"tls-tricks,omitempty"`
	EnableNTP bool              `json:"enable-ntp"` // on by default: no omitempty, so false survives a round trip
	// UseSystemTLSEngine lets a TLS client without a fingerprint use the system's TLS (Apple, Windows) when it
	// passed its check on this device; else it gets Chrome's uTLS. On unless false.
	UseSystemTLSEngine *bool `json:"use-system-tls-engine,omitempty"`
	// CertificateStore is the root certificates the core's TLS trusts: "chrome" (or empty) for
	// Chrome's root list, "mozilla" for Mozilla's, "system" for this device's (see certificateStore).
	CertificateStore string `json:"certificate-store,omitempty"`
	// PsiphonKeepServer makes every Psiphon outbound (the chain hop, or the profile's own) wait
	// longer for the server of its last tunnel before it tries others, so the exit IP stays the
	// same after a reconnect while that server answers (see psiphonKeepServer).
	PsiphonKeepServer bool `json:"psiphon-keep-server,omitempty"`

	DNSOptions
	InboundOptions
	URLTestOptions
	RouteOptions
	ChainOptions
}

type DNSOptions struct {
	RemoteDnsAddress        string                `json:"remote-dns-address,omitempty" overridable:"true"`
	RemoteDnsDomainStrategy option.DomainStrategy `json:"remote-dns-domain-strategy,omitempty" overridable:"true"`
	// RemoteDnsOnly asks only the server at RemoteDnsAddress for the names of what goes through the
	// proxy: the remote DNS group has no fallback, so while that server does not answer, names do
	// not resolve. Its own name, when it has one, is still looked up at dns-remote-fallback, through
	// the proxy. The direct DNS keeps its fallbacks: it finds the proxies' own servers. Not
	// overridable: a subscription cannot switch it on or off.
	RemoteDnsOnly           bool                  `json:"remote-dns-only,omitempty"`
	DirectDnsAddress        string                `json:"direct-dns-address,omitempty" overridable:"true"`
	DirectDnsDomainStrategy option.DomainStrategy `json:"direct-dns-domain-strategy,omitempty" overridable:"true"`
	IndependentDNSCache     bool                  `json:"independent-dns-cache,omitempty"`
	EnableFakeDNS           bool                  `json:"enable-fake-dns,omitempty"`
	// EnableDNSRouting        bool                  `json:"enable-dns-routing,omitempty"`
}

type InboundOptions struct {
	EnableTun        bool `json:"enable-tun,omitempty"`
	EnableTunService bool `json:"enable-tun-service,omitempty"`
	SetSystemProxy   bool `json:"set-system-proxy,omitempty"`
	// DelegateSystemProxy is set by a core that runs as root for a user (the admin_bgservice on
	// Windows and Linux). It cannot reach the user's desktop session, so no inbound sets the system
	// proxy itself: the address is reported, and the user's own core sets it (SetSystemProxyEnabled).
	DelegateSystemProxy bool   `json:"delegate-system-proxy,omitempty"`
	MixedPort           uint16 `json:"mixed-port,omitempty"`
	TProxyPort          uint16 `json:"tproxy-port,omitempty"`
	RedirectPort        uint16 `json:"redirect-port,omitempty"`
	DirectPort          uint16 `json:"direct-port,omitempty"`
	// Each local port opens only while its switch is on; unset is on for the mixed port, off for the
	// transparent ones, which serve setups made by hand (see portEnabled).
	EnableMixedPort    *bool `json:"enable-mixed-port,omitempty"`
	EnableTProxyPort   *bool `json:"enable-tproxy-port,omitempty"`
	EnableRedirectPort *bool `json:"enable-redirect-port,omitempty"`
	EnableDirectPort   *bool `json:"enable-direct-port,omitempty"`
	// LanSharingPort is the port the local network uses while the VPN is shared with it, apart from
	// this device's own (MixedPort), and asking for ProxySecret (see proxyListeners).
	LanSharingPort uint16 `json:"lan-sharing-port,omitempty"`
	// ProxySecret is the password (of the user "hiddify") of the LAN sharing port, and of the local
	// port too while LocalProxyAuth is on.
	ProxySecret string `json:"lan-sharing-password,omitempty"`
	// LocalProxyAuth makes the local port ask for ProxySecret as well. Off by default: browsers can not
	// send a SOCKS5 password, nor can a system proxy, which never asks for it.
	LocalProxyAuth bool `json:"local-proxy-auth,omitempty"`
	// LocalProxyInVpn keeps the local port open in VPN mode, where every app already goes through the
	// TUN. Off by default.
	LocalProxyInVpn bool `json:"local-proxy-in-vpn,omitempty"`
	// AppProxyPort and AppProxySecret open, in VPN mode, a port on loopback for the app itself,
	// asking for AppProxySecret (user "hiddify"): Android leaves the app outside its VPN, and the
	// app's own checks (the leak test) go through the core by it. Elsewhere the app sets it with
	// DefaultOutbound "block", for its downloads (appPortRule). Off unless both are set.
	AppProxyPort   uint16 `json:"app-proxy-port,omitempty"`
	AppProxySecret string `json:"app-proxy-secret,omitempty"`
	MTU            uint32 `json:"mtu,omitempty"`
	StrictRoute    bool   `json:"strict-route,omitempty"`
	// RouteExcludeAddress keeps these destinations (IPs or CIDR prefixes) out of the TUN: the system
	// routes them as if the VPN were off. Another VPN on the device needs its server here (OpenVPN,
	// WireGuard, a corporate VPN): a route rule to direct is not enough, as that VPN looks up the
	// route to its server in the system table. Merged with TunExcludeVirtualNetworks' ranges, and
	// like them left out behind the kill switch and on a Linux TUN without auto_redirect (see
	// tunRouteExcludeAddressOn). Not overridable: a profile must not take traffic out of the VPN.
	RouteExcludeAddress []string `json:"route-exclude-address,omitempty"`
	// TUNStack is the TUN's TCP/IP stack: "sing15" (or empty) for sing-tun's own, the default; the
	// legacy "system", "gvisor" and "mixed" are accepted until sing-box 1.17 (see TunStack).
	TUNStack string `json:"tun-implementation,omitempty"`
	// AutoRedirect lets a Linux TUN use nftables routing (sing-box auto_redirect) where the process
	// can; on by default, off only to force the plain TUN. Nothing elsewhere (see AutoRedirectAvailable).
	AutoRedirect bool `json:"auto-redirect"`
	// TunExcludeVirtualNetworks keeps the mesh VPNs' ranges (VirtualNetworkPrefixes: Tailscale's
	// CGNAT range and ULA) out of the TUN's routes, so the system sends them to their own
	// interface; a route rule cannot, as the TUN has the packet by then. Off by default: a proxy
	// or site in 100.64.0.0/10 (carrier-grade NAT) would leave the tunnel. Not behind the kill
	// switch, whose firewall blocks everything outside the tunnel, nor on a Linux TUN without
	// auto_redirect, where a mesh VPN's own ip rules already come first (see
	// tunRouteExcludeAddressOn).
	TunExcludeVirtualNetworks bool `json:"tun-exclude-virtual-networks,omitempty"`
	// RouterMode makes a Linux router or gateway a transparent proxy for its whole network: the
	// TUN with auto_redirect takes the TCP, UDP and ICMP the router forwards and its own, and lets
	// connections from outside (to the router, or port forwarded) and their replies pass. It turns
	// the TUN on (see forRouterMode).
	RouterMode bool `json:"router-mode,omitempty"`
	// KillSwitch is the app's kill switch: the app sends VPN mode with strict routes, and the
	// privileged service keeps a system firewall rule while KillSwitchFirewall is on too (see
	// v2/killswitch), which lets the local network through while KillSwitchAllowLAN is on. On
	// Linux the TUN and the core's sockets then carry what the rule knows them by (see
	// killSwitchFirewall).
	KillSwitch         bool `json:"kill-switch,omitempty"`
	KillSwitchAllowLAN bool `json:"kill-switch-allow-lan"`
	KillSwitchFirewall bool `json:"kill-switch-firewall"`
	// Panel is who the connection is shared with, beside the shared password (panel.go).
	Panel PanelOptions `json:"panel,omitempty"`
}

type URLTestOptions struct {
	ConnectionTestUrl  string            `json:"connection-test-url,omitempty" overridable:"true"`
	ConnectionTestUrls []string          `json:"connection-test-urls,omitempty" overridable:"true"`
	URLTestInterval    DurationInSeconds `json:"url-test-interval,omitempty" overridable:"true"`
	// Custom IP geolocation endpoint (subscription `ipinfo-url`); ipapi.co-compatible JSON.
	IpInfoUrl string `json:"ipinfo-url,omitempty" overridable:"true"`
	// TransferCheck makes the fastest proxies of the automatic groups carry an upload, a download
	// or both, not only a URL test: the app's "select by real speed test" (see transferCheck). The
	// user's choice, as it costs data: a subscription does not set it.
	TransferCheck TransferCheckOptions `json:"transfer-check,omitempty"`
	// URLTestIdleTimeout DurationInSeconds `json:"url-test-idle-timeout"`
}

// TransferCheckOptions are the settings of the transfer check. Off by default, and off with both
// sizes 0.
type TransferCheckOptions struct {
	Enable bool `json:"enable,omitempty"`
	// UploadBytes and DownloadBytes are the sizes moved through each proxy checked, in bytes; 0
	// checks no upload, or no download.
	UploadBytes   int `json:"upload-bytes,omitempty"`
	DownloadBytes int `json:"download-bytes,omitempty"`
	// Endpoints are base URLs of the speed test contract (POST /__up, GET /__down?bytes=n);
	// DefaultTransferCheckEndpoint when none.
	Endpoints []string `json:"endpoints,omitempty"`
}

type RouteOptions struct {
	ResolveDestination     bool                  `json:"resolve-destination"` // on by default: no omitempty, so false survives a round trip
	IPv6Mode               option.DomainStrategy `json:"ipv6-mode,omitempty"`
	BypassLAN              bool                  `json:"bypass-lan,omitempty"`
	AllowConnectionFromLAN bool                  `json:"allow-connection-from-lan,omitempty"`
	// LanSharingAllowedIPs, when set, are the only addresses (an IP, or a CIDR range) of the local network
	// that may use the shared ports; this device itself always may.
	LanSharingAllowedIPs []string `json:"lan-sharing-allowed-ips,omitempty"`
	// LanSharingTrustedWifi, when set, are the Wi-Fi networks (SSIDs) the VPN is shared on; on any other
	// network the shared ports refuse every connection, so sharing left on at home does not stay open
	// on a public network. Read from the system on Windows and Linux.
	LanSharingTrustedWifi []string `json:"lan-sharing-trusted-wifi,omitempty"`
	// LanSharingTrustWired also shares while not on Wi-Fi (a cable), with LanSharingTrustedWifi set.
	LanSharingTrustWired bool `json:"lan-sharing-trust-wired,omitempty"`
	// BlockQuic rejects the QUIC bound for the proxy, so apps fall back to TCP at once; for a
	// transport over TCP (XHTTP, WS, gRPC), where QUIC inside is slow. A subscription may set it.
	BlockQuic bool `json:"block-quic,omitempty" overridable:"true"`
	// UnownedTun says what to do with the connections that enter the TUN with no app as their owner:
	// "block" rejects them, "bypass" sends them direct, "" leaves them to the other rules. On
	// Android an app left out of the VPN can still bind its socket to the VPN network on purpose;
	// its connection then reaches the TUN with no owner, and would leave through the proxy
	// (hiddify-app#2927). Not overridable: a subscription cannot switch it on or off.
	UnownedTun string `json:"unowned-tun,omitempty"`
	// DefaultOutbound is where the traffic no rule matches goes (route.final): "" or "proxy" for
	// the main proxy, "direct" to send it out directly, so only the rules' traffic uses the proxy,
	// e.g. a few apps by process name (hiddify-app#2979), "block" to refuse it, so only the rules'
	// traffic connects (hiddify-app#3079; see blockUnmatchedRule). Names are still resolved by the remote
	// DNS: the system resolver asks for every app, so a DNS rule cannot tell the apps apart, and a
	// poisoned direct answer would break the apps sent through the proxy. Not overridable.
	DefaultOutbound string `json:"default-outbound,omitempty"`
	// NetworkBonding uses all the networks of the device at once: each TCP connection to a proxy
	// takes one of them, and one that fails is left out (see setNetworkBonding). Off by default, and
	// not overridable: it spends mobile data while Wi-Fi is on, which only the user may choose.
	NetworkBonding bool `json:"network-bonding,omitempty"`
}

type TLSTricks struct {
	EnableFragment bool `json:"enable-fragment,omitempty" overridable:"true"`
	// FragmentPackets is what is fragmented: "tlshello" (the default) only the TLS ClientHello, a
	// range such as "1-3" the first to the third write of the connection, whatever they carry.
	// "sni" sends the ClientHello in pieces of FragmentSize up to the end of the server name and the
	// rest in one write, with sleeps of at most FragmentMaxDelay together.
	FragmentPackets string `json:"fragment-packets,omitempty" overridable:"true"`
	FragmentSize    string `json:"fragment-size,omitempty" overridable:"true"`
	FragmentSleep   string `json:"fragment-sleep,omitempty" overridable:"true"`
	// FragmentMaxDelay is in milliseconds and only for "sni"; 0 is sing-box's default (150).
	FragmentMaxDelay int64  `json:"fragment-max-delay,omitempty" overridable:"true"`
	MixedSNICase     bool   `json:"mixed-sni-case,omitempty" overridable:"true"`
	EnablePadding    bool   `json:"enable-padding,omitempty" overridable:"true"`
	PaddingSize      string `json:"padding-size,omitempty" overridable:"true"`
	// SpoofSNI sends a fake ClientHello with this (allowed) server name before the real one, on
	// every TLS-over-TCP proxy that is not REALITY and has no spoof of its own from its link (see
	// patchOutboundTLSSpoof). The wrong-* methods need raw packets, that is
	// administrator/root rights; fake-ttl needs none, but works only on Linux and Android; embed
	// needs none and works on every system, iOS too.
	SpoofSNI string `json:"spoof-sni,omitempty" overridable:"true"`
	// SpoofMethod is how the server is kept from taking the fake ClientHello: wrong-sequence,
	// wrong-checksum, wrong-ack, wrong-md5 or wrong-timestamp make it drop the fake; fake-ttl sends
	// it with a TTL too small to reach the server (SpoofTTL); embed puts it inside the real
	// ClientHello, as an extension the server ignores.
	SpoofMethod string `json:"spoof-method,omitempty" overridable:"true"`
	// SpoofTTL is the TTL of the fake with fake-ttl, 1 to 255; 0 is sing-box's default (8). It must
	// be smaller than the number of hops to the server, or the server gets the fake.
	SpoofTTL int `json:"spoof-ttl,omitempty" overridable:"true"`
}

type MuxOptions struct {
	Enable     bool   `json:"enable,omitempty" overridable:"true"`
	Padding    bool   `json:"padding,omitempty" overridable:"true"`
	MaxStreams int    `json:"max-streams,omitempty" overridable:"true"`
	Protocol   string `json:"protocol,omitempty" overridable:"true"`
}

type WarpOptions struct {
	Id                 string              `json:"id,omitempty"`
	EnableWarp         bool                `json:"enable,omitempty"`
	Mode               string              `json:"mode,omitempty"`
	WireguardConfigStr string              `json:"wireguard-config,omitempty"`
	WireguardConfig    WarpWireguardConfig `json:"wireguardConfig,omitempty"` // TODO check
	FakePackets        string              `json:"noise,omitempty"`
	FakePacketSize     string              `json:"noise-size,omitempty"`
	FakePacketDelay    string              `json:"noise-delay,omitempty"`
	FakePacketMode     string              `json:"noise-mode,omitempty"`
	CleanIP            string              `json:"clean-ip,omitempty"`
	CleanPort          uint16              `json:"clean-port,omitempty"`
	Account            WarpAccount
}

func DefaultHiddifyOptions() *HiddifyOptions {
	return &HiddifyOptions{
		StrictProxyFilter: false,
		EnableNTP:         true,
		DNSOptions: DNSOptions{
			RemoteDnsAddress:        "1.1.1.1",
			RemoteDnsDomainStrategy: option.DomainStrategy(C.DomainStrategyAsIS),
			DirectDnsAddress:        "1.1.1.1",
			DirectDnsDomainStrategy: option.DomainStrategy(C.DomainStrategyAsIS),
			IndependentDNSCache:     false,
			EnableFakeDNS:           false,
			// EnableDNSRouting:        false,
		},
		InboundOptions: InboundOptions{
			EnableTun:      false,
			SetSystemProxy: false,
			MixedPort:      12334,
			TProxyPort:     12335,
			RedirectPort:   12336,
			DirectPort:     12337,
			LanSharingPort: 12338,
			MTU:            9000,
			StrictRoute:    true,
			TUNStack:       "sing15",
			AutoRedirect:   true,
			// the app's defaults
			KillSwitchAllowLAN: true,
			KillSwitchFirewall: true,
		},
		URLTestOptions: URLTestOptions{
			ConnectionTestUrl: "http://cp.cloudflare.com/",
			URLTestInterval:   DurationInSeconds(600),
			// URLTestIdleTimeout: DurationInSeconds(6000),
		},
		RouteOptions: RouteOptions{
			ResolveDestination:     true, // acts only where an IP rule needs it, see withResolveDestination
			IPv6Mode:               option.DomainStrategy(C.DomainStrategyAsIS),
			BypassLAN:              false,
			AllowConnectionFromLAN: false,
		},
		LogLevel: "warn",
		// LogFile:        "/dev/null",
		LogFile:        "data/box.log",
		Region:         "other",
		EnableClashApi: true,

		ClashApiPort:   16756,
		ClashApiSecret: "",
		// GeoIPPath:      "geoip.db",
		// GeoSitePath:    "geosite.db",
		Rules: []Rule{},
		Mux: MuxOptions{
			Enable:     false,
			Padding:    true,
			MaxStreams: 8,
			Protocol:   "h2mux",
		},
		TLSTricks: TLSTricks{
			EnableFragment:  false,
			FragmentPackets: "tlshello",
			FragmentSize:    "10-100",
			FragmentSleep:   "50-200",
			MixedSNICase:    false,
			EnablePadding:   false,
			PaddingSize:     "1200-1500",
			SpoofMethod:     "wrong-sequence",
		},
		UseXrayCoreWhenPossible: false,
	}
}

// Recursively set the fields marked as overridable
func setOverridableFields(v reflect.Value, t reflect.Type, overrides map[string]interface{}) {
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		fieldType := t.Field(i)

		// Check if the field has an "overridable" tag set to "true"
		overridableTag := fieldType.Tag.Get("overridable")
		if overridableTag == "true" {
			// Get the field's JSON tag name
			jsonTag := strings.Split(fieldType.Tag.Get("json"), ",")[0]
			if jsonTag == "" {
				continue
			}

			// Check if an override exists for this field
			if overrideValue, ok := overrides[jsonTag]; ok {
				// Ensure the override value can be set to the field type
				var parsedValue reflect.Value
				switch field.Kind() {
				case reflect.Bool:
					if boolVal, err := parseBool(overrideValue); err == nil {
						parsedValue = reflect.ValueOf(boolVal)
					}
				case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
					if intVal, err := parseInt(overrideValue); err == nil {
						parsedValue = reflect.ValueOf(intVal)
					}
				case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
					if uintVal, err := parseUint(overrideValue); err == nil {
						parsedValue = reflect.ValueOf(uintVal)
					}
				case reflect.String:
					parsedValue = reflect.ValueOf(overrideValue.(string))
					// Add more cases for other types as needed
				}

				// Set the field if we have a parsed value
				if parsedValue.IsValid() && parsedValue.Type().AssignableTo(field.Type()) {
					field.Set(parsedValue)
				}
			}
		}

		// If the field is a nested struct, recurse into it
		if field.Kind() == reflect.Struct {
			jsonTag := strings.Split(fieldType.Tag.Get("json"), ",")[0]

			data := overrides
			if jsonTag != "" {
				data1 := overrides[jsonTag]
				if data1 == nil {
					continue
				}
				data = data1.(map[string]interface{})
			}
			neastedType := fieldType.Type
			if data != nil {
				setOverridableFields(field, neastedType, data)
			}

		}
	}
}

// Helper functions for parsing
func parseBool(value interface{}) (bool, error) {
	switch v := value.(type) {
	case string:
		return strconv.ParseBool(v)
	case bool:
		return v, nil
	}
	return false, fmt.Errorf("invalid bool value")
}

func parseInt(value interface{}) (int64, error) {
	switch v := value.(type) {
	case string:
		return strconv.ParseInt(v, 10, 64)
	case int, int8, int16, int32, int64:
		return reflect.ValueOf(v).Int(), nil
	}
	return 0, fmt.Errorf("invalid int value")
}

func parseUint(value interface{}) (uint64, error) {
	switch v := value.(type) {
	case string:
		return strconv.ParseUint(v, 10, 64)
	case uint, uint8, uint16, uint32, uint64:
		return reflect.ValueOf(v).Uint(), nil
	}
	return 0, fmt.Errorf("invalid uint value")
}

func GetOverridableHiddifyOptions(overrides map[string][]string) *HiddifyOptions {
	overrideHiddify := HiddifyOptions{}

	// Convert flat overrides to nested structure
	nestedOverrides := convertFlatToNested(overrides)

	// Use reflection to iterate over the fields of HiddifyOptions
	v := reflect.ValueOf(&overrideHiddify).Elem()
	t := reflect.TypeOf(overrideHiddify)

	// Recursively set the fields that are marked as overridable
	setOverridableFields(v, t, nestedOverrides)

	return &overrideHiddify
}

// Converts the flat overrides map to a nested structure without removing underscores
func convertFlatToNested(overrides map[string][]string) map[string]interface{} {
	nested := make(map[string]interface{})
	for key, value := range overrides {
		keys := strings.Split(key, ".")
		current := nested

		for i, k := range keys {
			if i == len(keys)-1 {
				// Set the final value with underscores preserved
				current[k] = value[0]
			} else {
				// Create nested maps if they do not exist
				if _, exists := current[k]; !exists {
					current[k] = make(map[string]interface{})
				}
				current = current[k].(map[string]interface{})
			}
		}
	}
	return nested
}
