package config

import (
	"testing"

	"github.com/sagernet/sing-box/option"
	tun "github.com/sagernet/sing-tun"
)

func TestKillSwitchFirewallOnlyOnLinuxVPN(t *testing.T) {
	hopts := DefaultHiddifyOptions()
	hopts.EnableTun, hopts.KillSwitch = true, true
	if !killSwitchFirewallOn(hopts, true) || killSwitchFirewallOn(hopts, false) {
		t.Fatal("the Linux TUN behind the kill switch's firewall, and only it")
	}
	hopts.KillSwitchFirewall = false
	if killSwitchFirewallOn(hopts, true) {
		t.Fatal("the firewall option off")
	}
	hopts.KillSwitchFirewall, hopts.EnableTun = true, false
	if killSwitchFirewallOn(hopts, true) {
		t.Fatal("no TUN, no firewall")
	}
}

// default_mark only without auto_redirect: sing-box refuses both, and auto_redirect marks the
// core's sockets itself, with a mark the firewall lets out too.
func TestKillSwitchMark(t *testing.T) {
	options := option.Options{Route: &option.RouteOptions{}}
	setKillSwitchMarkOn(&options, true, true)
	if options.Route.DefaultMark != 0 {
		t.Fatal("default_mark beside auto_redirect")
	}
	setKillSwitchMarkOn(&options, true, false)
	if options.Route.DefaultMark != option.FwMark(KillSwitchMark) {
		t.Fatal("no default_mark without auto_redirect")
	}
	if KillSwitchMarks[1] != tun.DefaultAutoRedirectOutputMark || KillSwitchMark&0x2027 == 0x2023 || KillSwitchMark&0x2027 == 0x2024 ||
		KillSwitchMark&0x2027 == 0x2025 || KillSwitchMark&0x2027 == 0x2026 {
		t.Fatal("the kill switch mark reads as an auto_redirect mark")
	}
}

// The TUN keeps the addresses the firewall of Windows and macOS lets out.
func TestTunAddressesInTheBuiltTun(t *testing.T) {
	hopts := DefaultHiddifyOptions()
	hopts.EnableTun = true
	var options option.Options
	if err := setInbound(&options, hopts); err != nil {
		t.Fatal(err)
	}
	tunOptions := options.Inbounds[0].Options.(*option.TunInboundOptions)
	if len(tunOptions.Address) != len(TunAddresses) || tunOptions.Address[0] != TunAddresses[0] || tunOptions.Address[1] != TunAddresses[1] {
		t.Fatalf("TUN addresses %v", tunOptions.Address)
	}
	// a copy: a change to the TUN must not change what the firewall lets out
	tunOptions.Address[0] = TunAddresses[1]
	if TunAddresses[0].Addr().Is6() {
		t.Fatal("the TUN shares TunAddresses")
	}
}
