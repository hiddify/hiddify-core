package hcore

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// A subscription server, or a filter before it, that took the connection and sent nothing held the core
// for good.
func TestStandaloneDownloadEnds(t *testing.T) {
	previous := standaloneDownloadLimit
	standaloneDownloadLimit = 50 * time.Millisecond
	t.Cleanup(func() { standaloneDownloadLimit = previous })
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	done := make(chan error, 1)
	go func() {
		_, err := readConfigContent(t.Context(), server.URL)
		done <- err
	}()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the download does not end")
	}
}

func TestStandaloneTakesNoErrorPageForAConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "vless://not-a-server", http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	_, err := readConfigContent(t.Context(), server.URL)
	require.ErrorContains(t, err, "502")
}

// An answer without an interval, or with one that overflowed, made the core download without a pause.
func TestStandaloneRefreshWait(t *testing.T) {
	require.Equal(t, 12*time.Hour, refreshWait(12, 0))
	require.Equal(t, 12*time.Hour, refreshWait(0, 12*time.Hour), "the one before")
	require.Equal(t, 12*time.Hour, refreshWait(-1, 12*time.Hour))
	require.Zero(t, refreshWait(0, 0), "none at all: no updates")
	require.Equal(t, 365*24*time.Hour, refreshWait(9999999, 0))
	require.Equal(t, 365*24*time.Hour, refreshWait(int(^uint(0)>>1), 0))
}

func TestStandaloneKeepsItsIntervalWhenAnAnswerHasNone(t *testing.T) {
	previousStart, previousHour := startStandalone, refreshHour
	startStandalone = func(context.Context, ConfigResult) (*CoreInfoResponse, error) { return nil, nil }
	refreshHour = time.Millisecond
	t.Cleanup(func() { startStandalone, refreshHour = previousStart, previousHour })
	var requests atomic.Int32
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 { // the header is missing in the first update
			close(second)
		}
		w.Write([]byte(profile(socks("proxy-a", 1080))))
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(libbox.BaseContext(nil))
	done := make(chan struct{})
	go func() {
		defer close(done)
		updateConfigInterval(ctx, ConfigResult{RefreshInterval: 300, HiddifyHiddifyOptions: config.DefaultHiddifyOptions()}, "", server.URL)
	}()
	<-second
	time.Sleep(100 * time.Millisecond)
	require.EqualValues(t, 1, requests.Load(), "it waits as long as before")
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the updates go on after the stop")
	}
}

// A signal while the core was starting ended the process at once, with the routing it had set in place.
func TestStandaloneStopsWhileItStarts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile")
	require.NoError(t, os.WriteFile(path, []byte(profile(socks("proxy-a", 1080))), 0o600))
	previous, settings := startStandalone, static.HiddifyOptions.Load()
	t.Cleanup(func() {
		startStandalone = previous
		static.HiddifyOptions.Store(settings)
	})
	starting, undone := make(chan struct{}), make(chan struct{})
	startStandalone = func(ctx context.Context, _ ConfigResult) (*CoreInfoResponse, error) {
		close(starting)
		<-ctx.Done()
		close(undone)
		return nil, ctx.Err()
	}
	signals := make(chan os.Signal, 1)
	result := make(chan error, 1)
	go func() {
		result <- runStandalone(libbox.BaseContext(nil), signals, "", path, *config.DefaultHiddifyOptions())
	}()
	<-starting
	signals <- os.Interrupt
	for _, done := range []func() bool{
		func() bool {
			select {
			case <-undone:
				return true
			default:
				return false
			}
		},
		func() bool {
			select {
			case err := <-result:
				require.NoError(t, err)
				return true
			default:
				return false
			}
		},
	} {
		require.Eventually(t, done, 10*time.Second, 5*time.Millisecond)
	}
}

// A settings file that named one setting had all the others empty, and the core did not start.
func TestSettingsFileOverTheDefaults(t *testing.T) {
	dir := t.TempDir()
	file, source := filepath.Join(dir, "s.json"), filepath.Join(dir, "profile")
	port := freeTCPPort(t)
	require.NoError(t, os.WriteFile(file, []byte(`{"mixed-port":`+strconv.Itoa(port)+`,"strict-route":false}`), 0o600))
	require.NoError(t, os.WriteFile(source, []byte(profile(socks("proxy-a", 1080))), 0o600))
	options, err := ReadHiddifyOptionsAt(file)
	require.NoError(t, err)
	defaults := config.DefaultHiddifyOptions()
	require.EqualValues(t, port, options.MixedPort)
	require.False(t, options.StrictRoute)
	require.Equal(t, defaults.RemoteDnsAddress, options.RemoteDnsAddress)
	require.Equal(t, defaults.MTU, options.MTU)
	_, err = readAndBuildConfig(libbox.BaseContext(nil), file, source, defaults)
	require.NoError(t, err)
}
