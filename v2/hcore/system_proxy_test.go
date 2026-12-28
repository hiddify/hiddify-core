package hcore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/common/settings"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/stretchr/testify/require"
)

// The app asks once, right after the start, which returns before the first ping: it was told that the
// config wants no system proxy.
func TestTheDelegatedSystemProxyIsToldInEveryStateOfAnEngine(t *testing.T) {
	setupOperationTest(t)
	target := &config.SystemProxyTarget{Address: "127.0.0.1:2334"}
	recordDelegatedSystemProxy(target)
	t.Cleanup(func() { recordDelegatedSystemProxy(nil) })
	require.Nil(t, DelegatedSystemProxy(), "no engine")

	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: hotReloadSettings(t, freeTCPPort(t), "warn")[:1] +
		`"set-system-proxy":true,"delegate-system-proxy":true,` + hotReloadSettings(t, freeTCPPort(t), "warn")[1:]}, false)
	require.NoError(t, err)
	response, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", silentServer(t)))})
	require.NoError(t, err)
	require.Equal(t, CoreStates_WAITING, response.CoreState)
	require.NotNil(t, DelegatedSystemProxy(), "as the start returns")
	stopConnectivityWatcher()
	for _, state := range running {
		SetCoreStatus(state, MessageType_EMPTY, "")
		require.NotNil(t, DelegatedSystemProxy(), state.String())
	}
	_, err = Stop()
	require.NoError(t, err)
	require.Nil(t, DelegatedSystemProxy())
}

type fakeSystemProxy struct {
	set        bool // what the desktop points at
	enableErr  error
	disableErr error
	marked     func() bool
	markedAt   bool
}

func (p *fakeSystemProxy) IsEnabled() bool { return p.set }
func (p *fakeSystemProxy) Close() error    { return nil }
func (p *fakeSystemProxy) Enable() error {
	p.markedAt = p.marked()
	p.set = true // the first desktop, before the second one fails
	return p.enableErr
}
func (p *fakeSystemProxy) Disable() error {
	if p.disableErr == nil {
		p.set = false
	}
	return p.disableErr
}

func useFakeSystemProxy(t *testing.T) (*fakeSystemProxy, func() bool) {
	t.Helper()
	if !SystemProxyDelegationSupported() {
		t.Skip("the user's core sets no system proxy here")
	}
	previousPath, previousProxy := sWorkingPath, newSystemProxy
	sWorkingPath = t.TempDir()
	t.Cleanup(func() {
		systemProxyState.proxy = nil
		markUserSystemProxy("")
		sWorkingPath, newSystemProxy = previousPath, previousProxy
	})
	marker := filepath.Join(sWorkingPath, "data", "system-proxy.on")
	marked := func() bool {
		_, err := os.Stat(marker)
		return err == nil
	}
	proxy := &fakeSystemProxy{marked: marked}
	newSystemProxy = func(M.Socksaddr, bool) (settings.SystemProxy, error) { return proxy, nil }
	return proxy, marked
}

// A system proxy that could be set on one desktop only stayed there, pointing at a port that closed.
func TestASystemProxySetInPartIsTurnedOff(t *testing.T) {
	proxy, marked := useFakeSystemProxy(t)
	proxy.enableErr = errors.New("dbus-send failed")
	require.Error(t, EnableUserSystemProxy("127.0.0.1:12334", true))
	require.True(t, proxy.markedAt, "marked before it is set: the core may be killed meanwhile")
	require.False(t, proxy.set)
	require.False(t, marked())

	// neither can it be turned off: the next disable does it, or the next core by the marker
	proxy.disableErr = errors.New("no session bus")
	require.Error(t, EnableUserSystemProxy("127.0.0.1:12334", true))
	require.True(t, marked())
	proxy.disableErr = nil
	require.NoError(t, DisableUserSystemProxy())
	require.False(t, proxy.set)
	require.False(t, marked())
}

// A failed disable forgot the system proxy, which pointed at a closed port from then on.
func TestAFailedDisableOfTheSystemProxyIsTriedAgain(t *testing.T) {
	proxy, marked := useFakeSystemProxy(t)
	require.NoError(t, EnableUserSystemProxy("127.0.0.1:12334", true))
	require.True(t, marked())
	proxy.disableErr = errors.New("the session bus is going away")
	require.Error(t, DisableUserSystemProxy())
	require.True(t, marked())
	proxy.disableErr = nil
	require.NoError(t, DisableUserSystemProxy())
	require.False(t, marked())
	require.NoError(t, DisableUserSystemProxy())
}
