package hcore

import (
	"context"
	"fmt"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
)

// stoppable are the states a stop moves to STOPPING.
var stoppable = append([]CoreStates{CoreStates_STARTING, CoreStates_HOT_RELOADING}, running...)

// Stop queues a stop of the core and answers at once with STOPPING (or ALREADY_STOPPED when the
// core is stopped or will be); the outcome is reported through CoreInfoListener.
func (s *CoreService) Stop(ctx context.Context, empty *hcommon.Empty) (*CoreInfoResponse, error) {
	queue.Lock()
	defer queue.Unlock()
	if !startingLocked() {
		return &CoreInfoResponse{CoreState: currentCoreState(), MessageType: MessageType_ALREADY_STOPPED}, nil
	}
	queueStopLocked()
	// disconnecting shows at once, not when the queue reaches the stop
	setCoreStatusIf(stoppable, CoreStates_STOPPING, MessageType_EMPTY, "")
	return &CoreInfoResponse{CoreState: CoreStates_STOPPING, MessageType: MessageType_EMPTY}, nil
}

// Stop stops the core after the operations queued before it, and returns the outcome. A start
// queued before it gives up instead of completing to be stopped.
//
// The process often ends after it (the iOS and Android VPN, the engine of a desktop): what a start saves
// beside it is on the disk by then. The status says STOPPED before that.
func Stop() (*CoreInfoResponse, error) {
	defer lastStart.wait()
	queue.Lock()
	result := queueStopLocked()
	// disconnecting shows at once, not when the queue reaches the stop
	setCoreStatusIf(stoppable, CoreStates_STOPPING, MessageType_EMPTY, "")
	queue.Unlock()
	return wait(result)
}

// queueStopLocked queues a stop; queue must be locked.
func queueStopLocked() <-chan operationResult {
	signalStopLocked()
	return enqueueLocked(operationStop, "stop", stopLocked)
}

// stopLocked stops the core; static.lock must be held.
func stopLocked() (*CoreInfoResponse, error) {
	watch := newStopwatch("stop")
	stopConnectivityWatcher()
	watch.step("ending the connectivity watcher")
	// started with the config of this run, and writes to the database of its working directory
	config.StopTLSEngineCheck()
	// the next run may be on another network: this run's speeds show as from an earlier one
	cacheSpeedTests()
	// already reported when the stop was called, unless a restart runs it
	setCoreStatusIf(stoppable, CoreStates_STOPPING, MessageType_EMPTY, "")
	// taken out first: what reads the service (streams, commands) stops using it while it closes
	ss := static.startedService.Swap(nil)
	if ss == nil {
		return SetCoreStatus(CoreStates_STOPPED, MessageType_ALREADY_STOPPED, ""), nil
	}
	heartbeatStopped() // a stop asked for: not an end to report at the next start

	err := closeService(ss)
	watch.step("closing the service")
	// router mode's forwarding goes back to what it was, once nothing routes through the TUN
	restoreRouterHost()
	restoreEgressForwarding()
	if err != nil {
		// The service is closed all the same, but what its box set in the host may not be undone:
		// a system proxy it failed to disable kept pointing at its closed port, and the marker went
		// with the stop, so nothing restored it (hiddify-app#2721). The marker stays, for the cleanup
		// of the next core (or of the app's own core, once this engine's process has ended).
		Log(LogLevel_WARNING, LogType_CORE, "closing the service: ", err.Error())
		dumpGoroutinesToFile(fmt.Sprint(sWorkingPath, "/data/goroutine-stop.log"))
	} else {
		engineClosed()
	}
	watch.done("core is stopped")

	return SetCoreStatus(CoreStates_STOPPED, MessageType_EMPTY, ""), nil
}
