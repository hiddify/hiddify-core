package hcore

import (
	"context"
	"errors"
	"testing"

	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// A panic of a hot reload left the state where it was: STARTING, and no start was taken any more, or
// HOT_RELOADING for good.
func TestPanicInHotReloadLeavesNoStateBehind(t *testing.T) {
	_, states := setupOperationTest(t)
	request := &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))}

	// a reload of a stopped core starts it
	previous := newService
	t.Cleanup(func() { newService = previous })
	newService = func(context.Context, option.Options, <-chan struct{}) (*daemon.StartedService, error) { panic("a bug") }
	response, err := HotReload(static.BaseContext, request)
	newService = previous
	require.Error(t, err)
	require.Equal(t, CoreStates_STOPPED, response.CoreState)
	require.Equal(t, CoreStates_STOPPED, currentCoreState())
	waitStates(t, states, CoreStates_STARTING, CoreStates_STOPPED)

	// a reload of a running one: the core goes on
	_, err = StartService(static.BaseContext, request)
	require.NoError(t, err)
	static.lock.Lock()
	setCoreStatusIf(running, CoreStates_HOT_RELOADING, MessageType_EMPTY, "")
	response, err = hotReloadPanicked(errors.New("a bug"))
	static.lock.Unlock()
	require.Error(t, err)
	require.Contains(t, []CoreStates{CoreStates_WAITING, CoreStates_STARTED, CoreStates_NO_AVAILABLE_PROXIES}, response.CoreState)
	require.NotEqual(t, CoreStates_HOT_RELOADING, currentCoreState())
	require.True(t, startedService())
}
