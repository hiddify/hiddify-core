package hcore

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
)

func longProfileContent(proxies int) string {
	outbounds := make([]string, proxies)
	for i := range outbounds {
		outbounds[i] = socks(fmt.Sprint("proxy § ", i), 1080+i%1000)
	}
	return profile(outbounds...)
}

// A stop waited for the whole build of a long profile's config, 15 seconds and more on a phone: the app hung in
// "disconnecting" and offered a crash report (hiddify-app#3231).
func TestStopEndsTheBuildOfAHotReload(t *testing.T) {
	setupOperationTest(t)
	content := longProfileContent(20000)
	// how long the build takes here when nothing stops it
	began := time.Now()
	_, _, err := buildRunningConfig(static.BaseContext, &StartRequest{ConfigContent: content}, static.settings())
	require.NoError(t, err)
	whole := time.Since(began)

	_, err = StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.NoError(t, err)
	running := lastStartRequestContent(t)
	lastStep.Store(nil)
	type outcome struct {
		err   error
		ended time.Time
	}
	reloaded := make(chan outcome, 1)
	go func() {
		_, err := HotReload(static.BaseContext, &StartRequest{ConfigContent: content})
		reloaded <- outcome{err, time.Now()}
	}()
	// the profile is read: what comes next is the work on each proxy
	require.Eventually(t, func() bool {
		step := lastStep.Load()
		return step != nil && step.at.After(began) && containsAny(step.message, []string{"config: reading the profile"})
	}, time.Minute, time.Millisecond)
	stopped := time.Now()
	_, err = (&CoreService{}).Stop(context.Background(), &hcommon.Empty{})
	require.NoError(t, err)
	reload := <-reloaded
	require.ErrorIs(t, reload.err, errStopped)
	require.Less(t, reload.ended.Sub(stopped), whole/4, "the reload goes on after the stop; a whole build takes %s", whole)
	require.Eventually(t, func() bool { return currentCoreState() == CoreStates_STOPPED }, 10*time.Second, 10*time.Millisecond)
	require.Equal(t, running, lastStartRequestContent(t), "what was never applied is not what the next start runs")

	// the core works on
	_, err = StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-b", 1080))})
	require.NoError(t, err)
	_, err = Stop()
	require.NoError(t, err)
}

func lastStartRequestContent(t *testing.T) string {
	t.Helper()
	request, err := loadLastStartRequestIfNeeded(&StartRequest{})
	require.NoError(t, err)
	return request.ConfigContent
}

func TestUntilStopped(t *testing.T) {
	queue.Lock()
	ctx := withStopSignalLocked(context.Background())
	queue.Unlock()
	stoppable, release := untilStopped(ctx)
	require.NoError(t, contextErr(stoppable))
	CancelStart()
	<-stoppable.Done()
	require.ErrorIs(t, context.Cause(stoppable), errStopped)
	require.ErrorIs(t, contextErr(stoppable), errStopped)
	release()

	plain, release := untilStopped(context.Background())
	release()
	require.NoError(t, plain.Err())
}
