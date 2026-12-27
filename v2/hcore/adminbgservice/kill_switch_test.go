package adminbgservice

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/killswitch"
)

// fakeFirewall is the system's firewall in memory, with its state file.
type fakeFirewall struct {
	access   sync.Mutex
	in       bool
	state    *killswitch.State
	engages  int
	releases int
	failNext error
}

func (f *fakeFirewall) Engage(options killswitch.Options) error {
	f.access.Lock()
	defer f.access.Unlock()
	f.state = &killswitch.State{Engaged: true, Options: options}
	f.engages++
	if err := f.failNext; err != nil {
		f.failNext = nil
		return err
	}
	f.in = true
	return nil
}

func (f *fakeFirewall) Release() error {
	f.access.Lock()
	defer f.access.Unlock()
	f.releases++
	f.in = false
	f.state = nil
	return nil
}

func (f *fakeFirewall) Active() (bool, error) {
	f.access.Lock()
	defer f.access.Unlock()
	return f.in, nil
}

func (f *fakeFirewall) Saved() (killswitch.State, bool) {
	f.access.Lock()
	defer f.access.Unlock()
	if f.state == nil {
		return killswitch.State{}, false
	}
	return *f.state, true
}

func (f *fakeFirewall) SetReleasePending(pending bool) error {
	f.access.Lock()
	defer f.access.Unlock()
	if f.state != nil && f.state.Engaged {
		f.state.ReleasePending = pending
	}
	return nil
}

func (f *fakeFirewall) counts() (bool, int, int) {
	f.access.Lock()
	defer f.access.Unlock()
	return f.in, f.engages, f.releases
}

const (
	killSwitchOn     = `{"kill-switch":true,"kill-switch-allow-lan":false,"kill-switch-firewall":true,"enable-tun":true}`
	killSwitchNoWall = `{"kill-switch":true,"kill-switch-firewall":false}`
	killSwitchOff    = `{"kill-switch":false}`
)

func TestKillSwitchOf(t *testing.T) {
	for settings, want := range map[string]killSwitchSettings{
		killSwitchOn:     {firewall: true, allowLAN: false},
		killSwitchNoWall: {firewall: false, allowLAN: true},
		killSwitchOff:    {firewall: false, allowLAN: true},
		// the app's defaults when it leaves the options out
		`{"kill-switch":true}`: {firewall: true, allowLAN: true},
		"":                     {firewall: false, allowLAN: true},
	} {
		got, ok := killSwitchOf(settings)
		if !ok || got != want {
			t.Errorf("killSwitchOf(%s) = %+v %v, want %+v", settings, got, ok, want)
		}
	}
	if _, ok := killSwitchOf("{not json"); ok {
		t.Error("settings that cannot be read were read")
	}
}

func TestKillSwitchOptionsFollowTheBuilder(t *testing.T) {
	options := killSwitchOptions(true)
	if !options.AllowLAN || options.TunInterface != config.KillSwitchTunName || len(options.TunAddresses) != 2 || len(options.Marks) != 2 {
		t.Fatalf("options %+v", options)
	}
}

func newTestGuard(delay time.Duration) (*killSwitchGuard, *fakeFirewall) {
	firewall := &fakeFirewall{}
	return newKillSwitchGuardWith(firewall, delay), firewall
}

func TestKillSwitchApply(t *testing.T) {
	guard, firewall := newTestGuard(time.Hour)
	guard.apply(killSwitchOn)
	if in, engages, _ := firewall.counts(); !in || engages != 1 {
		t.Fatalf("not engaged by a start with the kill switch on: in=%v engages=%d", in, engages)
	}
	if active, detail := guard.status(); !active || detail == "" {
		t.Fatalf("status %v %q", active, detail)
	}
	// a reload with the same settings leaves the rule alone
	guard.apply(killSwitchOn)
	if _, engages, _ := firewall.counts(); engages != 1 {
		t.Fatalf("engaged again with the same options: %d", engages)
	}
	// the local network allowed now: set again
	guard.apply(`{"kill-switch":true}`)
	if _, engages, _ := firewall.counts(); engages != 2 {
		t.Fatalf("not engaged again with new options: %d", engages)
	}
	// the firewall option turned off
	guard.apply(killSwitchNoWall)
	if in, _, releases := firewall.counts(); in || releases != 1 {
		t.Fatalf("not released with the firewall off: in=%v releases=%d", in, releases)
	}
	// nothing to release
	guard.apply(killSwitchOff)
	if _, _, releases := firewall.counts(); releases != 1 {
		t.Fatalf("released without a rule: %d", releases)
	}
	// settings that cannot be read leave the rule as it is
	guard.apply(killSwitchOn)
	guard.apply("{not json")
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("released by settings that cannot be read")
	}
}

func TestKillSwitchEngageFails(t *testing.T) {
	guard, firewall := newTestGuard(time.Hour)
	firewall.failNext = errors.New("no nftables")
	guard.apply(killSwitchOn)
	if active, detail := guard.status(); active || detail != "not in place: no nftables" {
		t.Fatalf("status %v %q", active, detail)
	}
	// the next start tries again, though the options did not change
	guard.apply(killSwitchOn)
	if in, engages, _ := firewall.counts(); !in || engages != 2 {
		t.Fatalf("not tried again: in=%v engages=%d", in, engages)
	}
	if _, detail := guard.status(); detail == "" || detail[:3] == "not" {
		t.Fatalf("detail %q after it worked", detail)
	}
}

func TestKillSwitchUserStopReleasesLater(t *testing.T) {
	guard, firewall := newTestGuard(50 * time.Millisecond)
	guard.apply(killSwitchOn)
	guard.userStopped()
	if state, _ := firewall.Saved(); !state.ReleasePending {
		t.Fatal("the pending release is not in the state file")
	}
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("released at once")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if in, _, _ := firewall.counts(); !in {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not released after the user's stop")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The app stops the engine before every connect: the start that follows keeps the rule.
func TestKillSwitchStopThenStartKeeps(t *testing.T) {
	guard, firewall := newTestGuard(100 * time.Millisecond)
	guard.apply(killSwitchOn)
	guard.userStopped()
	guard.apply(killSwitchOn)
	time.Sleep(300 * time.Millisecond)
	if in, _, releases := firewall.counts(); !in || releases != 0 {
		t.Fatalf("a stop and a start released the rule: in=%v releases=%d", in, releases)
	}
	if state, _ := firewall.Saved(); state.ReleasePending {
		t.Fatal("still pending after the start")
	}
}

func TestKillSwitchExplicitRelease(t *testing.T) {
	guard, firewall := newTestGuard(time.Hour)
	guard.apply(killSwitchOn)
	guard.userStopped()
	if err := guard.release("asked for"); err != nil {
		t.Fatal(err)
	}
	if in, _, releases := firewall.counts(); in || releases != 1 {
		t.Fatalf("in=%v releases=%d", in, releases)
	}
}

func TestKillSwitchRestore(t *testing.T) {
	// a service that starts again (a crash, a reboot) sets the rule again
	guard, firewall := newTestGuard(time.Hour)
	firewall.state = &killswitch.State{Engaged: true, Options: killswitch.Options{AllowLAN: true}}
	guard.restore()
	if in, engages, _ := firewall.counts(); !in || engages != 1 {
		t.Fatalf("not set again: in=%v engages=%d", in, engages)
	}
	if state, _ := firewall.Saved(); !state.Options.AllowLAN || state.Options.TunInterface != config.KillSwitchTunName ||
		state.Options.TunnelMark != config.KillSwitchTunnelMark {
		t.Fatalf("set again with %+v", state.Options)
	}
	// the user stopped just before the service ended: released
	guard, firewall = newTestGuard(time.Hour)
	firewall.state = &killswitch.State{Engaged: true, ReleasePending: true}
	firewall.in = true
	guard.restore()
	if in, engages, releases := firewall.counts(); in || engages != 0 || releases != 1 {
		t.Fatalf("pending release not done: in=%v engages=%d releases=%d", in, engages, releases)
	}
	// nothing saved: nothing done
	guard, firewall = newTestGuard(time.Hour)
	guard.restore()
	if _, engages, releases := firewall.counts(); engages != 0 || releases != 0 {
		t.Fatal("restored without a state file")
	}
}

// How each way of stopping treats the rule: the user's stop and the service's own stop release it,
// the app gone and a failed start keep it.
func TestKillSwitchStopPaths(t *testing.T) {
	running := func() (*hiddifyAdminBG, *fakeFirewall) {
		guard, firewall := newTestGuard(10 * time.Millisecond)
		guard.apply(killSwitchOn)
		s := &hiddifyAdminBG{fullCore: true, killSwitch: guard}
		s.setRunning()
		return s, firewall
	}
	settle := func() { time.Sleep(100 * time.Millisecond) }

	// the user's stop
	s, firewall := running()
	response, err := s.Stop(context.Background(), &AdminBgStopRequest{})
	if err != nil || response.Message != "OK" {
		t.Fatalf("stop %v %v", response, err)
	}
	settle()
	if in, _, _ := firewall.counts(); in {
		t.Fatal("the user's stop kept the rule")
	}

	// the app gone (watchOwner) stops the engine only
	s, firewall = running()
	s.mutex.Lock()
	_ = s.closeRunning()
	s.mutex.Unlock()
	settle()
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("the app gone released the rule")
	}

	// the service itself stopped (bootout, systemctl stop, an update): nothing could remove the
	// rule once it is gone (hiddify-app #2945)
	s, firewall = running()
	_ = s.stopService()
	if in, _, _ := firewall.counts(); in {
		t.Fatal("the service stopped and left the rule behind")
	}
	// the same without an engine: the rule a crash left, the service stopped before the app came
	s, firewall = running()
	s.mutex.Lock()
	_ = s.closeRunning()
	s.mutex.Unlock()
	_ = s.stopService()
	if in, _, _ := firewall.counts(); in {
		t.Fatal("the service stopped without an engine and left the rule behind")
	}

	s, firewall = running()
	s.mutex.Lock()
	_ = s.closeRunning()
	s.mutex.Unlock()
	// the app cleaning up a start that failed
	response, _ = s.Stop(context.Background(), &AdminBgStopRequest{KeepKillSwitch: true})
	settle()
	if in, _, _ := firewall.counts(); !in || response.Message != "Not Started" || !response.KillSwitchFirewall {
		t.Fatalf("the app's stop without an engine released the rule: %v", response)
	}
	// the user disconnects after the app stopped the engine by itself: they stayed offline
	_, _ = s.Stop(context.Background(), &AdminBgStopRequest{})
	settle()
	if in, _, _ := firewall.counts(); in {
		t.Fatal("the user's stop without an engine kept the rule")
	}

	// the explicit release
	s, firewall = running()
	response, err = s.ReleaseKillSwitch(context.Background(), &hcommon.Empty{})
	if in, _, _ := firewall.counts(); err != nil || in || response.KillSwitchFirewall {
		t.Fatalf("release %v %v", response, err)
	}
}

func TestStatusReportsKillSwitch(t *testing.T) {
	guard, _ := newTestGuard(time.Hour)
	guard.apply(killSwitchOn)
	s := &hiddifyAdminBG{killSwitch: guard}
	response, _ := s.Status(context.Background(), &hcommon.Empty{})
	if response.Message != "stopped" || !response.KillSwitchFirewall || response.KillSwitchDetail != "blocking everything outside the tunnel" {
		t.Fatalf("status %v", response)
	}
	// a service without a guard (the tests above it) answers as before
	response, _ = (&hiddifyAdminBG{}).Status(context.Background(), &hcommon.Empty{})
	if response.KillSwitchFirewall || response.KillSwitchDetail != "" {
		t.Fatalf("status %v", response)
	}
}

// A rule whose state file is gone (deleted, the data folder moved) was left in place when the user
// turned the kill switch off, and the computer stayed offline: it goes whatever the file says.
func TestKillSwitchReleaseWithoutStateFile(t *testing.T) {
	guard, firewall := newTestGuard(time.Hour)
	firewall.in = true // in the system, with no state file
	guard.apply(killSwitchOff)
	if in, _, releases := firewall.counts(); in || releases != 1 {
		t.Fatalf("rule in place %v after %d releases, want removed", in, releases)
	}
	if err := guard.release("by hand"); err != nil {
		t.Fatal(err)
	}
	// nothing in place and no state file: nothing to do
	if _, _, releases := firewall.counts(); releases != 1 {
		t.Fatalf("%d releases of a rule that was not there", releases)
	}
}

// hangEngineClose makes the engine's close hang until the test ends, and then waits for finished.
func hangEngineClose(t *testing.T, finished <-chan struct{}) (closing <-chan struct{}) {
	t.Helper()
	previous := stopEngine
	started, release := make(chan struct{}, 4), make(chan struct{})
	stopEngine = func() error {
		started <- struct{}{}
		<-release
		return nil
	}
	t.Cleanup(func() {
		close(release)
		<-finished
		stopEngine = previous
	})
	return started
}

func runningService(delay time.Duration) (*hiddifyAdminBG, *fakeFirewall) {
	guard, firewall := newTestGuard(delay)
	guard.closeLimit = delay
	guard.apply(killSwitchOn)
	s := &hiddifyAdminBG{fullCore: true, killSwitch: guard}
	s.setRunning()
	return s, firewall
}

func waitReleased(t *testing.T, firewall *fakeFirewall, message string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if in, _, _ := firewall.counts(); !in {
			return
		}
	}
	t.Fatal(message)
}

// An engine whose close hangs must not keep the computer offline once the user, or the system,
// stopped the VPN.
func TestAHungCloseDoesNotKeepTheKillSwitch(t *testing.T) {
	for name, stop := range map[string]func(*hiddifyAdminBG){
		"the user's stop":    func(s *hiddifyAdminBG) { _, _ = s.Stop(context.Background(), nil) },
		"the service's stop": func(s *hiddifyAdminBG) { _ = s.stopService() },
	} {
		t.Run(name, func(t *testing.T) {
			finished := make(chan struct{})
			closing := hangEngineClose(t, finished)
			s, firewall := runningService(30 * time.Millisecond)
			go func() { stop(s); close(finished) }()
			<-closing
			waitReleased(t, firewall, "a hung close kept the rule")
		})
	}
}

// The app gone is no stop of the user: a close that hangs then keeps the rule.
func TestAHungCloseWithoutAStopKeepsTheKillSwitch(t *testing.T) {
	finished := make(chan struct{})
	closing := hangEngineClose(t, finished)
	s, firewall := runningService(10 * time.Millisecond)
	go func() {
		defer close(finished)
		s.mutex.Lock()
		defer s.mutex.Unlock()
		_ = s.closeRunning()
	}()
	<-closing
	time.Sleep(100 * time.Millisecond)
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("the app gone released the rule")
	}
}

// The app stops the engine before every connect: a start right after the stop keeps the rule, also
// when the close took longer than the delay after it.
func TestAStartAfterASlowCloseKeepsTheKillSwitch(t *testing.T) {
	previous := stopEngine
	t.Cleanup(func() { stopEngine = previous })
	stopEngine = func() error { time.Sleep(100 * time.Millisecond); return nil }
	s, firewall := runningService(50 * time.Millisecond)
	s.killSwitch.closeLimit = time.Second
	if _, err := s.Stop(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	s.killSwitch.apply(killSwitchOn)
	time.Sleep(200 * time.Millisecond)
	if in, engages, releases := firewall.counts(); !in || engages != 1 || releases != 0 {
		t.Fatalf("the rule did not stay in place: in=%v engages=%d releases=%d", in, engages, releases)
	}
	if state, _ := firewall.Saved(); state.ReleasePending {
		t.Fatal("still pending after the start")
	}
}

// A start still under way when the service stops must not set the rule again: nothing is left then
// to remove it.
func TestNoStartSetsTheKillSwitchOnceTheServiceStops(t *testing.T) {
	s, firewall := runningService(time.Hour)
	previous := stopEngine
	t.Cleanup(func() { stopEngine = previous })
	stopEngine = func() error { return nil }
	_ = s.stopService()
	s.killSwitch.apply(killSwitchOn)
	if in, _, _ := firewall.counts(); in {
		t.Fatal("a start set the rule after the service stopped")
	}
}

// A service killed after the user's stop leaves the rule to the cleanup; one that crashed keeps it.
func TestFinishKillSwitchRelease(t *testing.T) {
	for _, pending := range []bool{true, false} {
		guard, firewall := newTestGuard(time.Hour)
		firewall.in = true
		firewall.state = &killswitch.State{Engaged: true, ReleasePending: pending}
		guard.finishRelease()
		if in, _, _ := firewall.counts(); in == pending {
			t.Fatalf("release pending %v: rule in place %v", pending, in)
		}
	}
}

// The app's own stop (it gave up on a start, or on a service that hung) is not the user's: the rule
// stays, whether the engine runs or still starts (hiddify-app #3106).
func TestTheAppsOwnStopKeepsTheKillSwitch(t *testing.T) {
	previous := stopEngine
	t.Cleanup(func() { stopEngine = previous })
	stopEngine = func() error { return nil }
	keep := &AdminBgStopRequest{KeepKillSwitch: true}

	s, firewall := runningService(10 * time.Millisecond)
	response, err := s.Stop(context.Background(), keep)
	if err != nil || response.Message != "OK" || s.running.Load() {
		t.Fatalf("the engine was not stopped: %v %v", response, err)
	}
	time.Sleep(100 * time.Millisecond)
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("the app's own stop released the rule")
	}

	// a start under way
	s, firewall = runningService(10 * time.Millisecond)
	s.fullCore = false
	s.setRunning()
	s.fullStarts.Add(1)
	if _, err := s.Stop(context.Background(), keep); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if in, _, _ := firewall.counts(); !in {
		t.Fatal("the app's own stop of a start released the rule")
	}

	// the user had stopped already: their release goes on
	s, firewall = runningService(100 * time.Millisecond)
	if _, err := s.Stop(context.Background(), &AdminBgStopRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stop(context.Background(), keep); err != nil {
		t.Fatal(err)
	}
	waitReleased(t, firewall, "the app's own stop cancelled the user's")
}
