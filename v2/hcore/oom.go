package hcore

import (
	"context"
	"sync"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/service/oomkiller"
	"github.com/sagernet/sing/service"
)

// The OOM killer of an iOS network extension, as sing-box for Apple runs it.
//
// iOS ends a network extension that uses more than 50 MB. Most of what grows with the traffic is
// outside the Go heap (the TUN stack's TCP buffers), so the Go memory limit alone does not hold
// it: the OOM killer watches the process's footprint and the system's memory pressure, holds the
// TUN stack's buffers back under pressure, and near the limit resets the network and frees
// memory instead of letting iOS end the whole tunnel. It also records what led there in
// oom_reports/, which the diagnostics zip carries. Hiddify ran without it (hiddify-app #2635,
// #2637: the extension ended about a minute after connecting, with nothing in its log).

// appVersion and appMarketingVersion name the build, so that an OOM report left by another
// build is not taken for this one's. Set before Setup (SetAppVersion).
var appVersion, appMarketingVersion string

// SetAppVersion tells the core the app's build (CFBundleVersion) and version
// (CFBundleShortVersionString).
func SetAppVersion(version, marketingVersion string) {
	appVersion, appMarketingVersion = version, marketingVersion
}

// oomKillerEnabled says whether the core runs the OOM killer: in an iOS network extension, as
// sing-box for Apple does, always. Its limit is the extension's 50 MB (libbox picks it when none
// is given), and it acts on it: KillerDisabled stays false.
func oomKillerEnabled() bool {
	return C.IsIos
}

var oomRecorder struct {
	once     sync.Once
	recorder *oomkiller.Recorder
}

// startOOMRecorder keeps the report of the run that ended out of memory, then starts recording
// this run's: once per process, after libbox.Setup.
func startOOMRecorder() {
	if !oomKillerEnabled() {
		return
	}
	oomRecorder.once.Do(func() {
		// a draft of the previous run holds a reset or a memory pressure event when that run
		// ended under pressure: it becomes a report in oom_reports/
		libbox.PromoteOOMDraft()
		recorder := oomkiller.NewRecorder(libbox.OOMRecorderOptionsFor(func() *daemon.StartedService {
			return static.startedService.Load()
		}))
		recorder.Start()
		oomRecorder.recorder = recorder
	})
}

// withOOMKiller gives a service's options the OOM killer of Setup, and its context the recorder,
// which the OOM killer service finds there.
func withOOMKiller(ctx context.Context, options *daemon.ServiceOptions) {
	enabled, killerDisabled, memoryLimit := libbox.OOMKillerOptions()
	if !enabled {
		return
	}
	options.OOMKillerEnabled = true
	options.OOMKillerDisabled = killerDisabled
	options.OOMMemoryLimit = memoryLimit
	if recorder := oomRecorder.recorder; recorder != nil {
		service.MustRegister[*oomkiller.Recorder](ctx, recorder)
	}
}
