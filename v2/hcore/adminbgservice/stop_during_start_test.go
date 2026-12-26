package adminbgservice

import (
	"context"
	"strings"
	"testing"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/sagernet/sing-box/experimental/libbox"
)

// A start that hangs (an engine deadlocked in its start) held the service's lock, and the app's
// Stop, the service manager's stop and the kill switch's rule waited behind it for good, with the
// computer offline. Stop now makes the start give up, and it is the user's stop: the rule goes.
func TestStopInterruptsAHungStart(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	foregroundSecret = strings.Repeat("x", 64)
	t.Cleanup(func() { foregroundSecret = "" })

	entered := make(chan struct{})
	previous := applyEngine
	applyEngine = func(cancel context.Context, _ *adminbg.Options, _ libbox.PlatformInterface) error {
		close(entered)
		<-cancel.Done() // hung wherever nothing else listens; only the cancel ends it
		return cancel.Err()
	}
	t.Cleanup(func() { applyEngine = previous })

	guard, firewall := newTestGuard(50 * time.Millisecond)
	s := &hiddifyAdminBG{killSwitch: guard}
	started := make(chan error, 1)
	go func() {
		_, err := s.Start(context.Background(), &AdminBgStartRequest{ConfigContent: "{}", SettingsJson: killSwitchOn})
		started <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the start never reached the engine")
	}

	stopped := make(chan *AdminBgResponse, 1)
	go func() {
		response, _ := s.Stop(context.Background(), &hcommon.Empty{})
		stopped <- response
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop waited for the hung start")
	}
	if err := <-started; err == nil {
		t.Fatal("the cancelled start reported success")
	}
	if s.running.Load() {
		t.Fatal("the service reports an engine after the cancelled start")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		in, _, releases := firewall.counts()
		if !in && releases > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the kill switch's rule stayed after the user's stop of a start")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// a start called after the stop is not cancelled by it
	applyEngine = func(cancel context.Context, _ *adminbg.Options, _ libbox.PlatformInterface) error {
		return cancel.Err()
	}
	if _, err := s.Start(context.Background(), &AdminBgStartRequest{ConfigContent: "{}", SettingsJson: killSwitchOff}); err != nil {
		t.Fatalf("a start after the stop: %v", err)
	}
	s.mutex.Lock()
	s.fullCore = false // the fake started nothing to stop
	s.setRunning()
	s.mutex.Unlock()
}
