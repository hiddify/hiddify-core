package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync/atomic"

	"github.com/hiddify/hiddify-core/v2/hutils"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"go4.org/netipx"
)

// TunStack is the TUN `stack` option for the app's setting. "sing15" (the app's name for it),
// "auto" and nothing are sing-tun's own TCP/IP stack, the default since sing-box 1.15: no option
// is sent. The legacy names pass through for a user who chose one, with sing-box's deprecation
// note, until sing-box 1.17 removes them.
func TunStack(setting string) string {
	switch setting {
	case "", "sing15", "auto", "go":
		return ""
	}
	return setting
}

// AppleKillSwitchStack puts sing-tun's own TCP/IP stack in place of "system" and "mixed" on every
// TUN of options, and returns the stack it replaced ("" when there was nothing to change). It is
// for a tunnel under Apple's includeAllNetworks, the kill switch there: those two take TCP through
// a listener of the system, which does not work then, so sing-tun refuses to start them. The other
// two do all of it themselves.
func AppleKillSwitchStack(options *option.Options) (replaced string) {
	for _, inbound := range options.Inbounds {
		tunOptions, isTun := inbound.Options.(*option.TunInboundOptions)
		if isTun && (tunOptions.Stack == "system" || tunOptions.Stack == "mixed") {
			replaced = tunOptions.Stack
			tunOptions.Stack = ""
		}
	}
	return replaced
}

// routeExcludePrefixes reads the route-exclude-address setting: an IP stands for itself (a /32 or
// /128 prefix), a CIDR prefix for its network, an IPv4-mapped IPv6 one for its IPv4 address.
// Blank entries, left by a list edited line by line, are skipped. A /0 is refused: it takes a
// whole address family out of the VPN, which is a typo far more often than a wish. extra (the mesh
// VPNs' ranges) joins the list. The TUN's own networks (TunAddresses; its gateway is the DNS
// server the system is given) are cut out of the result (a corporate 172.16.0.0/12 covers
// 172.19.0.0/28), as are keep (the fake DNS's ranges, while it is on), and the rest is merged
// into the fewest prefixes, nil for none.
func routeExcludePrefixes(addresses []string, extra []netip.Prefix, keep ...netip.Prefix) ([]netip.Prefix, error) {
	var excluded netipx.IPSetBuilder
	for _, prefix := range extra {
		excluded.AddPrefix(prefix.Masked())
	}
	for _, address := range addresses {
		address = strings.TrimSpace(address)
		if address == "" {
			continue
		}
		prefix, err := parseRouteExclude(address)
		if err != nil {
			return nil, fmt.Errorf("route-exclude-address: %q %w", address, err)
		}
		excluded.AddPrefix(prefix)
	}
	for _, own := range TunAddresses {
		excluded.RemovePrefix(own.Masked())
	}
	for _, prefix := range keep {
		excluded.RemovePrefix(prefix.Masked())
	}
	set, err := excluded.IPSet()
	if err != nil {
		return nil, fmt.Errorf("route-exclude-address: %w", err)
	}
	if prefixes := set.Prefixes(); len(prefixes) > 0 {
		return prefixes, nil
	}
	return nil, nil
}

func parseRouteExclude(address string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(address)
	if err != nil {
		ip, ipErr := netip.ParseAddr(address)
		if ipErr != nil || ip.Zone() != "" {
			return netip.Prefix{}, errors.New("is not an IP or a CIDR prefix")
		}
		prefix = netip.PrefixFrom(ip, ip.BitLen())
	}
	if prefix.Addr().Is4In6() {
		if prefix.Bits() < 96 {
			return netip.Prefix{}, errors.New("mixes IPv4-mapped and plain IPv6 addresses")
		}
		prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
	}
	if prefix.Bits() == 0 {
		return netip.Prefix{}, errors.New("would take every address of its family out of the VPN")
	}
	return prefix.Masked(), nil
}

// autoRedirectUnavailable is set once a TUN failed to start because of auto_redirect: the
// system lacks nftables, iptables or the nfqueue module. The next build leaves auto_redirect
// out instead of failing the same way again.
var autoRedirectUnavailable atomic.Bool

// AutoRedirectAvailable says whether a TUN built here gets auto_redirect: on Linux, where it
// improves routing and performance and keeps Docker bridges working, when the process has the
// privileges it needs, and not after it failed on this system. Android is left out: there it
// needs a root service the app does not have.
func AutoRedirectAvailable() bool {
	return C.IsLinux && !C.IsAndroid && hutils.IsAdmin() && !autoRedirectUnavailable.Load()
}

// AutoRedirectFailed says whether a start of options failed because of their TUN's auto_redirect,
// and remembers that, so a config built after it goes without. A TUN with auto_redirect fails
// as a whole when nftables, iptables or the nfqueue module is missing; without it the TUN works
// as before.
func AutoRedirectFailed(options *option.Options, err error) bool {
	if err == nil || options == nil || !strings.Contains(err.Error(), "auto-redirect") {
		return false
	}
	for _, inbound := range options.Inbounds {
		if tunOptions, isTun := inbound.Options.(*option.TunInboundOptions); isTun && tunOptions.AutoRedirect {
			autoRedirectUnavailable.Store(true)
			return true
		}
	}
	return false
}

// VirtualNetworkPrefixes are the ranges of the mesh VPNs a TUN keeps out of its routes while
// TunExcludeVirtualNetworks is on: Tailscale's addresses (the CGNAT range of RFC 6598, also its
// MagicDNS 100.100.100.100) and its IPv6 ULA. Docker, WSL, Hyper-V and ZeroTier use private
// ranges, which the TUN's own address (172.19.0.1/28) is in, so they stay with the bypass LAN
// rule.
var VirtualNetworkPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
}

// tunRouteExcludeAddress is the TUN's route_exclude_address for hopts: the user's
// route-exclude-address together with VirtualNetworkPrefixes when asked, merged (see
// tunRouteExcludeAddressOn). An entry that is not an IP or a prefix, or a /0, is an error.
func tunRouteExcludeAddress(hopts *HiddifyOptions) ([]netip.Prefix, error) {
	return tunRouteExcludeAddressOn(hopts, C.IsLinux && !C.IsAndroid && !tunAutoRedirect(hopts))
}

// tunRouteExcludeAddressOn is tunRouteExcludeAddress, with plainLinuxTun for a Linux TUN without
// auto_redirect. The user's list is always read, so a wrong entry fails the start in every mode,
// but nothing is excluded in two cases, with a warning when the user's own list is dropped:
//   - behind the kill switch, whose firewall blocks everything sent outside the tunnel: an
//     excluded address would only become unreachable, and the kill switch is the stronger wish.
//   - on a Linux TUN without auto_redirect. It routes by ip rules, and the main table's routes
//     other than its default come before the TUN's table (suppress_prefixlength 0): another VPN's
//     route to its server and a mesh VPN's own rules (Tailscale's 5210 to 5270, before the TUN's
//     from 9000) already win there. An exclusion would split the default route of the TUN's table
//     into prefixes, and the TUN's rule that looks its table up first (suppress_prefixlength 0,
//     which only holds a default route back) would then take everything before the main table's
//     routes of the local network, Docker and other VPNs (hiddify-app #2489).
func tunRouteExcludeAddressOn(hopts *HiddifyOptions, plainLinuxTun bool) ([]netip.Prefix, error) {
	var virtual []netip.Prefix
	if hopts.TunExcludeVirtualNetworks {
		virtual = VirtualNetworkPrefixes
	}
	// a fake address the DNS answered with only leads anywhere through the TUN
	var keep []netip.Prefix
	if hopts.EnableFakeDNS {
		keep = FakeIPRanges
	}
	excluded, err := routeExcludePrefixes(hopts.RouteExcludeAddress, virtual, keep...)
	if err != nil || excluded == nil {
		return nil, err
	}
	if !hopts.KillSwitch && !plainLinuxTun {
		return excluded, nil
	}
	if user, _ := routeExcludePrefixes(hopts.RouteExcludeAddress, nil, keep...); user != nil {
		if hopts.KillSwitch {
			log.Warn("route-exclude-address is ignored while the kill switch is on: it keeps everything in the tunnel")
		} else {
			log.Warn("route-exclude-address is ignored on a Linux TUN without auto_redirect: the system's own routes there already come before the TUN's")
		}
	}
	return nil, nil
}
