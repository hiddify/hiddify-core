package adminbgservice

import (
	"context"
	"testing"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// The kill switch turned on while connected: on a Mac the engine's connections to its servers are made again, as pf
// would let none of those pass that were there before the rule. A reload that finds the rule there leaves them.
func TestReloadThatSetsTheRule(t *testing.T) {
	previousReload, previousReset := reloadEngine, resetConnections
	t.Cleanup(func() { reloadEngine, resetConnections = previousReload, previousReset })
	var steps []string
	reloadEngine = func(context.Context, *adminbg.Options, libbox.PlatformInterface) error {
		steps = append(steps, "reload")
		return nil
	}
	resetConnections = func() { steps = append(steps, "reset") }
	guard := newKillSwitchGuardWith(&fakeFirewall{}, userStopReleaseDelay)
	require.True(t, guard.apply(`{"kill-switch":true,"kill-switch-firewall":true,"enable-tun":true}`))
	require.False(t, guard.apply(`{"kill-switch":true,"kill-switch-firewall":true,"enable-tun":true}`), "it is there")
	require.False(t, guard.apply(`{"kill-switch":false,"enable-tun":true}`), "removed")

	service := &hiddifyAdminBG{killSwitch: guard}
	options := &adminbg.Options{SettingsJSON: `{"kill-switch":true,"kill-switch-firewall":true,"enable-tun":true}`}
	require.NoError(t, service.reloadWith(t.Context(), options, "darwin"))
	require.Equal(t, []string{"reload", "reset"}, steps)
	require.NoError(t, service.reloadWith(t.Context(), options, "darwin"))
	require.Equal(t, []string{"reload", "reset", "reload"}, steps, "it is there")
	require.True(t, guard.releaseLocked("test") == nil)
	require.NoError(t, service.reloadWith(t.Context(), options, "linux"))
	require.Equal(t, []string{"reload", "reset", "reload", "reload"}, steps, "the rule knows the engine's sockets there")
}
