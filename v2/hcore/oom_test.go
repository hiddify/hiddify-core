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
