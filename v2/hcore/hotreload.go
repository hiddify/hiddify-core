package hcore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hiddify/hiddify-core/v2/config"
	service_manager "github.com/hiddify/hiddify-core/v2/service_manager"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/hiddify/redact"
)

// HotReload waits for the outcome, unlike Start and Stop: on HOT_RELOAD_FAILED the caller has to
// restart the core to apply the config.
func (s *CoreService) HotReload(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	return HotReload(static.BaseContext, in)
}

// HotReload applies the request's config to the running core without restarting it, or starts
// the core when it is stopped. A request that builds the config the core already runs changes
// nothing, its state included. When the config cannot be hot reloaded (a TUN inbound or a
// setting outside outbounds/inbounds/DNS/route changed), or needs more memory than an iOS VPN has, HOT_RELOAD_FAILED is returned and the
// core keeps running unchanged: restart it to apply the config.
func HotReload(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	queue.Lock()
	ctx = withStopSignalLocked(ctx)
	hopt := static.settings()
	result := enqueueLocked(operationStart, "hotreload", func() (coreResponse *CoreInfoResponse, err error) {
		defer config.DeferPanicToError("hotreload", func(recovered_err error) {
			coreResponse, err = hotReloadPanicked(recovered_err)
		})
		return hotReloadLocked(ctx, in, hopt)
	})
	queue.Unlock()
	return wait(result)
}

// hotReloadPanicked moves the core out of the state a panic left it in; static.lock must be held.
func hotReloadPanicked(err error) (*CoreInfoResponse, error) {
	if currentCoreState() == CoreStates_STARTING { // the core was stopped, and this was its start
		return errorWrapper(MessageType_UNEXPECTED_ERROR, err)
	}
	setCoreStatusIf([]CoreStates{CoreStates_HOT_RELOADING}, static.connectedState(), MessageType_EMPTY, "")
	return hotReloadError(MessageType_UNEXPECTED_ERROR, err)
}

// hotReloadLocked is HotReload; static.lock must be held.
func hotReloadLocked(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (*CoreInfoResponse, error) {
	if err := contextErr(ctx); err != nil {
		return hotReloadError(MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", err))
	}
	switch currentCoreState() {
	case CoreStates_STOPPED:
		return startServiceLocked(ctx, in, hopt)
	case CoreStates_WAITING, CoreStates_STARTED, CoreStates_NO_AVAILABLE_PROXIES, CoreStates_HOT_RELOADING:
		if needsRoomToReload(in) {
			if !asksWhatRuns(in, hopt) {
				return hotReloadError(MessageType_HOT_RELOAD_FAILED, errNoRoomToReload)
			}
			// an update of a long subscription that brought nothing new: a restart would only close
			// every connection. The request may still name the profile anew
			if request, err := loadLastStartRequestIfNeeded(in); err == nil {
				static.previousStartRequest = request
				saveLastStartRequest(request)
			}
			setCoreStatusIf([]CoreStates{CoreStates_HOT_RELOADING}, static.connectedState(), MessageType_EMPTY, "")
			Log(LogLevel_INFO, LogType_CORE, "hot reload: neither the profile nor the settings changed")
			return &CoreInfoResponse{CoreState: currentCoreState(), MessageType: MessageType_EMPTY}, nil
		}
		response, err := hotReloadService(ctx, in, hopt)
		if err != nil {
			// config unchanged: restore whatever the current pings say
			setCoreStatusIf([]CoreStates{CoreStates_HOT_RELOADING}, static.connectedState(), MessageType_EMPTY, "")
			return response, err
		}
		// same as start: WAITING until the lowest-group pings decide STARTED / NO_AVAILABLE_PROXIES
		syncPanelPage()
		if response, ok := setCoreStatusIf([]CoreStates{CoreStates_HOT_RELOADING}, CoreStates_WAITING, MessageType_EMPTY, ""); ok {
			startConnectivityWatcher()
			return response, nil
		}
		return &CoreInfoResponse{CoreState: currentCoreState(), MessageType: MessageType_EMPTY}, nil
	default:
		return hotReloadError(MessageType_HOT_RELOAD_FAILED, fmt.Errorf("core is %s", currentCoreState()))
	}
}

// hotReloadService applies the request's config to the running core without restarting it (see
// box.HotReload for what can change). On failure the core keeps running unchanged and
// HOT_RELOAD_FAILED (or ERROR_BUILDING_CONFIG) is returned.
func hotReloadService(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (*CoreInfoResponse, error) {
	in, err := loadLastStartRequestIfNeeded(in)
	if err != nil {
		return hotReloadError(MessageType_ERROR_BUILDING_CONFIG, err)
	}
	if hopt == nil {
		return hotReloadError(MessageType_ERROR_BUILDING_CONFIG, errors.New("HiddifyOptions not initialized"))
	}
	if static.startedService.Load() == nil {
		return hotReloadError(MessageType_HOT_RELOAD_FAILED, errors.New("no running service to hot reload"))
	}
	if messageType, err := reloadRunning(ctx, in, hopt); err != nil {
		return hotReloadError(messageType, err)
	}
	return &CoreInfoResponse{CoreState: currentCoreState(), MessageType: MessageType_EMPTY}, nil
}

// reloadRunning applies the request's config to the running core. The state becomes HOT_RELOADING
// only once there is a change to apply; on failure the core keeps running unchanged.
// static.lock must be held.
func reloadRunning(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (_ MessageType, err error) {
	// building a config hides its values instead of those of the one that runs, which goes on until the
	// new one is applied, and for good when it is not: both are hidden meanwhile
	hidden := redact.Current()
	defer func() {
		if err != nil {
			err = redact.Error(err)
			redact.Set(hidden)
		}
	}()
	watch := newStopwatch("hotreload") // a hang report names the last step
	requestKey := startRequestKey(in, hopt)
	options, delegatedProxy, err := buildRunningConfig(ctx, in, hopt)
	if reason := contextErr(ctx); reason != nil { // also why the build failed
		return MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", reason)
	}
	if err != nil {
		return MessageType_ERROR_BUILDING_CONFIG, err
	}
	watch.step("building the config")
	newHidden := redact.Current()
	redact.Set(redact.Join(hidden, newHidden))
	// extensions may change the config at start; apply them the same way
	if err := service_manager.OnMainServicePreStart(options); err != nil {
		return MessageType_ERROR_EXTENSION, err
	}
	key := runningConfigKey(ctx, options, delegatedProxy)
	if err := contextErr(ctx); err != nil {
		return MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", err)
	}
	watch.step("comparing it with the running one")
	if key != nil && bytes.Equal(key, appliedConfig) {
		redact.Set(newHidden)
		appliedRequest = requestKey
		// the request may still name another profile or path
		static.previousStartRequest = in
		saveLastStartRequest(in)
		Log(LogLevel_INFO, LogType_CORE, "hot reload: the config did not change")
		return MessageType_EMPTY, nil
	}
	// read before the check, which may rewrite an option: a start reads them from the same config
	rememberDetails := proxyDetailsToRemember(options)
	if err := libbox.CheckConfigOptions(options); err != nil {
		return MessageType_ERROR_BUILDING_CONFIG, err
	}
	if err := contextErr(ctx); err != nil {
		return MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", err)
	}
	watch.step("checking the config")
	tunChanged, err := static.startedService.Load().IsTunChanged(ctx, options)
	if err != nil {
		return MessageType_HOT_RELOAD_FAILED, err
	}
	if tunChanged {
		return MessageType_HOT_RELOAD_FAILED, errTunChanged
	}
	// last point to give up: once applied, the reload is kept and recorded below
	if err := contextErr(ctx); err != nil {
		return MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", err)
	}
	setCoreStatusIf(running, CoreStates_HOT_RELOADING, MessageType_EMPTY, "")
	engineApplying(options)
	// a reload that fails part way leaves neither config whole
	appliedConfig, appliedRequest = nil, nil
	hidden = redact.Current()
	result, err := static.startedService.Load().HotReload(serviceContext(ctx), options)
	engineApplied(err == nil)
	watch.step("applying the config")
	if err != nil {
		return MessageType_HOT_RELOAD_FAILED, err
	}
	redact.Set(newHidden)
	appliedConfig, appliedRequest = key, requestKey
	recordDelegatedSystemProxy(delegatedProxy)
	rememberDetails()
	static.previousStartRequest = in
	saveLastStartRequest(in)
	saveCurrentConfig(ctx, filepath.Join(sWorkingPath, "data/current-config.json"), *options)
	Log(LogLevel_INFO, LogType_CORE, fmt.Sprintf("hot reload: %+v", result))
	return MessageType_EMPTY, nil
}

// errTunChanged: the TUN cannot change in place, so the app restarts the core instead; expected,
// not an error.
var errTunChanged = errors.New("tun inbound has changed, hot reload can not be applied")

// errNoRoomToReload: the app restarts the core instead; expected, not an error.
var errNoRoomToReload = errors.New("not enough memory for the old and the new profile at once, hot reload can not be applied")

// longProfile is the size of a profile's file from which a reload of it needs the memory of a second
// one: a few hundred proxies.
const longProfile = 128 << 10

// needsRoomToReload says that a hot reload could pass the memory limit of an iOS VPN, which the system
// then ends. A hot reload builds the new config while the old one runs, and keeps both until it is
// applied: a switch from a profile with Psiphon to 1,500 proxies went over 50 MB. A restart closes the
// old one first. Changes to a profile of normal length are reloaded, without closing connections.
func needsRoomToReload(in *StartRequest) bool {
	if !oomKillerEnabled() {
		return false
	}
	running := static.previousStartRequest
	if in == nil || running == nil {
		return false
	}
	if in.ConfigPath != "" && in.ConfigPath != running.ConfigPath {
		return true
	}
	if len(in.ConfigContent) >= longProfile {
		return true
	}
	info, err := os.Stat(running.ConfigPath)
	return err == nil && info.Size() >= longProfile
}

// hotReloadError reports a failed hot reload; the core keeps running unchanged.
func hotReloadError(messageType MessageType, err error) (*CoreInfoResponse, error) {
	err = redact.Error(err)
	level := LogLevel_ERROR
	if errors.Is(err, errTunChanged) || errors.Is(err, errNoRoomToReload) || errors.Is(err, errStopped) {
		level = LogLevel_INFO
	}
	Log(level, LogType_CORE, "hot reload: ", err.Error())
	state := currentCoreState()
	if state == CoreStates_HOT_RELOADING {
		state = static.connectedState()
	}
	return &CoreInfoResponse{
		CoreState:   state,
		MessageType: messageType,
		Message:     err.Error(),
	}, err
}
