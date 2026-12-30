package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bepass-org/warp-plus/warp"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/hiddify/warpscan"
	"github.com/sagernet/sing-wireguard/hiddify"
	"github.com/sagernet/sing/common/json/badoption"
	M "github.com/sagernet/sing/common/metadata"

	// "github.com/bepass-org/wireguard-go/warp"
	"github.com/hiddify/hiddify-core/v2/db"

	"github.com/sagernet/sing-box/option"
	T "github.com/sagernet/sing-box/option"
)

type SingboxConfig struct {
	Type          string   `json:"type"`
	Tag           string   `json:"tag"`
	Server        string   `json:"server"`
	ServerPort    int      `json:"server_port"`
	LocalAddress  []string `json:"local_address"`
	PrivateKey    string   `json:"private_key"`
	PeerPublicKey string   `json:"peer_public_key"`
	Reserved      []int    `json:"reserved"`
	MTU           int      `json:"mtu"`
}

func wireGuardToSingbox(wgConfig WarpWireguardConfig, server string, port uint16) (*T.Endpoint, error) {
	clientID, _ := base64.StdEncoding.DecodeString(wgConfig.ClientID)
	if len(clientID) < 2 {
		clientID = []byte{0, 0, 0}
	}

	ips := []string{wgConfig.LocalAddressIPv4 + "/24", wgConfig.LocalAddressIPv6 + "/128"}
	localsaddrs := make([]netip.Prefix, 0)
	for _, addr := range ips {
		if addr == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(addr)
		if err != nil {
			return nil, err // Handle the error appropriately
		}
		localsaddrs = append(localsaddrs, prefix)
	}
	out := T.Endpoint{
		Type: C.TypeWireGuard,
		Tag:  "WARP",
		Options: &T.WireGuardEndpointOptions{
			Peers: []T.WireGuardPeer{
				{
					AllowedIPs: []netip.Prefix{
						netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0"),
					},
					Address:   server,
					Port:      port,
					PublicKey: wgConfig.PeerPublicKey,
					Reserved:  []uint8{clientID[0], clientID[1], clientID[2]},
				},
			},
			Address:    localsaddrs,
			PrivateKey: wgConfig.PrivateKey,
			MTU:        1330,
		},
	}

	return &out, nil
}

func getRandomWarpIP() string {
	ipPort, err := warp.RandomWarpEndpoint(true, true)
	if err == nil {
		return ipPort.Addr().String()
	}
	return "engage.cloudflareclient.com"
}

func generateWarp(license string, host string, port uint16, noise *hiddify.NoiseOptions) (*T.Endpoint, error) {
	_, _, wgConfig, err := GenerateWarpInfo(license, "", "")
	if err != nil {
		return nil, err
	}
	if wgConfig == nil {
		return nil, fmt.Errorf("invalid warp config")
	}

	return GenerateWarpSingbox(*wgConfig, host, port, noise)
}

func GenerateWarpSingbox(wgConfig WarpWireguardConfig, host string, port uint16, noise *hiddify.NoiseOptions) (*T.Endpoint, error) {
	if host == "" {
		host = "auto4"
	}

	// if (host == "auto" || host == "auto4" || host == "auto6") && noise.FakePacket.Count.To == 0 {
	// 	noise.FakePackets = "1-3"
	// }
	// if noise.FakePackets != "" && noise.FakePacketsSize == "" {
	// 	noise.FakePacketsSize = "10-30"
	// }
	// if noise.FakePackets != "" && noise.FakePacketsDelay == "" {
	// 	noise.FakePacketsDelay = "10-30"
	// }
	singboxConfig, err := wireGuardToSingbox(wgConfig, host, port)
	if err != nil {
		fmt.Printf("%v %v", singboxConfig, err)
		return nil, err
	}
	if opts, ok := singboxConfig.Options.(*T.WireGuardEndpointOptions); ok {

		opts.Noise = *noise
	}
	return singboxConfig, nil
}

func GenerateWarpInfo(license string, oldAccountId string, oldAccessToken string) (*warp.Identity, string, *WarpWireguardConfig, error) {
	if oldAccountId != "" && oldAccessToken != "" {
		err := warp.DeleteDevice(oldAccessToken, oldAccountId)
		if err != nil {
			fmt.Printf("Error in removing old device: %v\n", err)
		} else {
			fmt.Printf("Old Device Removed")
		}
	}
	l := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	identity, err := warp.CreateIdentityOnly(l, license)
	res := "Error!"
	var warpcfg WarpWireguardConfig
	if err == nil {
		res = "Success"
		res = fmt.Sprintf("Warp+ enabled: %t\n", identity.Account.WarpPlus)
		res += fmt.Sprintf("\nAccount type: %s\n", identity.Account.AccountType)
		warpcfg = WarpWireguardConfig{
			PrivateKey:       identity.PrivateKey,
			PeerPublicKey:    identity.Config.Peers[0].PublicKey,
			LocalAddressIPv4: identity.Config.Interface.Addresses.V4,
			LocalAddressIPv6: identity.Config.Interface.Addresses.V6,
			ClientID:         identity.Config.ClientID,
		}
	}

	return &identity, res, &warpcfg, err
}

func getOrGenerateWarpLocallyIfNeeded(warpOptions *WarpOptions) WarpWireguardConfig {
	if warpOptions.WireguardConfig.PrivateKey != "" {
		return warpOptions.WireguardConfig
	}
	table := db.GetTable[WarpOptions]()
	dbWarpOptions, err := table.Get(warpOptions.Id)
	if err == nil && dbWarpOptions.WireguardConfig.PrivateKey != "" {
		return dbWarpOptions.WireguardConfig
	}
	license := ""
	if len(warpOptions.Id) == 26 { // warp key is 26 characters long
		license = warpOptions.Id
	} else if len(warpOptions.Id) > 28 && warpOptions.Id[2] == '_' { // warp key is 26 characters long
		license = warpOptions.Id[3:]
	}

	accountidentity, _, wireguardConfig, err := GenerateWarpInfo(license, warpOptions.Account.AccountID, warpOptions.Account.AccessToken)
	if err != nil {
		return WarpWireguardConfig{}
	}
	warpOptions.Account = WarpAccount{
		AccountID:   accountidentity.ID,
		AccessToken: accountidentity.Token,
	}
	warpOptions.WireguardConfig = *wireguardConfig
	table.UpdateInsert(warpOptions)

	return *wireguardConfig
}

func GenerateWarpSingboxNew(uniqueIdentifier string, noise *hiddify.NoiseOptions) (*T.Endpoint, error) {
	// if host=="auto4" || host=="auto6" || host=="auto"{
	// }
	// host=""
	// port=0

	out := T.Endpoint{
		Type: C.TypeWARP,
		Tag:  "WARP",
		Options: &T.WARPEndpointOptions{
			// ServerOptions: T.ServerOptions{
			// 	Server:     server,
			// 	ServerPort: port,
			// },
			UniqueIdentifier: uniqueIdentifier,
			Profile: T.WARPProfile{
				Detour: OutboundSelectTag,
			},
			Noise: *noise,
			MTU:   1280,
		},
	}
	return &out, nil
}

func patchWarp(base *option.Endpoint, configOpt *HiddifyOptions, final bool, staticIpsDns map[string][]string) error {
	if base.Type == C.TypeWARP {
		if opts, ok := base.Options.(*option.WARPEndpointOptions); ok {
			// the user's own address and port are kept, as a WireGuard server's are; a port alone is
			// kept for the scanner, which finds the address; with a domain, or an address without a
			// port, the endpoint finds its way with the scanner
			if opts.Server == "" {
				keepWarpPort(opts)
			} else if !M.ParseAddr(opts.Server).IsValid() || opts.ServerPort == 0 {
				opts.ServerOptions = option.ServerOptions{}
			}
			// the fragment outbound itself: dialDetour drops direct ones, and with it the TLS
			// fragment of the first try to register. Only the built config has that outbound: a
			// profile checked on its own (final false) fails on a detour it does not have.
			opts.Profile.Detour = ""
			if final {
				opts.Profile.Detour = OutboundWARPConfigDetour
			}
			return nil
		}
	}

	if final && base.Type == C.TypeWireGuard {
		if opts, ok := base.Options.(*option.WireGuardEndpointOptions); ok {
			if family, auto := wireGuardAutoFamily(*base, opts); auto {
				base.Type = C.TypeWARP
				base.Options = wireGuardToWarpEndpoint(opts, family)
			} else if opts.Detour.Tag != "" {
				opts.Noise = hiddify.NoiseOptions{} // the detour carries the packets, not the network
			}
		}
	}
	return nil
}

// warpFixedServerNoise is the noise preset of a WARP tunnel with a server of the user's own, when
// its config names none.
const warpFixedServerNoise = "dns-google"

// noiseForFixedWarpServer gives noise to each WireGuard tunnel to WARP that has a server of the
// user's own. The server turns the scanner off, and the scanner's noise search with it, so a config
// that leaves the noise to the search would send plain WireGuard handshakes, which filters drop. It
// gets the first WireGuard preset of the scanner's noise_presets, or warpFixedServerNoise.
// AmneziaWG and MASQUE, and auto mode, which races them, have other ways through. It goes after
// warpBehindDetour, which turns the noise search off: a detour carries those packets.
func noiseForFixedWarpServer(endpoints []option.Endpoint) {
	for _, endpoint := range endpoints {
		opts, ok := endpoint.Options.(*option.WARPEndpointOptions)
		if !ok || endpoint.Type != C.TypeWARP || opts.Server == "" || !isWarpWireGuardMode(opts) ||
			opts.Scanner == nil || !opts.Scanner.Enabled || !opts.Scanner.SearchNoise ||
			opts.Noise.FakePacket.Enabled || opts.Noise.FakePacket.Mode != "" {
			continue
		}
		for _, name := range append(slices.Clone(opts.Scanner.NoisePresets), warpFixedServerNoise) {
			if preset, found := warpscan.NoisePresetByName(name); found { // the others are MASQUE's
				opts.Noise = preset.WireGuard()
				break
			}
		}
	}
}

// warpMasqueStallTimeout is how long a MASQUE tunnel to WARP may carry packets out and none in before
// it moves to another endpoint: long enough for a slow mobile network, and short of the time after
// which the apps give up.
const warpMasqueStallTimeout = 6 * time.Second

// checkWarpMasqueData has each MASQUE tunnel to WARP show that it carries data (DNS answers, then a
// download of about 100 KB) before it counts as connected, and leave an endpoint that goes silent
// later. Filters let the handshake and a first small request through and then drop the rest, and auto
// mode would stay on such a tunnel. A config that sets either itself keeps it, data_check off included.
// A masque outbound, whose server is the user's own, is left alone: the server may not reach the
// public resolvers the check asks.
func checkWarpMasqueData(endpoints []option.Endpoint) {
	for _, endpoint := range endpoints {
		options, ok := endpoint.Options.(*option.WARPEndpointOptions)
		if !ok {
			continue
		}
		// without a mode, a masque block is what turns MASQUE on: none is added then
		mode := strings.ToLower(options.Mode)
		if options.MASQUE == nil && (mode == "auto" || mode == "masque") {
			options.MASQUE = &option.WARPMASQUEOptions{Enabled: true}
		}
		if !options.MASQUE.IsEnabled() {
			continue
		}
		if options.MASQUE.DataCheck == nil {
			options.MASQUE.DataCheck = &option.MASQUEDataCheckOptions{Enabled: true}
		}
		if options.MASQUE.StallTimeout == 0 {
			options.MASQUE.StallTimeout = badoption.Duration(warpMasqueStallTimeout)
		}
	}
}

// isWarpWireGuardMode reports a WARP endpoint whose tunnel is always plain WireGuard.
func isWarpWireGuardMode(opts *option.WARPEndpointOptions) bool {
	switch strings.ToLower(opts.Mode) {
	case "wg", "wireguard":
		return true
	case "":
		return !opts.MASQUE.IsEnabled() && !opts.AWG.IsAvailble()
	}
	return false
}

// keepWarpPort keeps the port of a warp endpoint that has no address of its own. The scanner
// searches that port alone, as for a WireGuard endpoint (wireGuardToWarpEndpoint), unless the
// config lists its own scanner ports. server_port stays where the scanner cannot take it:
//   - without a scanner, the tunnel dials the profile's address on it;
//   - in auto mode it is the WireGuard peer's port, while the scanner's ports are MASQUE's too,
//     which is not served on WireGuard's ports.
//
// In masque mode a server_port would turn the scanner off.
func keepWarpPort(opts *option.WARPEndpointOptions) {
	if opts.ServerPort == 0 || opts.Scanner == nil || !opts.Scanner.Enabled || strings.EqualFold(opts.Mode, "auto") {
		return
	}
	if len(opts.Scanner.Ports) == 0 {
		opts.Scanner.Ports = badoption.Listable[uint16]{opts.ServerPort}
	}
	opts.ServerPort = 0
}

// wireGuardAutoFamily reports a WireGuard endpoint that leaves the WARP address to the app: its
// peer is auto, auto4, auto6, default or random (or there is no peer), or it is a WARP peer
// given by a domain or without a port. family is "4" for auto4, "6" for auto6, otherwise "". A
// server of the user's own keeps its address and port, a domain included (hiddify-app#2533).
func wireGuardAutoFamily(endpoint option.Endpoint, opts *option.WireGuardEndpointOptions) (family string, auto bool) {
	if len(opts.Peers) == 0 {
		return "", true
	}
	peer := opts.Peers[0]
	switch strings.ToLower(peer.Address) {
	case "", "auto", "default", "random":
		return "", true
	case "auto4":
		return "4", true
	case "auto6":
		return "6", true
	}
	if isWarp(endpoint) && (!M.ParseAddr(peer.Address).IsValid() || peer.Port == 0) {
		return "", true
	}
	return "", false
}

// wireGuardToWarpEndpoint makes a warp endpoint of a WireGuard endpoint to WARP whose address is
// left to the app, so that the WARP scanner finds an address and port that answer on the network,
// as for a warp:// link. Its key and tunnel addresses are kept as the endpoint's profile; without
// a key, the endpoint registers a device. family "4" or "6" limits the scanner, and the address used
// when it finds none, to IPv4 or IPv6 WARP addresses. A port of the config is the only one
// scanned. The MTU is found by MTU discovery, from the configured MTU but at least 1280.
func wireGuardToWarpEndpoint(opts *option.WireGuardEndpointOptions, family string) *option.WARPEndpointOptions {
	var port uint16
	if len(opts.Peers) > 0 {
		port = opts.Peers[0].Port
	}
	scanner := &option.WARPScannerOptions{Enabled: true, SearchNoise: true}
	if port != 0 {
		scanner.Ports = badoption.Listable[uint16]{port}
	}
	if family != "" {
		for _, prefix := range warpscan.WireGuardCIDRs {
			if prefix.Addr().Is4() == (family == "4") {
				scanner.CIDRs = append(scanner.CIDRs, prefix)
			}
		}
	}
	warpOpts := &option.WARPEndpointOptions{
		System:          opts.System,
		Name:            opts.Name,
		ListenPort:      opts.ListenPort,
		UDPTimeout:      opts.UDPTimeout,
		Workers:         opts.Workers,
		DialerOptions:   opts.DialerOptions,
		Noise:           opts.Noise,
		AWG:             opts.AWG,
		Scanner:         scanner,
		MTUDiscovery:    opts.MTUDiscovery,
		FallbackAddress: opts.FallbackAddress,
		WARPConfig:      warpInlineConfig(opts, family, port),
	}
	if opts.MTU != 0 {
		warpOpts.MTU = max(opts.MTU, minWarpMTU)
	}
	if opts.Detour.Tag != "" {
		warpOpts.Noise = hiddify.NoiseOptions{} // the detour carries the packets, not the network
	}
	return warpOpts
}

// minWarpMTU is the lowest MTU a WARP tunnel is configured with: IPv6's minimum. MTU discovery
// lowers it further only when the path needs it.
const minWarpMTU = 1280

// warpInlineConfig is the WARP profile of a WireGuard endpoint's key and tunnel addresses, nil
// without a key. Its peer is WARP's, on port, or 2408 when the config has none; the scanner
// replaces that address and port with ones that answer.
func warpInlineConfig(opts *option.WireGuardEndpointOptions, family string, port uint16) *C.WARPConfig {
	if opts.PrivateKey == "" {
		return nil
	}
	config := &C.WARPConfig{PrivateKey: opts.PrivateKey}
	for _, prefix := range opts.Address {
		address := prefix.Addr().String()
		if prefix.Addr().Is4() && config.Interface.Addresses.V4 == "" {
			config.Interface.Addresses.V4 = address
		} else if prefix.Addr().Is6() && config.Interface.Addresses.V6 == "" {
			config.Interface.Addresses.V6 = address
		}
	}
	if port == 0 {
		port = warpDefaultPort
	}
	publicKey := warpPublicKey
	if len(opts.Peers) > 0 && opts.Peers[0].PublicKey != "" {
		publicKey = opts.Peers[0].PublicKey
	}
	// the peers' element type is unnamed: it is made from JSON
	if err := json.Unmarshal([]byte(`{"peers":[{}]}`), config); err != nil {
		return nil
	}
	peer := &config.Peers[0]
	peer.PublicKey = publicKey
	peer.Endpoint.Host = net.JoinHostPort("engage.cloudflareclient.com", strconv.Itoa(int(port)))
	if family != "6" {
		peer.Endpoint.V4 = netip.AddrPortFrom(warpDefaultIPv4, port).String()
	}
	if family != "4" {
		peer.Endpoint.V6 = netip.AddrPortFrom(warpDefaultIPv6, port).String()
	}
	return config
}

// WARP's well-known endpoint, used when the scanner finds none or is off (behind a detour).
const warpDefaultPort = 2408

var (
	warpDefaultIPv4 = netip.MustParseAddr("162.159.192.1")
	warpDefaultIPv6 = netip.MustParseAddr("2606:4700:d0::a29f:c001")
)
