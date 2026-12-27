package adminbgservice

import (
	"context"
	"strings"
	"testing"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/sagernet/sing-box/experimental/libbox"
)

// A start that panicked after the engine came up left the engine running while the service said
// nothing runs (s.fullCore false): the service went on out of step with it. The panic is the
// start's error now, and what it half built is stopped.
func TestPanicInStartStopsWhatItBuilt(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	foregroundSecret = strings.Repeat("x", 64)
	t.Cleanup(func() { foregroundSecret = "" })

	engine := false
	previousApply, previousStop := applyEngine, stopEngine
	applyEngine = func(context.Context, *adminbg.Options, libbox.PlatformInterface) error {
		engine = true
		panic("bug after the engine started")
	}
	stopEngine = func() error {
		engine = false
		return nil
	}
	t.Cleanup(func() { applyEngine, stopEngine = previousApply, previousStop })

	s := &hiddifyAdminBG{}
	response, err := s.Start(context.Background(), &AdminBgStartRequest{ConfigContent: "{}"})
	if err == nil || !strings.Contains(err.Error(), "bug after the engine started") {
		t.Fatalf("the panic is not the start's error: %v", err)
	}
	if response == nil || response.Message != err.Error() {
		t.Fatalf("response %+v", response)
	}
	if engine {
		t.Fatal("the engine the start half built still runs")
	}
	if s.running.Load() || s.fullCore || s.box != nil || s.watching != nil {
		t.Fatal("the service is out of step after the panic")
	}
}
