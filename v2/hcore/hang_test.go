package hcore

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/stretchr/testify/require"
)

// stuckService blocks the box's start in its Start stage until released, whatever cancels the
// start: a start stuck where nothing listens (hiddify-app#2688).
type stuckService struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newStuckService() *stuckService {
	return &stuckService{entered: make(chan struct{}, 1), release: make(chan struct{})}
}

func (s *stuckService) Name() string { return "stuck" }

func (s *stuckService) Start(stage adapter.StartStage, _ *adapter.Scope) error {
	if stage == adapter.StartStateStart {
		select {
		case s.entered <- struct{}{}:
		default:
		}
		<-s.release
	}
	return nil
}

func (s *stuckService) Close() error { return nil }

func (s *stuckService) unblock() { s.once.Do(func() { close(s.release) }) }

// withStuckStarts makes every service built from now on block its start in stuck, until the test
// ends.
func withStuckStarts(t *testing.T, stuck *stuckService) {
	t.Helper()
	previous := extraServices
	extraServices = func() []adapter.LifecycleService {
		return append(previous(), stuck)
	}
	t.Cleanup(func() {
		extraServices = previous
		stuck.unblock()
	})
}

// waitStuck waits until the start reached stuck; a start that ended first fails the test with its
// outcome.
func waitStuck(t *testing.T, stuck *stuckService, started <-chan error) {
	t.Helper()
	select {
	case <-stuck.entered:
	case err := <-started:
		t.Fatalf("the start ended before the stuck service: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the start never reached the stuck service")
	}
}

func hangReports(t *testing.T) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(sWorkingPath, "crash_reports"))
	var reports []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), hangReportSuffix) {
			content, err := os.ReadFile(filepath.Join(sWorkingPath, "crash_reports", entry.Name(), "go.log"))
			require.NoError(t, err)
			reports = append(reports, string(content))
		}
	}
	return reports
}

// A start stuck where an interrupt does not reach held the stop behind it, and every start after
// that, until the app was killed (hiddify-app#2688). The stop now leaves it behind, the next start
// works, and the hang is reported with the stack it is stuck on.
func TestStopLeavesStuckStartBehind(t *testing.T) {
	mixedPort, _ := setupOperationTest(t)
	stuck := newStuckService()
	withStuckStarts(t, stuck)
	previousGrace := startInterruptGrace
	startInterruptGrace = 300 * time.Millisecond
	t.Cleanup(func() { startInterruptGrace = previousGrace })

	started := make(chan error, 1)
	go func() {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- err
	}()
	waitStuck(t, stuck, started)

	begin := time.Now()
	stopped := make(chan error, 1)
	go func() {
		_, err := Stop()
		stopped <- err
	}()
	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the stop waited for the stuck start")
	}
	require.Less(t, time.Since(begin), 3*time.Second)
	require.ErrorIs(t, <-started, errStopped)
	require.Equal(t, CoreStates_STOPPED, currentCoreState())
	require.False(t, startedService())

	reports := hangReports(t)
	require.Len(t, reports, 1)
	report := reports[0]
	require.True(t, strings.HasPrefix(report, "hang: the core's start is stuck: it did not give up"), report)
	require.True(t, crashMarker.MatchString(report))
	own := report[strings.Index(report, "the goroutines that run the operation:"):strings.Index(report, "all the other goroutines:")]
	require.Contains(t, own, "stuckService).Start", "the stack the start is stuck on comes first")
	require.Contains(t, report, "last step done: start/service: encoding the config")

	// the next start is not stuck behind it: the stuck service lets this one through
	stuck.unblock()
	response, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.NoError(t, err)
	require.Contains(t, running, response.CoreState)
	require.True(t, listening(mixedPort))
}

// An operation that runs past its limit is reported once, while it goes on, and the app lists the
// report as a crash; once it ends after all, the report says it was slow and is no crash.
func TestLongStartIsReportedAsHungThenSlow(t *testing.T) {
	setupOperationTest(t)
	stuck := newStuckService()
	withStuckStarts(t, stuck)
	previous := startHangAfter
	startHangAfter = 200 * time.Millisecond
	t.Cleanup(func() { startHangAfter = previous })

	started := make(chan error, 1)
	go func() {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- err
	}()
	waitStuck(t, stuck, started)
	require.Eventually(t, func() bool { return len(hangReports(t)) == 1 }, 5*time.Second, 50*time.Millisecond)
	require.True(t, strings.HasPrefix(hangReports(t)[0], "hang: the core's start is stuck: it has run for 200ms"))
	require.True(t, listedAsCrash(hangReportSuffix), "the app offers the hang as a crash")

	stuck.unblock()
	require.NoError(t, <-started)
	require.Empty(t, hangReports(t))
	require.False(t, listedAsCrash(slowReportSuffix), "a start that ended is no crash")
	slow, err := filepath.Glob(filepath.Join(sWorkingPath, "crash_reports", "*"+slowReportSuffix, "go.log"))
	require.NoError(t, err)
	require.Len(t, slow, 1)
	content, err := os.ReadFile(slow[0])
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(content), "slow: the core's start is stuck: it has run for 200ms\nit ended after "), string(content))
	require.False(t, crashMarker.Match(content))
}

// listedAsCrash reports whether the crash report list has a report whose name ends with suffix,
// as a crash.
func listedAsCrash(suffix string) bool {
	for _, report := range listCrashReports(sWorkingPath) {
		if strings.HasSuffix(report.Name, suffix) {
			return report.IsCrash && report.Source == "crash_reports"
		}
	}
	return false
}

// CancelStart makes a start in progress give up, as a stop does, without stopping the core: the
// platform's close, which waits for the start, comes after it.
func TestCancelStartGivesUpTheStart(t *testing.T) {
	setupOperationTest(t)
	stuck := newStuckService()
	withStuckStarts(t, stuck)
	started := make(chan error, 1)
	go func() {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
		started <- err
	}()
	waitStuck(t, stuck, started)

	CancelStart()
	stuck.unblock() // the interrupt cancelled the box; this start gives up when it returns
	select {
	case err := <-started:
		require.ErrorIs(t, err, errStopped)
	case <-time.After(10 * time.Second):
		t.Fatal("the start did not give up")
	}
	require.False(t, startedService())
}

func TestSplitOperationStacks(t *testing.T) {
	dump := "goroutine profile: total 3\n" +
		"1 @ 0x1 0x2\n#\t0x1\tmain.idle+0x1\t/a.go:1\n\n" +
		"1 @ 0x3 0x4\n#\t0x3\tgithub.com/hiddify/hiddify-core/v2/hcore.runOperation+0x1\t/ops.go:1\n\n" +
		"1 @ 0x5\n#\t0x5\tgithub.com/hiddify/hiddify-core/v2/hcore.buildService+0x1\t/service.go:1\n"
	own, others := splitOperationStacks(dump)
	require.Contains(t, own, "runOperation")
	require.Contains(t, own, "buildService")
	require.NotContains(t, own, "main.idle")
	require.Contains(t, others, "main.idle")
	require.NotContains(t, others, "goroutine profile")
}
