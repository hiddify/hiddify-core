package hcore

import (
	"context"
	"testing"
	"time"

	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// A service start that a stop interrupted may answer with the error the interrupt caused
// (context canceled) instead of nil. That is a start given up, not a failed one: the core goes to
// STOPPED as cancelled, with no START_SERVICE alert, and the next start works.
func TestInterruptedStartAnsweringAnErrorIsCancelled(t *testing.T) {
	setupOperationTest(t)
	entered := make(chan struct{})
	previous := newService
	newService = func(ctx context.Context, options option.Options, stop <-chan struct{}) (*daemon.StartedService, error) {
		close(entered)
		<-stop
		return nil, context.Canceled
	}
	t.Cleanup(func() { newService = previous })

	ctx, cancel := context.WithCancel(static.BaseContext)
	defer cancel()
	type outcome struct {
		response *CoreInfoResponse
		err      error
	}
	started := make(chan outcome, 1)
	go func() {
		response, err := StartService(ctx, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- outcome{response, err}
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the start never reached the service")
	}
	cancel()
	out := <-started
	require.ErrorIs(t, out.err, context.Canceled)
	require.Equal(t, MessageType_INSTANCE_NOT_STARTED, out.response.MessageType, "a cancelled start, not a failed one")
	require.Equal(t, CoreStates_STOPPED, currentCoreState())

	// the same through a stop
	entered = make(chan struct{})
	go func() {
		response, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- outcome{response, err}
	}()
	<-entered
	_, err := Stop()
	require.NoError(t, err)
	out = <-started
	require.ErrorIs(t, out.err, errStopped)
	require.Equal(t, MessageType_INSTANCE_NOT_STARTED, out.response.MessageType)
	require.Equal(t, CoreStates_STOPPED, currentCoreState())
}
