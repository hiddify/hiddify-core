package hcore

import (
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/hiddify/redact"
	"github.com/sagernet/sing-box/log"
)

// errorWrapper stops the core for err and reports it once, as state. It reported it twice: first
// as UNEXPECTED_ERROR (StopAndAlert), then as state, and a listener took the first, so every
// failed start read as an unexpected error, whatever its kind.
func errorWrapper(state MessageType, err error) (*CoreInfoResponse, error) {
	err = redact.Error(err)
	Log(LogLevel_FATAL, LogType_CORE, err.Error())
	return StopAndAlert(state, err.Error()), err
}

// StopAndAlert stops the core and tells why. It changes the core's state and closes its service,
// so it runs only inside an operation (static.lock held): from anywhere else it would race a
// start that is about to store its service, which then runs with the state STOPPED. STOPPED is
// told once the service is closed: told before, the app could start again while it closed.
func StopAndAlert(msgType MessageType, message string) *CoreInfoResponse {
	stopConnectivityWatcher()
	ss := static.startedService.Swap(nil)
	heartbeatStopped() // the core stops itself, and says why: not an unclean end
	if ss != nil {
		if err := closeService(ss); err == nil {
			engineClosed()
		}
	}
	// router mode's forwarding goes back, as after a stop: a start that failed or panicked after
	// prepareRouterHost left the host forwarding with no router running (a no-op when unchanged)
	restoreRouterHost()
	restoreEgressForwarding()
	response := SetCoreStatus(CoreStates_STOPPED, msgType, message)
	tellCoreStopped(msgType, message)
	return response
}

// Close stops the core and its gRPC server: the end of the run on purpose. The stop runs in the
// operation queue, which recovers a panic in it; a panic here comes after it, so it is only
// returned.
func Close(mode SetupMode) (err error) {
	defer config.DeferPanicToError("close", func(recovered error) {
		Log(LogLevel_FATAL, LogType_CORE, recovered.Error())
		err = recovered
	})
	log.Debug("[Service] Closing")

	_, err = Stop()
	// the run was stopped, not ended for memory. Before the gRPC server closes: iOS gives a
	// stopping extension little time
	if oomErr := closeOOMRecorder(); oomErr != nil {
		Log(LogLevel_WARNING, LogType_CORE, "removing the OOM draft: ", oomErr.Error())
	}
	// a system proxy this core set for a root core's engine (SetSystemProxyEnabled) goes with it
	if proxyErr := DisableUserSystemProxy(); proxyErr != nil {
		Log(LogLevel_WARNING, LogType_CORE, "restoring the system proxy: ", proxyErr.Error())
	}
	CloseGrpcServer(mode)

	return err
}

// func (s *CoreService) Status(ctx context.Context, empty *hcommon.Empty) (*CoreInfoResponse, error) {
// 	return Status()
// }
