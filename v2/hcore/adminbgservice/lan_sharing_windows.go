//go:build windows

package adminbgservice

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// The rules' names, by which they are found again: the same for every version and folder.
const (
	lanRuleName     = "Hiddify LAN sharing"
	lanRuleNameUDP  = "Hiddify LAN sharing (UDP)"
	openRuleName    = "Hiddify internet sharing"
	openRuleNameUDP = "Hiddify internet sharing (UDP)"
)

// localNetworks are the addresses of the rules for the local network: those of private_source_only in hiddify-sing-box. The
// subnet of this computer is among them for a network that uses public addresses.
const localNetworks = "LocalSubnet,10.0.0.0/255.0.0.0,172.16.0.0/255.240.0.0,192.168.0.0/255.255.0.0,169.254.0.0/255.255.0.0,fc00::/7,fe80::/10"

// The values of the Windows Firewall API (netfw.h, icftypes.h).
const (
	firewallProtocolTCP   = 6
	firewallProtocolUDP   = 17
	firewallDirectionIn   = 1
	firewallActionAllow   = 1
	firewallProfilesAll   = 0x7fffffff
	comAlreadyInitialized = 1 // S_FALSE
)

type windowsLanFirewall struct{}

func platformLanFirewall() lanFirewall { return windowsLanFirewall{} }

func (windowsLanFirewall) Allow(ports adminbg.Ports) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return withFirewallRules(func(rules *ole.IDispatch) error {
		// a second Add with the same name makes a second rule
		if err := removeLanRules(rules); err != nil {
			return err
		}
		for _, rule := range []struct {
			name     string
			protocol int32
			ports    string
			from     string
		}{
			{lanRuleName, firewallProtocolTCP, ports.TCP, localNetworks},
			{lanRuleNameUDP, firewallProtocolUDP, ports.UDP, localNetworks},
			{openRuleName, firewallProtocolTCP, ports.OpenTCP, "*"},
			{openRuleNameUDP, firewallProtocolUDP, ports.OpenUDP, "*"},
		} {
			if err := addLanRule(rules, rule.name, executable, rule.protocol, rule.ports, rule.from); err != nil {
				return err
			}
		}
		return nil
	})
}

// addLanRule lets the addresses from reach the ports of one protocol, a rule of its own in Windows.
func addLanRule(rules *ole.IDispatch, name, executable string, protocol int32, ports, from string) error {
	if ports == "" {
		return nil
	}
	object, err := oleutil.CreateObject("HNetCfg.FWRule")
	if err != nil {
		return fmt.Errorf("make a firewall rule: %w", err)
	}
	defer object.Release()
	rule, err := object.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return fmt.Errorf("make a firewall rule: %w", err)
	}
	defer rule.Release()
	for _, property := range []struct {
		name  string
		value any
	}{
		{"Name", name},
		{"Description", "Lets other devices use the VPN while Hiddify shares it with them."},
		{"ApplicationName", executable},
		// before LocalPorts, which only a rule of TCP or UDP takes
		{"Protocol", protocol},
		{"LocalPorts", ports},
		{"RemoteAddresses", from},
		{"Direction", int32(firewallDirectionIn)},
		{"Profiles", int32(firewallProfilesAll)},
		{"Action", int32(firewallActionAllow)},
		{"Enabled", true},
	} {
		if err := discard(oleutil.PutProperty(rule, property.name, property.value)); err != nil {
			return fmt.Errorf("set %s of the firewall rule: %w", property.name, err)
		}
	}
	if err := discard(oleutil.CallMethod(rules, "Add", rule)); err != nil {
		return fmt.Errorf("add the firewall rule: %w", err)
	}
	return nil
}

func (windowsLanFirewall) Remove() error { return withFirewallRules(removeLanRules) }

// removeLanRules removes the rules; Windows reports no error when there is none.
func removeLanRules(rules *ole.IDispatch) error {
	for _, name := range []string{lanRuleName, lanRuleNameUDP, openRuleName, openRuleNameUDP} {
		if err := discard(oleutil.CallMethod(rules, "Remove", name)); err != nil {
			return fmt.Errorf("remove the firewall rule: %w", err)
		}
	}
	return nil
}

func discard(result *ole.VARIANT, err error) error {
	if result != nil {
		_ = result.Clear()
	}
	return err
}

// withFirewallRules calls use with the rules of the Windows firewall (INetFwRules).
func withFirewallRules(use func(rules *ole.IDispatch) error) error {
	// COM is initialized for a thread
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		var code *ole.OleError
		if !errors.As(err, &code) || code.Code() != comAlreadyInitialized {
			return fmt.Errorf("initialize COM: %w", err)
		}
	}
	defer ole.CoUninitialize()
	object, err := oleutil.CreateObject("HNetCfg.FwPolicy2")
	if err != nil {
		return fmt.Errorf("open the Windows firewall: %w", err)
	}
	defer object.Release()
	policy, err := object.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return fmt.Errorf("open the Windows firewall: %w", err)
	}
	defer policy.Release()
	rules, err := oleutil.GetProperty(policy, "Rules")
	if err != nil {
		return fmt.Errorf("read the Windows firewall's rules: %w", err)
	}
	defer rules.Clear()
	return use(rules.ToIDispatch())
}
