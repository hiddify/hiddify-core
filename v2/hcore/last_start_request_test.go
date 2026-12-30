package hcore

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/stretchr/testify/require"
)

// A start without a request (Android's tile, shortcut and always-on) runs the last request again,
// with the memory limit setting it had: it was dropped, so those starts always had the limit on.
func TestLastStartRequestKeepsTheMemoryLimitSetting(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))

	saveLastStartRequest(&StartRequest{ConfigPath: "configs/a.json", ConfigName: "a", DisableMemoryLimit: true})
	request, err := loadLastStartRequestIfNeeded(&StartRequest{})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "configs/a.json"), request.ConfigPath) // relative to the working directory
	require.True(t, request.DisableMemoryLimit)
}

// The working directory moved (iOS, out of Library/Caches): the last request's config is found
// where it moved. It was saved as an absolute path, and a start without a request failed.
func TestLastStartRequestFollowsAMovedWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Support", "Working")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "configs"), 0o755))
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	config := filepath.Join(dir, "configs", "a.json")
	require.NoError(t, os.WriteFile(config, []byte("{}"), 0o644))

	// saved now: relative, so it follows the directory
	saveLastStartRequest(&StartRequest{ConfigPath: config, ConfigName: "a"})
	request, err := loadLastStartRequestIfNeeded(&StartRequest{})
	require.NoError(t, err)
	require.Equal(t, config, request.ConfigPath)

	// saved before, in the old place
	old := filepath.Join(root, "Caches", "Working", "configs", "a.json")
	require.Equal(t, config, inWorkingDir(old))
}

// Each start waited for the disk to have the request before the engine started, seconds on a slow one, and
// a Stop waited behind it.
func TestStartDoesNotWaitForTheLastRequestToBeSaved(t *testing.T) {
	_, states := setupOperationTest(t)
	release := make(chan struct{})
	writes := make(chan string, 8)
	writeLastStart = func(items []*hcommon.AppSettings) error {
		<-release
		writes <- items[2].Value.(string)
		return writeSettings(items)
	}
	t.Cleanup(func() { writeLastStart = writeSettings })
	unblock := time.AfterFunc(5*time.Second, func() { close(release) }) // for a start that waits
	service := &CoreService{}
	service.StartService(context.Background(), &StartRequest{ConfigContent: profile(socks("proxy-a", 1080)), ConfigName: "first"})
	waitStates(t, states, CoreStates_WAITING)
	require.True(t, unblock.Stop(), "the start waited")

	saveLastStartRequest(&StartRequest{ConfigPath: "configs/b.json", ConfigName: "second"})
	saveLastStartRequest(&StartRequest{ConfigPath: "configs/c.json", ConfigName: "third"})
	close(release)
	request, err := loadLastStartRequestIfNeeded(&StartRequest{}) // waits for what is being saved
	require.NoError(t, err)
	require.Equal(t, "third", request.ConfigName)
	require.Equal(t, "first", <-writes)
	require.Equal(t, "third", <-writes)
	require.Empty(t, writes, "only the last of those that waited is written")
}

// A database that panics on a damaged file ended the process, as the write is beside the start. It is logged, and
// neither the next write nor a Stop waits for it.
func TestAPanicOfTheStoreDoesNotEndTheCore(t *testing.T) {
	writes := make(chan string, 2)
	writeLastStart = func(items []*hcommon.AppSettings) error {
		writes <- items[2].Value.(string)
		if items[2].Value == "damaged" {
			panic("leveldb: a damaged table")
		}
		return nil
	}
	t.Cleanup(func() { writeLastStart = writeSettings })
	for _, name := range []string{"damaged", "next"} {
		saveLastStartRequest(&StartRequest{ConfigPath: "configs/a.json", ConfigName: name})
		lastStart.wait()
		require.Equal(t, name, <-writes)
	}
}

// The process may end after Stop, in the middle of the write.
func TestStopWaitsForTheLastRequestToBeSaved(t *testing.T) {
	setupOperationTest(t)
	var stopping, saved atomic.Bool
	writeLastStart = func(items []*hcommon.AppSettings) error {
		for currentCoreState() != CoreStates_STOPPED || !stopping.Load() { // slower than the whole stop
			time.Sleep(time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		saved.Store(true)
		return nil
	}
	t.Cleanup(func() { writeLastStart = writeSettings })
	_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080)), ConfigName: "a"})
	require.NoError(t, err)
	stopping.Store(true)
	_, err = Stop()
	require.NoError(t, err)
	require.True(t, saved.Load())
}
