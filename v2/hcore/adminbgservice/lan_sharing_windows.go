//go:build windows

package adminbgservice

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// lanRuleName is the rule's name, by which it is found again: one for every version and folder.
const lanRuleName = "Hiddify LAN sharing"

// The values of the Windows Firewall API (netfw.h, icftypes.h).
const (
	firewallProtocolTCP   = 6
	firewallDirectionIn   = 1
	firewallActionAllow   = 1
	firewallProfilesAll   = 0x7fffffff
	comAlreadyInitialized = 1 // S_FALSE
)

type windowsLanFirewall struct{}

func platformLanFirewall() lanFirewall { return windowsLanFirewall{} }

func (windowsLanFirewall) Allow(port uint16) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return withFirewallRules(func(rules *ole.IDispatch) error {
		// a second Add with the same name makes a second rule
		if err := removeLanRule(rules); err != nil {
			return err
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
			{"Name", lanRuleName},
			{"Description", "Lets the devices of the local network use the VPN while Hiddify shares it with them."},
			{"ApplicationName", executable},
			// before LocalPorts, which only a rule of TCP or UDP takes
			{"Protocol", int32(firewallProtocolTCP)},
			{"LocalPorts", strconv.Itoa(int(port))},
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
	})
}

func (windowsLanFirewall) Remove() error { return withFirewallRules(removeLanRule) }

// removeLanRule removes the rule; Windows reports no error when there is none.
func removeLanRule(rules *ole.IDispatch) error {
	if err := discard(oleutil.CallMethod(rules, "Remove", lanRuleName)); err != nil {
		return fmt.Errorf("remove the firewall rule: %w", err)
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
