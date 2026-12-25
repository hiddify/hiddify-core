package config

import (
	"net/netip"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
)

// The kill switch's firewall (see v2/killswitch) lets out only what goes through the TUN and the
// core's own connections. It knows them by what the builder gives them: the TUN's addresses
// (Windows, macOS), and on Linux the TUN's name and a routing mark on every socket of the core.

// TunAddresses are the addresses of the TUN the builder makes. What an app sends through the
// tunnel leaves from them, so the firewall of Windows and macOS lets them out.
var TunAddresses = []netip.Prefix{
	netip.MustParsePrefix("172.19.0.1/28"),
	// Always on the TUN when auto-routing. Without it, sing-tun installs no ::/0 and IPv6
	// bypasses the VPN (NE builds guard this in Swift; admin_bgservice / desktop TUN must do it
	// here). ipv6Mode only affects the DNS strategy.
	netip.MustParsePrefix("fdfe:dcba:9876::1/126"),
}

// TunDNSAddress is the TUN's DNS server, the address after its own. The system is given it too,
// except by the macOS tunnel service, which gives the TUN's own address (sing-tun's
// DarwinDNSAddress). Any DNS
// query sent into the TUN is answered by the connection (hijack-dns).
func TunDNSAddress() netip.Addr {
	return TunAddresses[0].Addr().Next()
}

// KillSwitchTunName is the name of the Linux TUN while the kill switch's firewall is on: nftables
// lets out what leaves through it, and the kernel's own name for it (tun0, tun1, ...) could be
// another VPN's.
const KillSwitchTunName = "hiddify-tun"

// KillSwitchMark is the routing mark of the core's sockets on Linux while the kill switch's firewall
// is on and the TUN has no auto_redirect: nftables lets them out. It shares no bit with the
// auto_redirect marks (0x2023 to 0x2026), which sing-tun matches under a mask.
const KillSwitchMark uint32 = 0x4869

// KillSwitchMarks are the marks the core's sockets may carry on Linux: KillSwitchMark, or with
// auto_redirect the output mark sing-tun sets on every socket of the core, which conflicts with
// route.default_mark. The firewall lets both out, so it holds whether auto_redirect started or the
// core fell back without it.
var KillSwitchMarks = []uint32{KillSwitchMark, tun.DefaultAutoRedirectOutputMark}

// KillSwitchTunnelMark is the mark sing-tun's auto_redirect puts on what it sends into the TUN on
// Linux. The firewall sees such a packet before it is routed there, so it knows it by the mark.
const KillSwitchTunnelMark uint32 = tun.DefaultAutoRedirectInputMark

// killSwitchFirewall says whether the TUN built for hopts runs behind the kill switch's firewall,
// which then needs a fixed TUN name and marked sockets on Linux.
func killSwitchFirewall(hopts *HiddifyOptions) bool {
	return killSwitchFirewallOn(hopts, C.IsLinux && !C.IsAndroid)
}

func killSwitchFirewallOn(hopts *HiddifyOptions, linux bool) bool {
	return linux && hopts.EnableTun && hopts.KillSwitch && hopts.KillSwitchFirewall
}

// setKillSwitchTun names the Linux TUN for the kill switch's firewall.
func setKillSwitchTun(tunOptions *option.TunInboundOptions, hopts *HiddifyOptions) {
	if killSwitchFirewall(hopts) {
		tunOptions.InterfaceName = KillSwitchTunName
	}
}

// setKillSwitchMark marks the core's sockets for the kill switch's firewall on Linux. With
// auto_redirect sing-tun marks them itself, and sing-box refuses default_mark beside it.
func setKillSwitchMark(options *option.Options, hopts *HiddifyOptions) {
	setKillSwitchMarkOn(options, killSwitchFirewall(hopts), tunAutoRedirect(hopts))
}

func setKillSwitchMarkOn(options *option.Options, firewall bool, autoRedirect bool) {
	if options.Route == nil || !firewall || autoRedirect {
		return
	}
	options.Route.DefaultMark = option.FwMark(KillSwitchMark)
}
