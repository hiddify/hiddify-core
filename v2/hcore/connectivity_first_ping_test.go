package hcore

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/common/monitoring"
)

// The first ping is shown at once: a waiting core does not let the burst settle first.
func TestFirstPingIsShownAtOnce(t *testing.T) {
	probe, before := probeConnectivity, currentCoreState()
	var answered atomic.Bool
	probeConnectivity = func(*HiddifyInstance) CoreStates {
		if answered.Load() {
			return CoreStates_STARTED
		}
		return CoreStates_WAITING
	}
	SetCoreStatus(CoreStates_WAITING, MessageType_EMPTY, "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	changes := make(chan monitoring.GroupEvent, 8)
	t.Cleanup(func() {
		cancel()
		<-done
		probeConnectivity = probe
		SetCoreStatus(before, MessageType_EMPTY, "")
	})
	go func() {
		defer close(done)
		(&HiddifyInstance{}).followConnectivity(ctx, changes)
	}()
	changes <- monitoring.GroupEvent{} // one without an answer, just before
	time.Sleep(50 * time.Millisecond)
	answered.Store(true)
	started := time.Now()
	changes <- monitoring.GroupEvent{}
	for currentCoreState() != CoreStates_STARTED {
		if time.Since(started) > connectivitySettle/2 {
			t.Fatal("the first ping waited")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
