package hcore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/service/oomkiller"
)

// A stopped run that had seen memory pressure is no OOM report at the next start (#3008).
func TestCloseDropsOOMDraft(t *testing.T) {
	dir := t.TempDir()
	if err := libbox.Setup(libbox.SetupOptions{BasePath: dir, WorkingPath: dir, TempPath: dir}); err != nil {
		t.Fatal(err)
	}
	enabled := oomKillerEnabled
	oomKillerEnabled = func() bool { return true }
	t.Cleanup(func() {
		closeOOMRecorder()
		oomKillerEnabled = enabled
	})
	draft := filepath.Join(dir, oomkiller.DraftDirectoryName)

	for run := range 2 {
		startOOMRecorder()
		// writes the draft, with a snapshot event, which makes it worth a report
		if err := oomRecorder.recorder.WriteReport(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(draft); err != nil {
			t.Fatalf("run %d: no draft: %v", run, err)
		}
		Close(SetupMode_GRPC_BACKGROUND)
		if _, err := os.Stat(draft); !os.IsNotExist(err) {
			t.Fatalf("run %d: the draft of a stopped run is left: %v", run, err)
		}
	}
}

type networkExtensionPlatform struct {
	libbox.PlatformInterface
	extension bool
}

func (p networkExtensionPlatform) UnderNetworkExtension() bool { return p.extension }

// The simulator stands in for the extension: the same limits, though it has no extension.
func TestMemoryLimitsInIOSSimulator(t *testing.T) {
	t.Setenv("SIMULATOR_DEVICE_NAME", "iPhone")
	if !extensionLimits(true, nil) {
		t.Error("the simulator is not held to the extension's limits")
	}
	if extensionLimits(false, nil) {
		t.Error("another system is held to them for the variable alone")
	}
	t.Setenv("SIMULATOR_DEVICE_NAME", "")
	if extensionLimits(true, nil) {
		t.Error("the app's own process on a device is held to them")
	}
}

// Only the iOS network extension has the OOM killer and the memory limit: not the app's own
// process, which runs the connection too in the iOS Simulator.
func TestMemoryLimitsOnlyInIOSNetworkExtension(t *testing.T) {
	extension := networkExtensionPlatform{extension: true}
	if !inNetworkExtension(true, extension) {
		t.Error("the iOS network extension is not seen as one")
	}
	if inNetworkExtension(true, nil) || inNetworkExtension(true, networkExtensionPlatform{}) || inNetworkExtension(false, extension) {
		t.Error("a process that is no iOS network extension is seen as one")
	}
	if !memoryLimitEnabled(true, true, true) {
		t.Error("the extension lets the app disable its limit")
	}
	if memoryLimitEnabled(true, false, false) {
		t.Error("the app's own process on iOS is limited")
	}
	if !memoryLimitEnabled(false, false, false) || memoryLimitEnabled(false, false, true) {
		t.Error("elsewhere the app's setting is not followed")
	}
}
