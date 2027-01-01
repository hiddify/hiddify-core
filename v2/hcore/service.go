package hcore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/panel"

	box "github.com/sagernet/sing-box"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/urltest"
	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/experimental/clashapi"
	"github.com/sagernet/sing-box/experimental/clashapi/trafficontrol"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
)

// startInterruptGrace is how long a start may go on once a stop asked it to give up. A variable
// for the tests.
var startInterruptGrace = 5 * time.Second

// errStartAbandoned: the start did not give up when a stop asked it to, and was left behind.
var errStartAbandoned = errors.New("the start did not give up when the stop asked it to")

// extraServices are the services every core runs beside its config's; tests add their own.
var extraServices = func() []adapter.LifecycleService {
	return []adapter.LifecycleService{&hiddifyMainServiceManager{}}
}

// NewService creates the service and starts it. Once [stop] closes, the start in progress is
// interrupted, so a stop does not wait for a slow start (a download, a handshake) to finish; nil when
// nothing stops it.
//
// A start that still has not returned startInterruptGrace after the stop is stuck somewhere that does
// not listen (hiddify-app#2688), and the operations run one at a time: waiting for it held up the
// stop and every start after it, until the app was killed. So it is left behind: it is reported as
// hung (hang.go), NewService returns errStartAbandoned, and the service it makes is closed when its
// start ends, if ever. It is a service of its own, so nothing it does reaches the next one; what it
// holds meanwhile (a port) makes the next start fail with that error instead of waiting.
func NewService(ctx context.Context, options option.Options, stop <-chan struct{}) (*daemon.StartedService, error) {
	if stop == nil {
		return buildService(ctx, options, nil, nil)
	}
	type outcome struct {
		instance *daemon.StartedService
		err      error
	}
	var created atomic.Pointer[daemon.StartedService]
	var abandoned atomic.Bool
	result := make(chan outcome, 1)
	go func() {
		// the start runs here, not in the operation's goroutine, whose recover (runOperation) a panic
		// here never reached: since the start moved here (ad9e4290), a panic in the config check or
		// in the box's start ended the whole process instead of failing the start with its stack.
		// It is the start's error again, and what it built is closed.
		defer config.DeferPanicToError("start/service", func(err error) {
			if instance := created.Load(); instance != nil {
				closeService(instance)
			}
			result <- outcome{nil, err}
		})
		instance, err := buildService(ctx, options, &created, &abandoned)
		result <- outcome{instance, err}
	}()
	select {
	case out := <-result:
		return out.instance, out.err
	case <-stop:
	}
	// the instance only becomes interruptible once it is created, so keep asking until the start
	// has given up
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	grace := time.NewTimer(startInterruptGrace)
	defer grace.Stop()
	for {
		if instance := created.Load(); instance != nil {
			instance.InterruptStart()
		}
		select {
		case out := <-result:
			return out.instance, out.err
		case <-ticker.C:
		case <-grace.C:
			reportHang(fmt.Sprintf("it did not give up %s after a stop asked it to, and is left behind", startInterruptGrace), true)
			abandoned.Store(true)
			go func() {
				// still interrupted, should it get as far as a start it can give up
				ticker := time.NewTicker(50 * time.Millisecond)
				defer ticker.Stop()
				var out outcome
			wait:
				for {
					if instance := created.Load(); instance != nil {
						instance.InterruptStart()
					}
					select {
					case out = <-result:
						break wait
					case <-ticker.C:
					}
				}
				Log(LogLevel_WARNING, LogType_CORE, "the start left behind has ended")
				if out.instance != nil {
					closeService(out.instance)
				}
			}()
			return nil, errStartAbandoned
		}
	}
}

// buildService creates the service, stores it in created (when given) as soon as it can be
// interrupted, and starts it, unless abandoned (when given) is set by then: a start left behind
// before that never starts its service.
func buildService(ctx context.Context, options option.Options, created *atomic.Pointer[daemon.StartedService], abandoned *atomic.Bool) (*daemon.StartedService, error) {
	// ctx = filemanager.WithDefault(ctx, sWorkingPath, sTempPath, sUserID, sGroupID)
	ctx = config.WithoutPrograms(ctx) // here, as every config passes: built, raw, tunnel service, reload
	logInterface := LogInterface{}
	var instance *daemon.StartedService
	bopts := daemon.ServiceOptions{
		Context:     ctx,
		Debug:       static.debug.Load(),
		LogMaxLines: 100,
		// Options:           *options,
		Handler: &logInterface,
		ExtraServices: append(extraServices(), panel.NewMeter(func() context.Context {
			return instance.Instance().Context()
		}, func(err error) {
			Log(LogLevel_WARNING, LogType_CORE, "panel: ", err.Error())
		})),
	}
	withOOMKiller(ctx, &bopts)
	watch := newStopwatch("start/service")
	// no check of the config before: it makes every outbound once, only to close it, and the start
	// itself fails with the same error
	instance = daemon.NewStartedService(bopts)
	if created != nil {
		created.Store(instance)
	}

	content, err := json.MarshalContext(ctx, options)
	if err != nil {
		closeService(instance)
		return nil, err
	}
	watch.step("encoding the config")
	if abandoned != nil && abandoned.Load() {
		closeService(instance)
		return nil, errStartAbandoned
	}
	if err := instance.StartOrReloadService(ctx, unsafe.String(unsafe.SliceData(content), len(content)), nil); err != nil {
		closeService(instance)
		return nil, err
	}
	watch.step("starting the inbounds, outbounds and services")
	return instance, nil
}

// closeService stops ss and ends its observer goroutines. CloseService alone
// stops only the box and leaves five goroutines running for every service built.
func closeService(ss *daemon.StartedService) error {
	watch := newStopwatch("stop/service")
	// a close that takes long is the thing to look at: show what every goroutine is waiting for
	slow := time.AfterFunc(3*time.Second, func() {
		const name = "data/goroutine-stop-slow.log"
		// no step (the hang report has to name the last one done), and without the working directory,
		// whose path has the user's name on a desktop
		logTiming("stop/service: closing takes more than 3s, goroutines dumped to " + name)
		dumpGoroutinesToFile(filepath.Join(sWorkingPath, name))
	})
	defer slow.Stop()
	err := ss.CloseService()
	watch.step("closing the box (inbounds, outbounds, services)")
	ss.Close()
	watch.step("ending the observers")
	return err
}

func (h *HiddifyInstance) UrlTestHistory() *urltest.HistoryStorage {

	ins := h.Instance()
	if ins == nil {
		return nil
	}
	return ins.UrlTestHistory()
}

func (h *HiddifyInstance) Box() *box.Box {
	ins := h.Instance()
	if ins == nil {
		return nil
	}
	return ins.Box()
}

// running is the box and context of the running service, both from the same service, or nils:
// a stop or restart between two separate reads gave one without the other.
func (h *HiddifyInstance) running() (*box.Box, context.Context) {
	ins := h.Instance()
	if ins == nil || ins.Box() == nil || ins.Context() == nil {
		return nil, nil
	}
	return ins.Box(), ins.Context()
}

func (h *HiddifyInstance) Instance() *daemon.Instance {
	ss := h.startedService.Load()
	if ss == nil {
		return nil
	}
	return ss.Instance()

}

func (h *HiddifyInstance) Context() context.Context {
	ins := h.Instance()
	if ins == nil {
		return nil
	}
	return ins.Context()
}

func (h *HiddifyInstance) TrafficManager() *trafficontrol.Manager {
	if ctx := h.Context(); ctx != nil {
		if s, ok := service.FromContext[adapter.ClashServer](ctx).(*clashapi.Server); ok {
			return s.TrafficManager()
		}
	}
	return nil
}
