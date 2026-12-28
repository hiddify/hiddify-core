package hcore

import (
	"context"
	"runtime"
	"sync"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/common/settings"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
)

// A core running as root for a user (the admin_bgservice on Windows and Linux) cannot set that
// user's system proxy: the user's desktop session (D-Bus, Wayland) and registry are out of its
// reach. It runs its config without set_system_proxy and reports the address; the app then asks
// its own core, which runs as the user, to point the system proxy there.
var systemProxyState struct {
	access sync.Mutex
	// reported by the root core: where the config's system proxy pointed
	delegated *config.SystemProxyTarget
	// set by the user's core on the app's request
	proxy settings.SystemProxy
}

// newSystemProxy is the system proxy of this system's settings; a variable for the tests.
var newSystemProxy = func(server M.Socksaddr, supportSOCKS bool) (settings.SystemProxy, error) {
	return settings.NewSystemProxy(context.Background(), server, supportSOCKS, nil)
}

// takeDelegatedSystemProxy takes the system proxy out of options when this core delegates it, and
// returns where it pointed.
func takeDelegatedSystemProxy(options *option.Options, hopt *config.HiddifyOptions) *config.SystemProxyTarget {
	if hopt != nil && hopt.DelegateSystemProxy {
		return config.TakeSystemProxy(options)
	}
	return nil
}

// recordDelegatedSystemProxy records where the running config's system proxy points, once the
// engine runs it; a refused hot reload keeps the running config's.
func recordDelegatedSystemProxy(target *config.SystemProxyTarget) {
	systemProxyState.access.Lock()
	systemProxyState.delegated = target
	systemProxyState.access.Unlock()
}

// DelegatedSystemProxy is where the running config's system proxy points, for the user's core to
// set; nil when it has none, or when this core sets its own. The app asks once, right after the start,
// which returns before the first ping: an engine runs then as much as in STARTED (see
// cleanupStoppedEngine).
func DelegatedSystemProxy() *config.SystemProxyTarget {
	systemProxyState.access.Lock()
	defer systemProxyState.access.Unlock()
	if static.startedService.Load() == nil {
		return nil
	}
	return systemProxyState.delegated
}

// SystemProxyDelegationSupported reports whether a root core here hands the system proxy to the
// user's core. On macOS the root daemon sets it itself: networksetup applies to every user.
func SystemProxyDelegationSupported() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux"
}

func (s *CoreService) SetSystemProxyEnabled(ctx context.Context, in *SetSystemProxyEnabledRequest) (*hcommon.Response, error) {
	var err error
	if in.IsEnabled {
		err = EnableUserSystemProxy(in.Address, in.SupportSocks)
	} else {
		cleanupStoppedEngine()
		err = DisableUserSystemProxy()
	}
	if err != nil {
		return &hcommon.Response{Code: hcommon.ResponseCode_FAILED, Message: err.Error()}, nil
	}
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}

func (s *CoreService) GetSystemProxyStatus(ctx context.Context, empty *hcommon.Empty) (*SystemProxyStatus, error) {
	systemProxyState.access.Lock()
	defer systemProxyState.access.Unlock()
	proxy := systemProxyState.proxy
	return &SystemProxyStatus{
		Available: SystemProxyDelegationSupported(),
		Enabled:   proxy != nil && proxy.IsEnabled(),
	}, nil
}

// cleanupStoppedEngine undoes what an engine that shares this core's working dir left in the host
// when it stopped without undoing it: on Windows and Linux the app's own core is the library in
// the app, and a proxy-mode connection runs in a process of its own, which a crash or a kill ends
// before its inbound restores the system proxy. The app asks for this (a disable without an
// address) once that process has ended. Read before the disable below rewrites the marker with
// this core's own state; skipped while this core runs an engine, whose marker it is.
func cleanupStoppedEngine() {
	// only with no engine here at all: in WAITING, NO_AVAILABLE_PROXIES, HOT_RELOADING or
	// STOPPING an engine runs as much as in STARTED
	if static.startedService.Load() != nil || currentCoreState() != CoreStates_STOPPED {
		return
	}
	cleanupLeftovers()
}

// EnableUserSystemProxy points the system proxy of the user this core runs as at address.
func EnableUserSystemProxy(address string, supportSOCKS bool) error {
	if !SystemProxyDelegationSupported() {
		return E.New("set system proxy: not delegated on ", runtime.GOOS)
	}
	server := M.ParseSocksaddr(address)
	if !server.IsValid() {
		return E.New("set system proxy: invalid address ", address)
	}
	systemProxyState.access.Lock()
	defer systemProxyState.access.Unlock()
	if err := disableUserSystemProxyLocked(); err != nil {
		Log(LogLevel_WARNING, LogType_CORE, "turning off the system proxy set before: ", err.Error()) // replaced below
	}
	proxy, err := newSystemProxy(server, supportSOCKS)
	if err != nil {
		return E.Cause(err, "set system proxy")
	}
	// before Enable, which may set one desktop's proxy and fail at the next one's, or be killed half way
	systemProxyState.proxy = proxy
	markUserSystemProxy(server.String())
	if err := proxy.Enable(); err != nil {
		if disableErr := disableUserSystemProxyLocked(); disableErr != nil {
			Log(LogLevel_WARNING, LogType_CORE, "turning off a system proxy that was set in part: ", disableErr.Error())
		}
		return E.Cause(err, "set system proxy")
	}
	return nil
}

// DisableUserSystemProxy restores the system proxy EnableUserSystemProxy set, if any.
func DisableUserSystemProxy() error {
	systemProxyState.access.Lock()
	defer systemProxyState.access.Unlock()
	return disableUserSystemProxyLocked()
}

// disableUserSystemProxyLocked keeps the proxy and its marker when it can not turn it off: it points at
// a port that closes, so the next disable, or the next core (cleanupLeftovers), has to.
func disableUserSystemProxyLocked() error {
	proxy := systemProxyState.proxy
	if proxy == nil {
		return nil
	}
	if err := proxy.Disable(); err != nil {
		return err
	}
	systemProxyState.proxy = nil
	markUserSystemProxy("")
	_ = proxy.Close()
	return nil
}
