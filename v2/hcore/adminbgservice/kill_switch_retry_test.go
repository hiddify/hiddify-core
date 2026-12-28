package adminbgservice

import (
	"errors"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/killswitch"
)

// stuckFirewall can not be removed the first times.
type stuckFirewall struct {
	fakeFirewall
	failures int
}

func (f *stuckFirewall) Release() error {
	f.access.Lock()
	if f.failures != 0 {
		f.failures--
		f.access.Unlock()
		return errors.New("the filtering engine is busy")
	}
	f.access.Unlock()
	return f.fakeFirewall.Release()
}

func stuckGuard(delay time.Duration, failures int) (*killSwitchGuard, *stuckFirewall) {
	firewall := &stuckFirewall{failures: failures}
	guard := newKillSwitchGuardWith(firewall, delay)
	guard.apply(killSwitchOn)
	return guard, firewall
}

// A removal that failed was never tried again: the computer stayed offline with no VPN.
func TestAFailedReleaseIsTriedAgain(t *testing.T) {
	for name, stop := range map[string]func(*killSwitchGuard){
		"the user's stop":       func(g *killSwitchGuard) { g.userStopped() },
		"asked for":             func(g *killSwitchGuard) { _ = g.release("asked for") },
		"the kill switch off":   func(g *killSwitchGuard) { g.apply(killSwitchOff) },
		"the service restarted": func(g *killSwitchGuard) { _ = g.firewall.SetReleasePending(true); g.restore() },
	} {
		t.Run(name, func(t *testing.T) {
			guard, firewall := stuckGuard(10*time.Millisecond, 3)
			stop(guard)
			waitReleased(t, &firewall.fakeFirewall, "a rule whose removal failed stayed")
		})
	}
}

// A start with the kill switch on, while the removal is still tried, keeps the rule.
func TestAStartEndsTheRetriesOfARelease(t *testing.T) {
	guard, firewall := stuckGuard(20*time.Millisecond, 1)
	if guard.release("asked for") == nil {
		t.Fatal("the failure is not told")
	}
	guard.apply(killSwitchOn)
	time.Sleep(100 * time.Millisecond)
	if in, _, releases := firewall.counts(); !in || releases != 0 {
		t.Fatalf("the rule of a running VPN was removed: in=%v releases=%d", in, releases)
	}
	if state, _ := firewall.Saved(); state.ReleasePending {
		t.Fatal("the next service would remove the rule of a running VPN")
	}
}

// A service that ends with its rule still in place leaves it to the next one, and tries no more itself.
func TestAFailedReleaseOfAStoppedServiceIsLeftToTheNext(t *testing.T) {
	guard, firewall := stuckGuard(10*time.Millisecond, 1)
	guard.shutDown("the VPN service was stopped")
	time.Sleep(50 * time.Millisecond)
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("the stopped service went on")
	}
	var state killswitch.State
	if state, _ = firewall.Saved(); !state.ReleasePending {
		t.Fatal("the next service would set the rule again")
	}
	next := newKillSwitchGuardWith(firewall, time.Hour)
	next.restore()
	if in, _, _ := firewall.counts(); in {
		t.Fatal("the next service kept the rule")
	}
}

// A kernel without nftables answers every look with an error: there is no rule to remove, and nothing to
// try again at every start without the kill switch.
type noFirewall struct {
	stuckFirewall
	looks int
}

func (f *noFirewall) Active() (bool, error) {
	f.access.Lock()
	defer f.access.Unlock()
	f.looks++
	return false, errors.New("list nftables tables: not supported")
}

func TestNoReleaseIsTriedAgainWithoutAFirewall(t *testing.T) {
	firewall := &noFirewall{stuckFirewall: stuckFirewall{failures: -1}}
	guard := newKillSwitchGuardWith(firewall, time.Millisecond)
	guard.apply(killSwitchOff)
	time.Sleep(50 * time.Millisecond)
	firewall.access.Lock()
	defer firewall.access.Unlock()
	if firewall.looks != 1 {
		t.Fatalf("%d tries", firewall.looks)
	}
}
