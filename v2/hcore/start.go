package hcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/db"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	service_manager "github.com/hiddify/hiddify-core/v2/service_manager"
	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/service"
)

// Start queues a start of the core and answers at once with STARTING; the outcome is reported
// through CoreInfoListener. The core is started only once it is disconnected: ALREADY_STARTED
// when it is started or will be, INSTANCE_NOT_STOPPED while it is stopping.
func (s *CoreService) Start(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	return startInBackground(in), nil
}

func (s *CoreService) StartService(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	return startInBackground(in), nil
}

func startInBackground(in *StartRequest) *CoreInfoResponse {
	queue.Lock()
	defer queue.Unlock()
	if startingLocked() {
		return &CoreInfoResponse{
			CoreState:   currentCoreState(),
			MessageType: MessageType_ALREADY_STARTED,
			Message:     "instance already started",
		}
	}
	if queue.pending > 0 || currentCoreState() != CoreStates_STOPPED {
		return &CoreInfoResponse{
			CoreState:   currentCoreState(),
			MessageType: MessageType_INSTANCE_NOT_STOPPED,
			Message:     "the core can be started only once it is stopped",
		}
	}
	queueStartLocked(static.BaseContext, in)
	return &CoreInfoResponse{CoreState: CoreStates_STARTING, MessageType: MessageType_EMPTY}
}

func Start(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	return StartService(ctx, in)
}

// StartService starts the core after the operations queued before it, and returns the outcome.
func StartService(ctx context.Context, in *StartRequest) (*CoreInfoResponse, error) {
	queue.Lock()
	result := queueStartLocked(ctx, in)
	queue.Unlock()
	return wait(result)
}

// queueStartLocked queues a start that a stop called after it cancels; queue must be locked.
func queueStartLocked(ctx context.Context, in *StartRequest) <-chan operationResult {
	ctx = withStopSignalLocked(ctx)
	hopt := static.settings() // of the call: others may be sent, for another profile, before its turn
	return enqueueLocked(operationStart, "start", func() (*CoreInfoResponse, error) {
		if err := contextErr(ctx); err != nil {
			return cancelledStart(err)
		}
		return startServiceLocked(ctx, in, hopt)
	})
}

// cancelledStart reports a start given up because its context is done; the core stays STOPPED.
// For a stop, nothing is published: the stop that follows reports STOPPING and STOPPED.
func cancelledStart(err error) (*CoreInfoResponse, error) {
	Log(LogLevel_WARNING, LogType_CORE, "start cancelled: ", err.Error())
	if errors.Is(err, errStopped) {
		// the stop that gave this start up already reports STOPPING and then STOPPED
		stateMu.Lock()
		if currentCoreState() == CoreStates_STARTING {
			setCoreState(CoreStates_STOPPED)
		}
		stateMu.Unlock()
		return &CoreInfoResponse{CoreState: CoreStates_STOPPED, MessageType: MessageType_INSTANCE_NOT_STARTED, Message: "start cancelled"}, err
	}
	return SetCoreStatus(CoreStates_STOPPED, MessageType_INSTANCE_NOT_STARTED, "start cancelled"), err
}

// newService is NewService; a variable for the tests.
var newService = NewService

// currentProfileName is the name of the profile the core was last started with. It is what
// SystemInfo.current_profile reports; kept in memory so status readers never hit the database
// and never show a stale name after a profile switch.
var currentProfileName atomic.Value

func CurrentProfileName() string {
	if v, ok := currentProfileName.Load().(string); ok {
		return v
	}
	return ""
}

func saveLastStartRequest(in *StartRequest) error {
	if in.ConfigContent == "" && in.ConfigPath == "" {
		return nil
	}
	currentProfileName.Store(in.ConfigName)
	settings := db.GetTable[hcommon.AppSettings]()
	return settings.UpdateInsert(
		&hcommon.AppSettings{
			Id:    "lastStartRequestPath",
			Value: workingRelative(in.ConfigPath),
		},
		&hcommon.AppSettings{
			Id:    "lastStartRequestContent",
			Value: lastStartContent(in),
		},
		&hcommon.AppSettings{
			Id:    "lastStartRequestName",
			Value: in.ConfigName,
		},
		// a start without a request (Android's tile, shortcut and always-on, an iOS on-demand
		// start) runs with the user's memory limit setting too, not with the limit always on
		&hcommon.AppSettings{
			Id:    "lastStartRequestDisableMemoryLimit",
			Value: in.DisableMemoryLimit,
		},
	)
}

// workingRelative is path relative to the working directory when it is inside it: the directory
// can move (iOS moved it out of Library/Caches), and a start without a request (always-on, an
// on-demand start) then found the saved absolute path gone and could not start.
func workingRelative(path string) string {
	if sWorkingPath == "" || !filepath.IsAbs(path) {
		return path
	}
	if relative, err := filepath.Rel(sWorkingPath, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return relative
	}
	return path
}

// inWorkingDir is the saved path as a path to read: a relative one is in the working directory.
// An absolute one saved before (see workingRelative) that is gone and was in a folder named as
// the working directory is looked for in the working directory, where it moved.
func inWorkingDir(path string) string {
	if path == "" || sWorkingPath == "" {
		return path
	}
	if !filepath.IsAbs(path) {
		return filepath.Join(sWorkingPath, path)
	}
	if _, err := os.Stat(path); err == nil {
		return path
	}
	marker := string(filepath.Separator) + filepath.Base(sWorkingPath) + string(filepath.Separator)
	if index := strings.LastIndex(path, marker); index >= 0 {
		moved := filepath.Join(sWorkingPath, path[index+len(marker):])
		if _, err := os.Stat(moved); err == nil {
			return moved
		}
	}
	return path
}

func loadLastStartRequestIfNeeded(in *StartRequest) (*StartRequest, error) {
	if in != nil && (in.ConfigContent != "" || in.ConfigPath != "") {
		return in, nil
	}
	settings := db.GetTable[hcommon.AppSettings]()
	lastPath, err := settings.Get("lastStartRequestPath")
	if err != nil {
		return nil, err
	}
	lastContent, err := settings.Get("lastStartRequestContent")
	if err != nil {
		return nil, err
	}

	lastName, err := settings.Get("lastStartRequestName")
	if err != nil {
		return nil, err
	}
	request := &StartRequest{
		ConfigPath:    inWorkingDir(lastPath.Value.(string)),
		ConfigContent: lastContent.Value.(string),
		ConfigName:    lastName.Value.(string),
	}
	// saved since; a request saved before has the limit on, as these starts had
	if disable, err := settings.Get("lastStartRequestDisableMemoryLimit"); err == nil {
		request.DisableMemoryLimit, _ = disable.Value.(bool)
	}
	return request, nil
}

// startServiceLocked starts the core with the settings hopt; static.lock must be held.
func startServiceLocked(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (coreResponse *CoreInfoResponse, err error) {
	if currentCoreState() != CoreStates_STOPPED {
		// return errorWrapper(MessageType_ALREADY_STARTED, fmt.Errorf("instance already started"))
		return &CoreInfoResponse{
			CoreState:   currentCoreState(),
			MessageType: MessageType_ALREADY_STARTED,
			Message:     "instance already started",
		}, nil
	}
	watch := newStopwatch("start")
	SetCoreStatus(CoreStates_STARTING, MessageType_EMPTY, "")

	in, err = loadLastStartRequestIfNeeded(in)
	if err != nil {
		return errorWrapper(MessageType_ERROR_BUILDING_CONFIG, err)
	}

	static.previousStartRequest = in

	if hopt == nil {
		return errorWrapper(
			MessageType_ERROR_BUILDING_CONFIG,
			errors.New("HiddifyOptions not initialized"),
		)
	}

	watch.step("loading the request")
	requestKey := startRequestKey(in, hopt)
	options, delegatedProxy, err := buildRunningConfig(ctx, in, hopt)
	if err != nil {
		return errorWrapper(MessageType_ERROR_BUILDING_CONFIG, err)
	}
	watch.step("building the config")
	if err := contextErr(ctx); err != nil {
		return cancelledStart(err)
	}
	saveLastStartRequest(in)

	Log(LogLevel_DEBUG, LogType_CORE, "Main Service pre start")
	if err := service_manager.OnMainServicePreStart(options); err != nil {
		return errorWrapper(MessageType_ERROR_EXTENSION, err)
	}
	watch.step("extensions pre start")
	if err := contextErr(ctx); err != nil {
		return cancelledStart(err)
	}
	// what was asked for, before the engine or the auto-redirect fallback changes it
	key := runningConfigKey(ctx, options, delegatedProxy)
	currentBuildConfigPath := filepath.Join(sWorkingPath, "data/current-config.json")
	Log(LogLevel_DEBUG, LogType_CORE, "Saving config to ", currentBuildConfigPath)

	saveCurrentConfig(ctx, currentBuildConfigPath, *options)
	if static.debug.Load() && !protectedRun() {
		pout, err := options.MarshalJSONContext(ctx)
		if err != nil {
			return errorWrapper(MessageType_ERROR_BUILDING_CONFIG, err)
		}
		Log(LogLevel_INFO, LogType_CORE, "Current Config is:\n", string(pout))
	}
	watch.step("saving the config")
	ctx = libbox.FromContext(ctx, static.globalPlatformInterface)
	if static.globalPlatformInterface != nil {
		platformWrapper := libbox.WrapPlatformInterface(static.globalPlatformInterface)
		service.MustRegister[adapter.PlatformInterface](ctx, platformWrapper)
		// } else {
		// 	service.MustRegister[adapter.PlatformInterface](ctx, (*adapter.PlatformInterface)nil)
	}
	Log(LogLevel_DEBUG, LogType_CORE, "Stating Service with delay ?", in.DelayStart)
	if in.DelayStart {
		sleepContext(ctx, 1000*time.Millisecond)
	}
	if err := contextErr(ctx); err != nil {
		return cancelledStart(err)
	}
	watch.step("preparing the platform and the delay")
	libbox.SetMemoryLimit(memoryLimitEnabled(C.IsIos, extensionLimits(C.IsIos, static.globalPlatformInterface), in.DisableMemoryLimit))
	startMemoryLog()
	routerMode := hopt.RouterMode
	if routerMode {
		prepareRouterHost()
	}
	engineApplying(options)
	interrupt, releaseInterrupt := startInterrupt(ctx)
	defer releaseInterrupt()
	instance, err := newService(serviceContext(ctx), *options, interrupt)
	watch.step("starting the service")
	if err != nil && contextErr(ctx) == nil && config.AutoRedirectFailed(options, err) {
		if routerMode {
			// no router without auto_redirect: the plain TUN breaks the network behind it
			err = config.RouterModeError(err)
		} else {
			// the system lacks nftables, iptables or the nfqueue module: the TUN works without
			// auto_redirect, as it did before, so build the config again and start it once more
			Log(LogLevel_WARNING, LogType_CORE, "auto-redirect is not available here, starting the TUN without it: ", err.Error())
			if options, delegatedProxy, err = buildRunningConfig(ctx, in, hopt); err == nil {
				// a raw config comes back as it was
				config.DropAutoRedirect(options)
				saveCurrentConfig(ctx, currentBuildConfigPath, *options)
				engineApplying(options)
				instance, err = newService(serviceContext(ctx), *options, interrupt)
				watch.step("starting the service without auto-redirect")
			}
		}
	}
	if errors.Is(err, errStartAbandoned) {
		// the stop that asked it goes on; the service left behind closes when its start ends, so
		// the marker stays for what it may have set in the host meanwhile
		if routerMode {
			restoreRouterHost()
		}
		watch.done("left behind: " + err.Error())
		// what interrupted it: a stop, or the caller's context
		reason := contextErr(ctx)
		if reason == nil {
			reason = errStopped
		}
		return cancelledStart(fmt.Errorf("%w: %w", reason, err))
	}
	if reason := contextErr(ctx); reason != nil {
		// interrupted while the service was starting (a stop, or the caller's context): a start
		// given up, whatever the service answered. sing-box answers an interrupted start with nil
		// (a service that is not started) or with the error the interrupt caused (context
		// canceled); that error is no failure of the start to alert about.
		if instance != nil {
			if closeErr := closeService(instance); closeErr != nil {
				Log(LogLevel_ERROR, LogType_CORE, "closing cancelled service: ", closeErr.Error())
			} else {
				engineClosed()
			}
		} else {
			engineClosed() // NewService closed what it started
		}
		restoreRouterHost()
		if err != nil {
			watch.done("cancelled: " + err.Error())
		} else {
			watch.done("cancelled")
		}
		return cancelledStart(reason)
	}
	if err != nil {
		if routerMode {
			restoreRouterHost()
		}
		engineClosed() // NewService closed what it started
		watch.done("failed: " + err.Error())
		return errorWrapper(MessageType_START_SERVICE, err)
	}
	static.startedService.Store(instance)
	appliedConfig, appliedRequest = key, requestKey
	beat() // the heartbeat of this run starts with it (heartbeat.go)
	engineApplied(true)
	rememberProxyDetails(options)
	recordDelegatedSystemProxy(delegatedProxy)
	watchEgressRouting(static.Box(), options)
	if static.debug.Load() {
		dumpGoroutinesToFile(fmt.Sprint(sWorkingPath, "/data/goroutine-start.log"))
	}
	for inb := range options.Inbounds {
		if opts, ok := options.Inbounds[inb].Options.(option.SocksInboundOptions); ok {
			static.ListenPort = opts.ListenPort
		}
	}
	// Publish WAITING so CoreInfoListener leaves STARTING; the connectivity watcher only
	// moves among WAITING/STARTED/NO_AVAILABLE_PROXIES and cannot leave STARTING itself.
	response, ok := setCoreStatusIf([]CoreStates{CoreStates_STARTING}, CoreStates_WAITING, MessageType_EMPTY, "")
	if !ok {
		// a stop called meanwhile has already reported STOPPING; it closes the service
		return &CoreInfoResponse{CoreState: currentCoreState(), MessageType: MessageType_INSTANCE_NOT_STARTED, Message: "start cancelled"}, errStopped
	}
	startConnectivityWatcher()
	watch.done("core is up (WAITING for a ping)")
	return response, nil
}
