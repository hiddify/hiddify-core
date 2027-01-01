package adminbgservice

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/sagernet/sing-box/experimental/libbox"
)

type fakeLanFirewall struct {
	calls []string // the TCP ports allowed, empty for a removal
	fail  error
}

func (f *fakeLanFirewall) Allow(ports adminbg.Ports) error {
	f.calls = append(f.calls, ports.TCP+"/"+ports.UDP)
	return f.fail
}
func (f *fakeLanFirewall) Remove() error { f.calls = append(f.calls, ""); return f.fail }

func (f *fakeLanFirewall) expect(t *testing.T, step string, calls ...string) {
	t.Helper()
	if !slices.Equal(f.calls, calls) {
		t.Fatalf("%s: the firewall was asked %v, want %v", step, f.calls, calls)
	}
	f.calls = nil
}

const (
	lanShared   = `{"allow-connection-from-lan":true,"lan-sharing-port":12338,"lan-sharing-password":"secret"}`
	lanOther    = `{"allow-connection-from-lan":true,"lan-sharing-port":12400,"lan-sharing-password":"secret"}`
	lanNoSecret = `{"allow-connection-from-lan":true,"lan-sharing-port":12338,"lan-sharing-password":""}`
	lanOff      = `{"allow-connection-from-lan":false,"lan-sharing-port":12338,"lan-sharing-password":"secret"}`
)

func TestLanSharingRuleFollowsTheSettings(t *testing.T) {
	firewall := &fakeLanFirewall{}
	guard := &lanSharingGuard{firewall: firewall}
	guard.restore()
	firewall.expect(t, "the service starts", "")
	guard.apply(lanOff)
	guard.remove()
	firewall.expect(t, "nothing shared")
	guard.apply(lanShared)
	guard.apply(lanShared)
	firewall.expect(t, "shared, and reloaded", "12338/")
	guard.apply(lanOther)
	firewall.expect(t, "another port", "12400/")
	guard.apply(lanNoSecret)
	firewall.expect(t, "the secret removed", "")
	guard.apply("not JSON")
	firewall.expect(t, "settings that can not be read")

	// one that could not be removed is tried again
	guard.apply(lanShared)
	firewall.fail = errors.New("busy")
	guard.remove()
	firewall.fail = nil
	guard.remove()
	guard.remove()
	firewall.expect(t, "a removal that failed", "12338/", "", "")
}

// The rule is there only while an engine shares.
func TestLanSharingRuleGoesWithTheEngine(t *testing.T) {
	previousStart, previousStop := applyEngine, stopEngine
	t.Cleanup(func() { applyEngine, stopEngine = previousStart, previousStop })
	firewall := &fakeLanFirewall{}
	applyEngine = func(context.Context, *adminbg.Options, libbox.PlatformInterface) error { return nil }
	stopEngine = func() error {
		firewall.expect(t, "before the engine closes", "")
		return nil
	}
	s := &hiddifyAdminBG{lanSharing: &lanSharingGuard{firewall: firewall}, fullCore: true}
	s.lanSharing.apply(lanShared)
	firewall.expect(t, "shared", "12338/")
	if err := s.closeRunning(); err != nil {
		t.Fatal(err)
	}
	firewall.expect(t, "after")
}
