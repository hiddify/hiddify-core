package hcore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A caller's context done gives the start up while the service starts, as a stop does: the root
// VPN service cancels its start that way, and its stop waited for a start that hung, for good.
// The core it would have started does not live on that context.
func TestStartGivesUpWhenItsContextIsDone(t *testing.T) {
	setupOperationTest(t)
	stuck := newStuckService()
	withStuckStarts(t, stuck)
	previousGrace := startInterruptGrace
	startInterruptGrace = 300 * time.Millisecond
	t.Cleanup(func() { startInterruptGrace = previousGrace })

	ctx, cancel := context.WithCancel(static.BaseContext)
	defer cancel()
	started := make(chan error, 1)
	go func() {
		_, err := StartService(ctx, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- err
	}()
	waitStuck(t, stuck, started)
	cancel()
	select {
	case err := <-started:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("the start did not give up when its context was done")
	}
	require.Equal(t, CoreStates_STOPPED, currentCoreState())
	require.False(t, startedService())
}

// The service a start made outlives the start's context.
func TestStartedServiceOutlivesTheStartContext(t *testing.T) {
	mixedPort, _ := setupOperationTest(t)
	ctx, cancel := context.WithCancel(static.BaseContext)
	_, err := StartService(ctx, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.NoError(t, err)
	cancel()
	time.Sleep(200 * time.Millisecond)
	require.True(t, startedService())
	require.NoError(t, static.Context().Err(), "the core's context ended with the start's")
	require.True(t, listening(mixedPort))
}
