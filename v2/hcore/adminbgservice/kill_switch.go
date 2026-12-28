package adminbgservice

import (
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/killswitch"
)

// The kill switch's firewall (see v2/killswitch) is kept by this service, which runs the core:
// a crash of the core is a crash of this process, and the rule outlives it. When the rule goes
// is decided here, by why the engine stops:
//
//   - a start, reload or restart sets the rule before the engine starts when the app's settings
//     have the kill switch and its firewall on, and removes it when they have either off;
//   - the user's stop (Stop without keep_kill_switch, whether an engine runs or not) removes it, a few
//     seconds later: a start that follows within them keeps it;
//   - the app's own stop (Stop with keep_kill_switch: cleaning up after a start it gave up on, or a
//     service that hung) keeps it: the user did not stop the VPN (hiddify-app #3106);
//   - ReleaseKillSwitch (the app, when the user turns the kill switch off while disconnected) and
//     `admin_bgservice killswitch release` remove it at once, as does uninstalling the service;
//   - the service itself stopped (launchctl bootout, systemctl stop, the service manager, an
//     update, shutdown, Exit, the AppImage's service ending with the app) removes it: with the
//     service gone nothing in Hiddify could remove it, and the computer stayed offline with no
//     Hiddify running (hiddify-app #2945);
//   - the app removed from the computer (app_removed.go) removes it, with the service itself;
//   - the app gone (watchOwner), a crash of the service or of the core, and a start that failed
//     keep it: the user did not stop the VPN, and the service comes back to answer the app.
//
// The rule is set before anything else of a start: Engage writes the state file first, so a
// service that starts again after a crash (systemd, launchd and Windows restart it) sets it again
// from the state file.

// userStopReleaseDelay is how long the rule stays after the user's stop: the app stops the engine
// before every connect too, and the start that follows within it keeps the rule in place.
const userStopReleaseDelay = 5 * time.Second

// userStopCloseLimit is how much longer the rule stays while the engine still closes after the
// user's stop: a close that hangs must not keep the computer offline.
const userStopCloseLimit = 10 * time.Second

// releaseRetryLimit is the longest wait between two tries to remove a rule that could not be removed: the
// first is after userStopReleaseDelay, and each next one takes twice as long.
const releaseRetryLimit = time.Minute

// killSwitchStatusAge is how long Status reuses a look at the system's firewall: the app asks for
// the status every two seconds, and on macOS a look runs pfctl.
const killSwitchStatusAge = 3 * time.Second

// killSwitchFirewall is the system's firewall (killswitch.Firewall; a fake in the tests).
type killSwitchFirewall interface {
	Engage(killswitch.Options) error
	Release() error
	Active() (bool, error)
	Saved() (killswitch.State, bool)
	SetReleasePending(bool) error
}

type killSwitchGuard struct {
	access   sync.Mutex
	firewall killSwitchFirewall
	delay    time.Duration
	// closeLimit is added to delay until the engine is closed (see userStopping).
	closeLimit time.Duration
	// closed says that the service is stopping: a start still under way must not set the rule again,
	// with no service left to remove it.
	closed bool
	// pending is the release after the user's stop, and generation tells a timer replaced since.
	pending    *time.Timer
	generation uint64
	// retryDelay is how long the last failed release waited for its next try, 0 after one that worked.
	retryDelay time.Duration
	// failure is why the last Engage failed, empty when it did not: Status reports it.
	failure atomic.Value

	checkAccess sync.Mutex
	checkedAt   time.Time
	checked     bool
	checkErr    error
}

func newKillSwitchGuard() *killSwitchGuard {
	return newKillSwitchGuardWith(killswitch.New(controlDataDir()), userStopReleaseDelay)
}

func newKillSwitchGuardWith(firewall killSwitchFirewall, delay time.Duration) *killSwitchGuard {
	guard := &killSwitchGuard{firewall: firewall, delay: delay, closeLimit: userStopCloseLimit}
	guard.failure.Store("")
	return guard
}

// killSwitchSettings is what the app's settings say of the kill switch.
type killSwitchSettings struct {
	firewall bool
	allowLAN bool
}

// killSwitchOf reads the app's settings as the core does, over the core's defaults; false when
// they cannot be read, and the rule then stays as it is.
func killSwitchOf(settingsJSON string) (killSwitchSettings, bool) {
	options := config.DefaultHiddifyOptions()
	if settingsJSON == "" {
		settingsJSON = "{}"
	}
	if err := json.Unmarshal([]byte(settingsJSON), options); err != nil {
		return killSwitchSettings{}, false
	}
	return killSwitchSettings{
		firewall: options.KillSwitch && options.KillSwitchFirewall,
		allowLAN: options.KillSwitchAllowLAN,
	}, true
}

// killSwitchOptions is what the rule lets out besides loopback, DHCP and neighbour discovery: the
// TUN and the core's sockets as the builder makes them (see config.TunAddresses), and the local
// network if allowed. The core runs in this process, whose program is the one that passes on
// Windows.
func killSwitchOptions(allowLAN bool) killswitch.Options {
	return killswitch.Options{
		AllowLAN:     allowLAN,
		TunAddresses: config.TunAddresses,
		TunInterface: config.KillSwitchTunName,
		Marks:        config.KillSwitchMarks,
		TunnelMark:   config.KillSwitchTunnelMark,
	}
}

// apply sets or removes the rule as a start, reload or restart with settingsJSON wants it.
// set tells that the rule was not there, or not so, before.
func (g *killSwitchGuard) apply(settingsJSON string) (set bool) {
	if g == nil {
		return false
	}
	settings, ok := killSwitchOf(settingsJSON)
	if !ok {
		log.Printf("admin_bgservice: kill switch: the settings cannot be read, the firewall stays as it is")
		return false
	}
	g.access.Lock()
	defer g.access.Unlock()
	if g.closed {
		return false
	}
	g.cancelPendingLocked()
	if !settings.firewall {
		g.releaseLocked("the kill switch or its firewall is off")
		return false
	}
	options := killSwitchOptions(settings.allowLAN)
	if g.inPlaceLocked(options) {
		return false
	}
	g.engageLocked(options)
	return g.failure.Load().(string) == ""
}

// inPlaceLocked says whether the rule is set with options already: a reload does not set it again.
func (g *killSwitchGuard) inPlaceLocked(options killswitch.Options) bool {
	state, found := g.firewall.Saved()
	if !found || !state.Engaged || state.ReleasePending || g.failure.Load().(string) != "" || !sameOptions(state.Options, options) {
		return false
	}
	active, err := g.firewall.Active()
	return err == nil && active
}

func sameOptions(a, b killswitch.Options) bool {
	return a.AllowLAN == b.AllowLAN && a.TunInterface == b.TunInterface && a.Executable == b.Executable &&
		a.TunnelMark == b.TunnelMark &&
		slices.Equal(a.TunAddresses, b.TunAddresses) && slices.Equal(a.Marks, b.Marks)
}

// engageLocked sets the rule. A rule that cannot be set does not stop the start: the VPN runs with
// its strict routes, and Status tells the app that the firewall is not in place.
func (g *killSwitchGuard) engageLocked(options killswitch.Options) {
	err := g.firewall.Engage(options)
	g.forgetCheck()
	if err != nil {
		g.failure.Store(err.Error())
		log.Printf("admin_bgservice: kill switch: the firewall could not be set: %v", err)
		return
	}
	g.failure.Store("")
	log.Printf("admin_bgservice: kill switch: the firewall blocks everything outside the tunnel (local network allowed: %v)", options.AllowLAN)
}

// releaseLocked removes the rule. It does so also without a state file: a rule whose file was lost
// (deleted, or the data folder moved) must still go when the user turns the kill switch off, and
// removing a rule that is not there is harmless.
func (g *killSwitchGuard) releaseLocked(reason string) error {
	g.failure.Store("")
	_, found := g.firewall.Saved()
	mayBeSet := found
	if !found {
		active, err := g.firewall.Active()
		if err == nil && !active {
			return nil
		}
		mayBeSet = err == nil // else the system has no such firewall, as a kernel without nftables
	}
	err := g.firewall.Release()
	g.forgetCheck()
	if err != nil {
		log.Printf("admin_bgservice: kill switch: the firewall could not be removed (%s): %v", reason, err)
		// The rule has to go, and nobody may ask again: with no VPN the computer is offline. Tried again
		// until it goes or a start wants it, by the next service when this one ends before.
		if mayBeSet {
			_ = g.firewall.SetReleasePending(true)
			if !g.closed {
				g.retryDelay = min(max(2*g.retryDelay, g.delay), releaseRetryLimit)
				g.releaseLaterLocked(g.retryDelay, reason)
			}
		}
		return err
	}
	g.retryDelay = 0
	log.Printf("admin_bgservice: kill switch: the firewall is removed: %s", reason)
	return nil
}

func (g *killSwitchGuard) cancelPendingLocked() {
	if g.pending == nil {
		return
	}
	g.pending.Stop()
	g.pending = nil
	g.generation++
	_ = g.firewall.SetReleasePending(false)
}

// userStopping is the user's stop before the engine is closed: the rule goes even if the close never
// returns. userStopped follows a close that does, and counts the delay from there.
func (g *killSwitchGuard) userStopping() {
	if g != nil {
		g.releaseAfter(g.delay + g.closeLimit)
	}
}

// userStopped removes the rule after userStopReleaseDelay, unless a start comes first. The state
// file says so meanwhile: a service that ends before (the computer shut down) removes the rule
// when it starts again.
func (g *killSwitchGuard) userStopped() {
	if g != nil {
		g.releaseAfter(g.delay)
	}
}

func (g *killSwitchGuard) releaseAfter(delay time.Duration) {
	g.access.Lock()
	defer g.access.Unlock()
	state, found := g.firewall.Saved()
	if !found || !state.Engaged {
		return
	}
	if g.pending != nil {
		// replaced, with the state file still saying that the rule goes
		g.pending.Stop()
		g.generation++
	}
	_ = g.firewall.SetReleasePending(true)
	g.releaseLaterLocked(delay, "the user stopped the VPN")
}

// releaseLaterLocked removes the rule after delay, unless it is cancelled (cancelPendingLocked) or
// replaced before.
func (g *killSwitchGuard) releaseLaterLocked(delay time.Duration, reason string) {
	generation := g.generation
	g.pending = time.AfterFunc(delay, func() {
		g.access.Lock()
		defer g.access.Unlock()
		if g.generation != generation {
			return
		}
		g.pending = nil
		g.generation++
		_ = g.releaseLocked(reason)
	})
}

// release removes the rule now: the user turned the kill switch off, or asked for it.
func (g *killSwitchGuard) release(reason string) error {
	if g == nil {
		return nil
	}
	g.access.Lock()
	defer g.access.Unlock()
	g.cancelPendingLocked()
	return g.releaseLocked(reason)
}

// shutDown removes the rule for good, as the service is stopping: no start sets it again.
func (g *killSwitchGuard) shutDown(reason string) {
	if g == nil {
		return
	}
	g.access.Lock()
	defer g.access.Unlock()
	g.closed = true
	g.cancelPendingLocked()
	_ = g.releaseLocked(reason)
}

// FinishKillSwitchRelease removes the rule of a service that was killed after the user's stop and
// before it removed it. Nothing starts the AppImage's service again to do it (see restore). The rule
// of a service that crashed stays.
func FinishKillSwitchRelease() {
	newKillSwitchGuard().finishRelease()
}

func (g *killSwitchGuard) finishRelease() {
	g.access.Lock()
	defer g.access.Unlock()
	if state, found := g.firewall.Saved(); found && state.ReleasePending {
		_ = g.releaseLocked("the user stopped the VPN before the service ended")
	}
}

// restore runs when the service starts: it sets the rule again from the state file a crash or a
// power loss left (a reboot clears the rule on Linux and macOS), or removes
// it when the user had stopped the VPN just before the service ended.
func (g *killSwitchGuard) restore() {
	if g == nil {
		return
	}
	g.access.Lock()
	defer g.access.Unlock()
	state, found := g.firewall.Saved()
	switch {
	case !found:
	case state.ReleasePending || !state.Engaged:
		_ = g.releaseLocked("the user stopped the VPN before the service ended")
	default:
		g.engageLocked(killSwitchOptions(state.Options.AllowLAN))
	}
}

// status is whether the rule is in place, and a line on it for the app. It never waits for a
// start: the look at the system's firewall is kept for killSwitchStatusAge.
func (g *killSwitchGuard) status() (bool, string) {
	if g == nil {
		return false, ""
	}
	active, err := g.check()
	failure := g.failure.Load().(string)
	state, found := g.firewall.Saved()
	switch {
	case err != nil:
		return false, fmt.Sprintf("the firewall could not be read: %v", err)
	case active && found && state.ReleasePending:
		return true, "blocking everything outside the tunnel until the stop completes"
	case active && found && state.Options.AllowLAN:
		return true, "blocking everything outside the tunnel, the local network allowed"
	case active:
		return true, "blocking everything outside the tunnel"
	case failure != "":
		return false, "not in place: " + failure
	case found && state.Engaged:
		return false, "not in place, though the kill switch set it: removed by someone else"
	}
	return false, ""
}

func (g *killSwitchGuard) check() (bool, error) {
	g.checkAccess.Lock()
	defer g.checkAccess.Unlock()
	if !g.checkedAt.IsZero() && time.Since(g.checkedAt) < killSwitchStatusAge {
		return g.checked, g.checkErr
	}
	g.checked, g.checkErr = g.firewall.Active()
	g.checkedAt = time.Now()
	return g.checked, g.checkErr
}

func (g *killSwitchGuard) forgetCheck() {
	g.checkAccess.Lock()
	g.checkedAt = time.Time{}
	g.checkAccess.Unlock()
}

// withKillSwitch adds the firewall's state to an answer of the service.
func (s *hiddifyAdminBG) withKillSwitch(response *AdminBgResponse) *AdminBgResponse {
	response.KillSwitchFirewall, response.KillSwitchDetail = s.killSwitch.status()
	return response
}
