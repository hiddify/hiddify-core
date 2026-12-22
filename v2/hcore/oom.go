package hcore

import (
	"context"
	"os"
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

// inNetworkExtension says whether this core runs in an iOS network extension. Being on iOS does
// not say so: the app's own process runs a core too, and in the iOS Simulator the connection's
// core runs there as well. The extension's platform interface knows.
func inNetworkExtension(ios bool, platform libbox.PlatformInterface) bool {
	return ios && platform != nil && platform.UnderNetworkExtension()
}

// inIOSSimulator says whether this is an iOS Simulator process. It runs no network extension, so
// the connection's core runs in the app's own process there, held to the extension's limits.
func inIOSSimulator(ios bool) bool {
	return ios && os.Getenv("SIMULATOR_DEVICE_NAME") != ""
}

// extensionLimits says whether the core runs under the iOS network extension's limits: in the
// extension, and in the simulator that stands in for it.
func extensionLimits(ios bool, platform libbox.PlatformInterface) bool {
	return inNetworkExtension(ios, platform) || inIOSSimulator(ios)
}

// memoryLimitEnabled says whether a start holds the Go heap to the memory limit: always in an iOS
// network extension, and in the simulator, whatever the app asks; never in another iOS process,
// which has no such limit to stay under; elsewhere unless the app disabled it.
func memoryLimitEnabled(ios, extension, disabled bool) bool {
	return extension || (!ios && !disabled)
}

// oomKillerEnabled says whether the core runs the OOM killer: in an iOS network extension, as
// sing-box for Apple does, always, and in the simulator. Its limit is the extension's 50 MB
// (libbox picks it when none is given), and it acts on it: KillerDisabled stays false. A variable
// for the tests.
var oomKillerEnabled = func() bool {
	return extensionLimits(C.IsIos, static.globalPlatformInterface)
}

var oomRecorder struct {
	sync.Mutex
	recorder *oomkiller.Recorder
}

// startOOMRecorder keeps the report of the run that ended out of memory, then starts recording
// this run's: after libbox.Setup, unless a recorder runs already. The recorder writes a draft
// which the next one turns into a report when it saw memory pressure: closeOOMRecorder removes
// it, so only a process that ended without Close leaves one.
func startOOMRecorder() {
	if !oomKillerEnabled() {
		return
	}
	if inIOSSimulator(C.IsIos) {
		// the process's footprint is the whole app's there: the core's share is what Go holds
		oomkiller.CountGoMemoryOnly()
	}
	oomRecorder.Lock()
	defer oomRecorder.Unlock()
	if oomRecorder.recorder != nil {
		return
	}
	// a draft of the previous run holds a reset or a memory pressure event when that run ended
	// under pressure: it becomes a report in oom_reports/
	libbox.PromoteOOMDraft()
	recorder := oomkiller.NewRecorder(libbox.OOMRecorderOptionsFor(func() *daemon.StartedService {
		return static.startedService.Load()
	}))
	recorder.Start()
	oomRecorder.recorder = recorder
}

// closeOOMRecorder ends the recording of a run that was stopped on purpose, as sing-box's
// CommandServer.Close does: it removes the draft. Without it every stopped tunnel that had once
// seen memory pressure was reported as out of memory at the next start (hiddify-app #3008). A
// closed recorder records no more, so the next Setup of this process starts a new one.
func closeOOMRecorder() error {
	oomRecorder.Lock()
	defer oomRecorder.Unlock()
	if oomRecorder.recorder == nil {
		return nil
	}
	err := oomRecorder.recorder.Close()
	oomRecorder.recorder = nil
	return err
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
	oomRecorder.Lock()
	defer oomRecorder.Unlock()
	if recorder := oomRecorder.recorder; recorder != nil {
		service.MustRegister[*oomkiller.Recorder](ctx, recorder)
	}
}
