package hcore

import (
	"fmt"
	"sync"
	"testing"

	"github.com/hiddify/hiddify-core/v2/db"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/stretchr/testify/require"
)

func sendSettings(t *testing.T, settings string, keep bool) error {
	t.Helper()
	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: settings}, keep)
	return err
}

// The app sends settings with every check of a profile, also while another one connects: that start read
// the defaults, or the other profile's settings.
func TestAStartKeepsTheSettingsItWasCalledWith(t *testing.T) {
	mixedPort, _ := setupOperationTest(t)
	// taken, so that a start with these settings can not listen there
	other := silentServer(t)

	static.lock.Lock() // an operation before it
	queue.Lock()
	result := queueStartLocked(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	queue.Unlock()
	require.NoError(t, sendSettings(t, hotReloadSettings(t, other, "warn"), false))
	static.lock.Unlock()
	_, err := wait(result)
	require.NoError(t, err)
	require.True(t, listening(mixedPort), "the settings of the start, not those sent after it")
}

// Run with -race: settings are sent while cores start and profiles are read.
func TestSettingsAreReadWhole(t *testing.T) {
	setupOperationTest(t)
	sent := hotReloadSettings(t, freeTCPPort(t), "warn")
	done := make(chan struct{})
	var senders sync.WaitGroup
	senders.Add(1)
	go func() {
		defer senders.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			_ = sendSettings(t, sent, false)
			settings := static.settings()
			if settings.MixedPort == 12334 {
				t.Error("the defaults are seen in the middle of a change")
				return
			}
		}
	}()
	for i := 0; i < 5; i++ {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		require.NoError(t, err)
		_, err = HotReload(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-b", 1080+i))})
		require.NoError(t, err)
		_, err = Stop()
		require.NoError(t, err)
	}
	close(done)
	senders.Wait()
}

// Building a config fills in some of the settings: its own copy of them.
func TestABuildLeavesTheSettingsAlone(t *testing.T) {
	setupOperationTest(t)
	before := *static.HiddifyOptions.Load()
	_, err := BuildConfig(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.NoError(t, err)
	require.Equal(t, before, *static.HiddifyOptions.Load())
	require.Empty(t, before.ConnectionTestUrls)
}

// Settings that do not read took the place of the good ones, with the defaults, for good.
func TestSettingsThatDoNotReadChangeNothing(t *testing.T) {
	setupOperationTest(t)
	kept := func() string {
		value, err := db.GetTable[hcommon.AppSettings]().Get("HiddifySettingsJson")
		require.NoError(t, err)
		return value.Value.(string)
	}
	good := fmt.Sprintf(`{"enable-tun":true,"mixed-port":%d,"log-level":"warn"}`, freeTCPPort(t))
	require.NoError(t, sendSettings(t, good, true))
	for _, bad := range []string{`{"enable-tun":"yes","mixed-port":1}`, `{"enable-tun":`} {
		require.Error(t, sendSettings(t, bad, true), bad)
		require.Equal(t, good, kept(), bad)
		require.True(t, static.settings().EnableTun, bad)
		require.NotEqual(t, uint16(1), static.settings().MixedPort, bad)
	}

	// kept by another version: what does not read is its default, the rest is the user's
	require.NoError(t, db.GetTable[hcommon.AppSettings]().UpdateInsert(&hcommon.AppSettings{
		Id: "HiddifySettingsJson", Value: `{"log-level":7,"enable-tun":true}`,
	}))
	dir := sWorkingPath
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	require.True(t, static.settings().EnableTun)
}
