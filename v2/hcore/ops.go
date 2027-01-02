package hcore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
)

// Start, stop, restart and hot reload run one at a time, in the order they were called, on a
// background queue: a start never runs before an earlier stop has completed. The gRPC calls
// answer at once (STARTING, STOPPING) and the outcome is reported through CoreInfoListener; the
// Go functions (StartService, Stop, ...) wait for their turn and return the outcome.

type operationKind int

const (
	operationStart operationKind = iota // start, restart, hot reload: the core ends up started
	operationStop
)

type operationResult struct {
	response *CoreInfoResponse
	err      error
}

var queue struct {
	sync.Mutex
	last     <-chan struct{} // closed once the latest queued operation is done
	pending  int             // operations queued or running
	lastKind operationKind
	stop     chan struct{} // closed by a stop, for the operations queued before it
}

// coreState mirrors static.CoreState for reads outside static.lock.
var coreState atomic.Int32

func init() {
	done := make(chan struct{})
	close(done)
	queue.last = done
	queue.stop = make(chan struct{})
}

func currentCoreState() CoreStates {
	return CoreStates(coreState.Load())
}

// enqueueLocked runs run with static.lock held, after every operation queued before it; queue
// must be locked. The result channel receives the outcome.
func enqueueLocked(kind operationKind, name string, run func() (*CoreInfoResponse, error)) <-chan operationResult {
	previous := queue.last
	queuedAt := time.Now()
	done := make(chan struct{})
	queue.last = done
	queue.pending++
	queue.lastKind = kind
	result := make(chan operationResult, 1)
	go func() {
		defer close(done)
		<-previous
		if waited := time.Since(queuedAt); waited > 50*time.Millisecond {
			reportTiming(fmt.Sprintf("%s waited %dms in the queue for the operations before it", name, waited.Milliseconds()))
		}
		response, err := runOperation(name, kind, run)
		queue.Lock()
		queue.pending--
		queue.Unlock()
		result <- operationResult{response, err}
	}()
	return result
}

func runOperation(name string, kind operationKind, run func() (*CoreInfoResponse, error)) (response *CoreInfoResponse, err error) {
	static.lock.Lock()
	defer static.lock.Unlock()
	// an operation that does not end holds up every one after it: write down where it is (hang.go)
	defer watchOperation(name, kind)()
	defer config.DeferPanicToError(name, func(recovered error) {
		response, err = errorWrapper(MessageType_UNEXPECTED_ERROR, recovered)
	})
	return run()
}

func wait(result <-chan operationResult) (*CoreInfoResponse, error) {
	outcome := <-result
	return outcome.response, outcome.err
}

// signalStopLocked makes every operation queued before it give up at its next check, so a stop
// does not wait for a start to complete only to undo it; queue must be locked.
func signalStopLocked() {
	close(queue.stop)
	queue.stop = make(chan struct{})
}

// CancelStart makes the start, restart or hot reload queued or running now give up, as a stop
// does, without queueing a stop. A platform that stops by closing the core calls it first: its
// close waits for the start to return, and without the signal the start was never asked to.
func CancelStart() {
	queue.Lock()
	defer queue.Unlock()
	signalStopLocked()
}

// startingLocked reports whether the core is started or will be once the queue is done; queue
// must be locked.
func startingLocked() bool {
	if queue.pending > 0 {
		return queue.lastKind == operationStart
	}
	switch currentCoreState() {
	case CoreStates_STARTING, CoreStates_WAITING, CoreStates_STARTED, CoreStates_NO_AVAILABLE_PROXIES, CoreStates_HOT_RELOADING:
		return true
	}
	return false
}

type stopSignalKey struct{}

// withStopSignal makes ctx give up once the current stop signal is (see contextErr); queue must
// be locked.
func withStopSignalLocked(ctx context.Context) context.Context {
	return context.WithValue(ctx, stopSignalKey{}, (<-chan struct{})(queue.stop))
}

// stopSignal is what closes once a stop wants the operation running with ctx to give up; nil when
// nothing will.
func stopSignal(ctx context.Context) <-chan struct{} {
	stop, _ := ctx.Value(stopSignalKey{}).(<-chan struct{})
	return stop
}

// serviceContext is ctx without the stop signal and without its cancellation, for what outlives
// the operation: the core. A caller's ctx done ends the start (see startInterrupt), not the core
// it started.
func serviceContext(ctx context.Context) context.Context {
	return context.WithValue(context.WithoutCancel(ctx), stopSignalKey{}, nil)
}

// startInterrupt closes once the operation running with ctx should give up while the service
// starts: a stop (stopSignal) or ctx done, the two things contextErr checks between the steps.
// Without ctx done, a caller that cancelled its start (the root VPN service's Stop) waited for the
// whole service start, however long it hung. release ends the watch; nil when nothing will close.
func startInterrupt(ctx context.Context) (interrupt <-chan struct{}, release func()) {
	stop := stopSignal(ctx)
	if ctx.Done() == nil {
		return stop, func() {}
	}
	closed := make(chan struct{})
	var once sync.Once
	fire := func() { once.Do(func() { close(closed) }) }
	unregister := context.AfterFunc(ctx, fire)
	done := make(chan struct{})
	if stop != nil {
		go func() {
			select {
			case <-stop:
				fire()
			case <-done:
			}
		}()
	}
	return closed, func() {
		unregister()
		close(done)
	}
}

// untilStopped is ctx that is also done, with the cause errStopped, once a stop wants the operation running
// with it to give up: for the work of packages that know only contexts. release ends the watch.
func untilStopped(ctx context.Context) (stoppable context.Context, release func()) {
	stop := stopSignal(ctx)
	if stop == nil {
		return ctx, func() {}
	}
	stoppable, cancel := context.WithCancelCause(ctx)
	go func() {
		select {
		case <-stop:
			cancel(errStopped)
		case <-stoppable.Done():
		}
	}()
	return stoppable, func() { cancel(nil) }
}

var errStopped = errors.New("stop requested")

// contextErr reports why the operation running with ctx should give up; nil while it goes on.
func contextErr(ctx context.Context) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	if stop, _ := ctx.Value(stopSignalKey{}).(<-chan struct{}); stop != nil {
		select {
		case <-stop:
			return errStopped
		default:
		}
	}
	return nil
}

// sleepContext waits for d, returning early once the operation running with ctx should give up.
func sleepContext(ctx context.Context, d time.Duration) {
	stop, _ := ctx.Value(stopSignalKey{}).(<-chan struct{})
	select {
	case <-ctx.Done():
	case <-stop:
	case <-time.After(d):
	}
}
