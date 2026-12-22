package hcore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/hiddify/hiddify-core/v2/config"
	service_manager "github.com/hiddify/hiddify-core/v2/service_manager"
	"github.com/sagernet/sing-box/experimental/libbox"
)

// HotReload waits for the outcome, unlike Start and Stop: on HOT_RELOAD_FAILED the caller has to
// restart the core to apply the config.
func (s *CoreService) HotReload(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	return HotReload(static.BaseContext, in)
}

// HotReload applies the request's config to the running core without restarting it, or starts
// the core when it is stopped. A request that builds the config the core already runs changes
// nothing, its state included. When the config cannot be hot reloaded (a TUN inbound or a
// setting outside outbounds/inbounds/DNS/route changed), HOT_RELOAD_FAILED is returned and the
// core keeps running unchanged: restart it to apply the config.
func HotReload(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	queue.Lock()
	ctx = withStopSignalLocked(ctx)
	result := enqueueLocked(operationStart, "hotreload", func() (coreResponse *CoreInfoResponse, err error) {
		defer config.DeferPanicToError("hotreload", func(recovered_err error) {
			coreResponse, err = hotReloadError(MessageType_UNEXPECTED_ERROR, recovered_err)
		})
		return hotReloadLocked(ctx, in)
	})
	queue.Unlock()
	return wait(result)
}

// hotReloadLocked is HotReload; static.lock must be held.
func hotReloadLocked(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	if err := contextErr(ctx); err != nil {
		return hotReloadError(MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", err))
	}
	switch currentCoreState() {
	case CoreStates_STOPPED:
		return startServiceLocked(ctx, in)
	case CoreStates_WAITING, CoreStates_STARTED, CoreStates_NO_AVAILABLE_PROXIES, CoreStates_HOT_RELOADING:
		response, err := hotReloadService(ctx, in)
		if err != nil {
			// config unchanged: restore whatever the current pings say
			setCoreStatusIf([]CoreStates{CoreStates_HOT_RELOADING}, static.connectedState(), MessageType_EMPTY, "")
			return response, err
		}
		// same as start: WAITING until the lowest-group pings decide STARTED / NO_AVAILABLE_PROXIES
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
func hotReloadService(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	in, err := loadLastStartRequestIfNeeded(in)
	if err != nil {
		return hotReloadError(MessageType_ERROR_BUILDING_CONFIG, err)
	}
	if static.HiddifyOptions == nil {
		return hotReloadError(MessageType_ERROR_BUILDING_CONFIG, errors.New("HiddifyOptions not initialized"))
	}
	if static.startedService.Load() == nil {
		return hotReloadError(MessageType_HOT_RELOAD_FAILED, errors.New("no running service to hot reload"))
	}
	if messageType, err := reloadRunning(ctx, in); err != nil {
		return hotReloadError(messageType, err)
	}
	return &CoreInfoResponse{CoreState: currentCoreState(), MessageType: MessageType_EMPTY}, nil
}

// reloadRunning applies the request's config to the running core. The state becomes HOT_RELOADING
// only once there is a change to apply; on failure the core keeps running unchanged.
// static.lock must be held.
func reloadRunning(ctx context.Context, in *StartRequest) (MessageType, error) {
	options, delegatedProxy, err := buildRunningConfig(ctx, in)
	if err != nil {
		return MessageType_ERROR_BUILDING_CONFIG, err
	}
	// extensions may change the config at start; apply them the same way
	if err := service_manager.OnMainServicePreStart(options); err != nil {
		return MessageType_ERROR_EXTENSION, err
	}
	key := runningConfigKey(ctx, options, delegatedProxy)
	if key != nil && bytes.Equal(key, appliedConfig) {
		// the request may still name another profile or path
		static.previousStartRequest = in
		saveLastStartRequest(in)
		Log(LogLevel_INFO, LogType_CORE, "hot reload: the config did not change")
		return MessageType_EMPTY, nil
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		return MessageType_ERROR_BUILDING_CONFIG, err
	}
	if err := contextErr(ctx); err != nil {
		return MessageType_HOT_RELOAD_FAILED, fmt.Errorf("hot reload cancelled: %w", err)
	}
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
	appliedConfig = nil
	result, err := static.startedService.Load().HotReload(serviceContext(ctx), options)
	engineApplied(err == nil)
	if err != nil {
		return MessageType_HOT_RELOAD_FAILED, err
	}
	appliedConfig = key
	recordDelegatedSystemProxy(delegatedProxy)
	rememberProxyDetails(options)
	static.previousStartRequest = in
	saveLastStartRequest(in)
	saveCurrentConfig(ctx, filepath.Join(sWorkingPath, "data/current-config.json"), *options)
	Log(LogLevel_INFO, LogType_CORE, fmt.Sprintf("hot reload: %+v", result))
	return MessageType_EMPTY, nil
}

// errTunChanged: the TUN cannot change in place, so the app restarts the core instead; expected,
// not an error.
var errTunChanged = errors.New("tun inbound has changed, hot reload can not be applied")

// hotReloadError reports a failed hot reload; the core keeps running unchanged.
func hotReloadError(messageType MessageType, err error) (*CoreInfoResponse, error) {
	level := LogLevel_ERROR
	if errors.Is(err, errTunChanged) {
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
