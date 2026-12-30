package config

import (
	"net"
	"net/netip"
	"reflect"
	"strconv"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/hiddify/warpscan"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-wireguard/hiddify"
)

const testPrivateKey = "aGlkZGlmeS1oaWRkaWZ5LWhpZGRpZnktaGlkZGlmeT0="

func testWireGuardEndpoint(address string, port uint16, publicKey string, mtu uint32) option.Endpoint {
	return option.Endpoint{Type: C.TypeWireGuard, Tag: "wg", Options: &option.WireGuardEndpointOptions{
		PrivateKey: testPrivateKey,
		MTU:        mtu,
		Address:    []netip.Prefix{netip.MustParsePrefix("172.16.0.2/32"), netip.MustParsePrefix("2606:4700:110:8a36::1/128")},
		Peers: []option.WireGuardPeer{{
			Address: address, Port: port, PublicKey: publicKey,
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")},
		}},
	}}
}

func patchTestEndpoint(t *testing.T, endpoint *option.Endpoint) {
	t.Helper()
	if err := patchWarp(endpoint, DefaultHiddifyOptions(), true, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
}

// hiddify-app#2533: a WireGuard server given by a domain keeps its domain and port, even when the
// system resolver does not answer it; it used to become a random WARP address.
func TestPatchWarpKeepsOwnServer(t *testing.T) {
	for _, address := range []string{"wg-peer.hiddify.invalid", "t.me.hiddify.invalid", "198.51.100.1"} {
		endpoint := testWireGuardEndpoint(address, 1024, testPrivateKey, 0)
		patchTestEndpoint(t, &endpoint)
		opts, ok := endpoint.Options.(*option.WireGuardEndpointOptions)
		if !ok || endpoint.Type != C.TypeWireGuard {
			t.Fatalf("%s: became %s", address, endpoint.Type)
		}
		if opts.Peers[0].Address != address || opts.Peers[0].Port != 1024 {
			t.Fatalf("%s: peer changed to %s:%d", address, opts.Peers[0].Address, opts.Peers[0].Port)
		}
	}
}

// a WARP peer whose address is left to the app becomes a warp endpoint with the scanner on, its
// own key and addresses as the profile, no random port, and auto4/auto6 limited to their family
func TestPatchWarpAutoBecomesWarpScanner(t *testing.T) {
	for _, test := range []struct {
		address string
		port    uint16
		key     string
		family  string // "4", "6" or "" for both
	}{
		{"auto", 0, warpPublicKey, ""},
		{"auto4", 0, warpPublicKey, "4"},
		{"auto6", 0, warpPublicKey, "6"},
		{"random", 0, "", ""},
		{"engage.cloudflareclient.com", 2408, warpPublicKey, ""},
		{"162.159.192.7", 0, warpPublicKey, ""},
		{"auto4", 4500, warpPublicKey, "4"},
	} {
		t.Run(test.address, func(t *testing.T) {
			endpoint := testWireGuardEndpoint(test.address, test.port, test.key, 0)
			patchTestEndpoint(t, &endpoint)
			opts, ok := endpoint.Options.(*option.WARPEndpointOptions)
			if !ok || endpoint.Type != C.TypeWARP {
				t.Fatalf("not a warp endpoint: %s %T", endpoint.Type, endpoint.Options)
			}
			if opts.Scanner == nil || !opts.Scanner.Enabled || opts.Server != "" || opts.ServerPort != 0 {
				t.Fatalf("scanner off or server fixed: %+v %s:%d", opts.Scanner, opts.Server, opts.ServerPort)
			}
			if test.port != 0 && (len(opts.Scanner.Ports) != 1 || opts.Scanner.Ports[0] != test.port) {
				t.Fatalf("scanned ports %v, want only %d", opts.Scanner.Ports, test.port)
			}
			if test.port == 0 && len(opts.Scanner.Ports) != 0 {
				t.Fatalf("scanned ports %v, want WARP's", opts.Scanner.Ports)
			}
			for _, prefix := range opts.Scanner.CIDRs {
				if test.family == "" || prefix.Addr().Is4() != (test.family == "4") {
					t.Fatalf("scanner range %s for family %q", prefix, test.family)
				}
			}
			if test.family != "" && len(opts.Scanner.CIDRs) == 0 {
				t.Fatal("no scanner ranges for ", test.family)
			}
			config := opts.WARPConfig
			if config == nil || config.PrivateKey != testPrivateKey || config.Interface.Addresses.V4 != "172.16.0.2" ||
				config.Interface.Addresses.V6 != "2606:4700:110:8a36::1" || config.Peers[0].PublicKey != warpPublicKey {
				t.Fatalf("profile not kept: %+v", config)
			}
			peer := config.Peers[0].Endpoint
			if (peer.V4 == "") != (test.family == "6") || (peer.V6 == "") != (test.family == "4") {
				t.Fatalf("profile endpoints %q %q for family %q", peer.V4, peer.V6, test.family)
			}
		})
	}
}

// the MTU is found by discovery: a configured one is the ceiling, at least 1280; none stays the default
func TestPatchWarpAutoMTU(t *testing.T) {
	for _, test := range []struct{ mtu, want uint32 }{{0, 0}, {1000, minWarpMTU}, {1420, 1420}} {
		endpoint := testWireGuardEndpoint("auto", 0, warpPublicKey, test.mtu)
		patchTestEndpoint(t, &endpoint)
		opts := endpoint.Options.(*option.WARPEndpointOptions)
		if opts.MTU != test.want {
			t.Fatalf("mtu %d became %d, want %d", test.mtu, opts.MTU, test.want)
		}
		if opts.MTUDiscovery != nil && !*opts.MTUDiscovery {
			t.Fatal("MTU discovery turned off")
		}
	}
}

// sing-box accepts the converted endpoint, and an auto4 one behind a detour falls back to IPv4
func TestPatchWarpAutoConfigIsValid(t *testing.T) {
	endpoint := testWireGuardEndpoint("auto4", 0, warpPublicKey, 0)
	patchTestEndpoint(t, &endpoint)
	opts := endpoint.Options.(*option.WARPEndpointOptions)
	opts.Detour = option.OutboundReference{Tag: "direct"}
	warpBehindDetour(nil, []option.Endpoint{endpoint})
	if len(opts.FallbackAddress) != 1 || !opts.FallbackAddress[0].Is4() {
		t.Fatalf("fallback %v, want one IPv4 address", opts.FallbackAddress)
	}
	options := option.Options{
		Endpoints: []option.Endpoint{endpoint},
		Outbounds: []option.Outbound{{Type: C.TypeDirect, Tag: "direct", Options: &option.DirectOutboundOptions{}}},
	}
	if err := libbox.CheckConfigOptions(&options); err != nil {
		t.Fatal(err)
	}
}

// hiddify-core#272: the address and port of a WARP link were dropped, so the core used its own. An
// address without a port, a domain or auto is still left to the scanner.
func TestPatchWarpKeepsLinkServer(t *testing.T) {
	for _, test := range []struct{ link, server string }{
		{"aether://162.159.198.2:8443?protocol=masque#a", "162.159.198.2:8443"},
		{"aether://?protocol=wg-over-masque&outer=162.159.198.2:8443#a", "162.159.198.2:8443"},
		{"warp://id@188.114.97.1:2408?mode=wg#a", "188.114.97.1:2408"},
		{"warp://id@[2606:4700:103::1]:443?mode=masque#a", "[2606:4700:103::1]:443"},
		{"aether://?protocol=masque#a", ":0"},
		{"warp://id@auto:8443?mode=masque#a", ":0"},
		{"warp://id@188.114.97.1?mode=wg#a", ":0"},
		{"warp://id@engage.cloudflareclient.com:2408#a", ":0"},
	} {
		options, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: test.link}, false, DefaultHiddifyOptions(), false)
		if err != nil {
			t.Fatal(test.link, err)
		}
		endpoint := options.Endpoints[0]
		for _, final := range []bool{false, true} {
			if err = patchWarp(&endpoint, DefaultHiddifyOptions(), final, map[string][]string{}); err != nil {
				t.Fatal(err)
			}
			server := endpoint.Options.(*option.WARPEndpointOptions).ServerOptions
			if got := net.JoinHostPort(server.Server, strconv.Itoa(int(server.ServerPort))); got != test.server {
				t.Fatalf("%s: server is %s, not %s", test.link, got, test.server)
			}
		}
	}
}

// in auto mode, in any case as the engine reads it, a port without an address stays WireGuard's: the scanner's
// ports are MASQUE's too
func TestWarpAutoModeKeepsPortInAnyCase(t *testing.T) {
	for mode, kept := range map[string]bool{"auto": true, "Auto": true, "AUTO": true, "wg": false} {
		opts := option.WARPEndpointOptions{Mode: mode, Scanner: &option.WARPScannerOptions{Enabled: true}}
		opts.ServerPort = 2408
		keepWarpPort(&opts)
		if (opts.ServerPort == 2408) != kept || (len(opts.Scanner.Ports) == 0) != kept {
			t.Errorf("%s: server port %d, scanned ports %v", mode, opts.ServerPort, opts.Scanner.Ports)
		}
	}
}

// a WARP server of the user's own turns the scanner off, and with it the search for noise: WireGuard
// gets a preset then, unless the link has noise, turns the search off, or goes through a detour
func TestFixedWarpServerNoise(t *testing.T) {
	noiseOf := func(name string) hiddify.NoiseOptions {
		preset, found := warpscan.NoisePresetByName(name)
		if !found {
			t.Fatal("no preset ", name)
		}
		return preset.WireGuard()
	}
	none := hiddify.NoiseOptions{}
	const fixed = "162.159.192.7:2408"
	for _, test := range []struct {
		link  string
		first hiddify.NoiseOptions // of the hop that dials the network
		hops  int
	}{
		{"warp://id@" + fixed + "?mode=wg#a", noiseOf("dns-google"), 1},
		{"aether://" + fixed + "?protocol=wg#a", noiseOf("dns-google"), 1},
		{"warp://id@" + fixed + "?mode=wg&noise_presets=sip#a", noiseOf("sip"), 1},
		{"warp://id@" + fixed + "?mode=wg&ifpm=quic#a", noiseOf("quic"), 1},
		{"aether://" + fixed + "?protocol=wg&noize=off#a", none, 1},
		{"warp://id@" + fixed + "?mode=wg&scanner=0#a", none, 1},
		{"warp://id@" + fixed + "?mode=masque#a", none, 1},
		{"warp://id@" + fixed + "?mode=auto#a", none, 1},
		{"warp://id@auto?mode=wg#a", none, 1}, // the scanner finds the noise
		{"aether://?protocol=gool&outer=" + fixed + "&inner=162.159.195.9:2408#a", noiseOf("dns-google"), 2},
	} {
		profile, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: test.link}, false, DefaultHiddifyOptions(), false)
		if err != nil {
			t.Fatal(test.link, err)
		}
		built, err := BuildConfig(libbox.BaseContext(nil), DefaultHiddifyOptions(), &ReadOptions{Options: profile})
		if err != nil {
			t.Fatal(test.link, err)
		}
		hops := 0
		for _, endpoint := range built.Endpoints {
			opts, ok := endpoint.Options.(*option.WARPEndpointOptions)
			if !ok {
				continue
			}
			hops++
			want := test.first
			if opts.Detour.Tag != "" {
				want = none
			}
			if !reflect.DeepEqual(opts.Noise, want) {
				t.Errorf("%s: noise of %s (detour %q) is %+v, want %+v", test.link, endpoint.Tag, opts.Detour, opts.Noise, want)
			}
		}
		if hops != test.hops {
			t.Errorf("%s: %d warp endpoints, want %d", test.link, hops, test.hops)
		}
	}
}

// a MASQUE tunnel to WARP shows that it carries data before it counts as connected, in every way it
// gets into the config, unless the link turns that off; WireGuard and AmneziaWG get no masque block
func TestWarpMasqueDataCheck(t *testing.T) {
	for _, test := range []struct {
		link        string
		masque, off bool
	}{
		{link: "warp://id@auto?mode=masque#a", masque: true},
		{link: "warp://id@auto?mode=auto#a", masque: true},
		{link: "aether://?protocol=masque#a", masque: true},
		{link: "aether://?protocol=masque&data_check=0#a", masque: true, off: true},
		{link: "warp://id@auto?mode=wg#a"},
		{link: "warp://id@auto?mode=awg#a"},
	} {
		parsed, err := ParseConfig(libbox.BaseContext(nil), &ReadOptions{Content: test.link}, false, DefaultHiddifyOptions(), false)
		if err != nil {
			t.Fatal(test.link, err)
		}
		built, err := BuildConfig(libbox.BaseContext(nil), DefaultHiddifyOptions(), &ReadOptions{Options: parsed})
		if err != nil {
			t.Fatal(test.link, err)
		}
		found := false
		for _, endpoint := range built.Endpoints {
			options, ok := endpoint.Options.(*option.WARPEndpointOptions)
			if !ok {
				continue
			}
			found = true
			if options.MASQUE.IsEnabled() != test.masque {
				t.Fatalf("%s: masque %+v", test.link, options.MASQUE)
			}
			if test.masque && (options.MASQUE.DataCheck == nil || options.MASQUE.DataCheck.Enabled == test.off || options.MASQUE.StallTimeout == 0) {
				t.Fatalf("%s: %+v", test.link, options.MASQUE.MASQUEConnectOptions)
			}
		}
		if !found {
			t.Fatal(test.link, ": no warp endpoint")
		}
	}

	hop := chainWarpEndpoint("hop", ChainStatusUnblocker, ChainWarpOptions{}, "", ChainModeWarpAuto)
	checkWarpMasqueData([]option.Endpoint{hop})
	if masque := hop.Options.(*option.WARPEndpointOptions).MASQUE; masque.DataCheck == nil || !masque.DataCheck.Enabled {
		t.Fatalf("hop %+v", masque)
	}
}
