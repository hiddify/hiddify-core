package hcore

import (
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/stretchr/testify/require"
)

type panicService struct{}

func (panicService) Name() string { return "panics" }
func (panicService) Start(stage adapter.StartStage, _ *adapter.Scope) error {
	if stage == adapter.StartStateStart {
		var outbounds map[string]int
		outbounds["x"] = 1 // a bug in a box's start
	}
	return nil
}
func (panicService) Close() error { return nil }

// Since the service starts in a goroutine of its own (ad9e4290), a panic in the box's start was
// out of runOperation's reach and ended the process. It fails the start again, with its stack, the
// core is STOPPED, and the next start works.
func TestPanicInTheBoxStartFailsTheStart(t *testing.T) {
	mixedPort, _ := setupOperationTest(t)
	previous := extraServices
	extraServices = func() []adapter.LifecycleService { return append(previous(), panicService{}) }
	response, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	extraServices = previous
	require.Error(t, err)
	require.Contains(t, err.Error(), "assignment to entry in nil map")
	require.Contains(t, err.Error(), "panicService", "the stack of the panic")
	require.Equal(t, CoreStates_STOPPED, response.CoreState)
	require.Equal(t, CoreStates_STOPPED, currentCoreState())
	require.False(t, startedService())

	response, err = StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.NoError(t, err)
	require.Contains(t, running, response.CoreState)
	require.True(t, listening(mixedPort))
}
