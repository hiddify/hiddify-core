package hcore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func writeHeartbeat(t *testing.T, working string, record heartbeatRecord) string {
	t.Helper()
	path := heartbeatPath(working, SetupMode_GRPC_BACKGROUND)
	content, err := json.Marshal(record)
	require.NoError(t, err)
	writeTestFile(t, path, string(content))
	return path
}

func onlyUncleanExit(t *testing.T, working string) heartbeatRecord {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(working, uncleanExitsDirectory))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	record, found := uncleanExitOf(filepath.Join(working, uncleanExitsDirectory, entries[0].Name()))
	require.True(t, found)
	return record
}

// iOS ends the VPN for its memory without a word. The numbers are those of an iPhone 6s Plus on 25 December.
func TestAnEndForMemoryIsTold(t *testing.T) {
	for name, test := range map[string]struct {
		footprint, left float64
		draft           string
		rebooted, want  bool
		last            float64
	}{
		"almost nothing left":              {footprint: 48.1, left: 1.8, want: true, last: 48.1},
		"enough left":                      {footprint: 38.6, left: 11.3, last: 38.6},
		"no limit, as on Android":          {footprint: 180, last: 180},
		"it grew after the last heartbeat": {footprint: 40.2, left: 9.8, draft: "10:00:06Z", want: true, last: 48},
		"the draft is older":               {footprint: 40.2, left: 9.8, draft: "09:59:58Z", last: 40.2},
		"the device restarted":             {footprint: 48.1, left: 1.8, rebooted: true, last: 48.1},
	} {
		t.Run(name, func(t *testing.T) {
			working := t.TempDir()
			withBootID(t, "boot-1")
			record := heartbeatRecord{StartedAt: "2026-12-25T09:58:00Z", SeenAt: "2026-12-25T10:00:00Z", FootprintMB: test.footprint, LeftMB: test.left, BootID: "boot-1"}
			if test.rebooted {
				record.BootID = "boot-0"
			}
			path := writeHeartbeat(t, working, record)
			if test.draft != "" {
				writeTestFile(t, filepath.Join(working, "oom_draft", "timeline.jsonl"),
					`{"at":"2026-12-25T09:59:00Z","memoryBytes":1048576,"availableBytes":1}`+"\n"+
						`{"at":"2026-12-25T`+test.draft+`","memoryBytes":50331648,"availableBytes":2097152}`+"\n"+`{"at":"2026-`)
			}
			line := archiveUncleanExit(working, path)
			archived := onlyUncleanExit(t, working)
			require.Equal(t, test.want, archived.OutOfMemory)
			require.Equal(t, test.last, archived.FootprintMB)
			if test.want {
				require.Contains(t, line, "iOS for its memory")
			}
		})
	}
}

// Somebody opens the app because the VPN is gone, and it did not start again: the app's process archives its end.
// A VPN that runs, whose heartbeat goes on, is left alone.
func TestTheAppFindsAVPNThatIsGone(t *testing.T) {
	record := heartbeatRecord{StartedAt: "2026-12-25T09:58:00Z", SeenAt: "2026-12-25T10:00:00Z", FootprintMB: 48.1, LeftMB: 1.8}
	gone := t.TempDir()
	path := writeHeartbeat(t, gone, record)
	archiveDeadRun(context.Background(), gone, 10*time.Millisecond)
	require.NoFileExists(t, path)
	require.True(t, onlyUncleanExit(t, gone).OutOfMemory)
	reports := listCrashReports(gone)
	require.Len(t, reports, 1)
	require.True(t, reports[0].IsCrash)

	runs := t.TempDir()
	path = writeHeartbeat(t, runs, record)
	time.AfterFunc(50*time.Millisecond, func() {
		record.SeenAt = "2026-12-25T10:00:10Z"
		content, _ := json.Marshal(record)
		os.WriteFile(path, content, 0o644)
	})
	archiveDeadRun(context.Background(), runs, 200*time.Millisecond)
	require.FileExists(t, path)
	require.Empty(t, listCrashReports(runs))
}

// A run of the other mode (with or without mTLS) that ended took all of the wait, and the VPN that runs was taken for
// ended as well.
func TestADeadRunOfOneModeLeavesTheOtherAlone(t *testing.T) {
	working := t.TempDir()
	record := heartbeatRecord{StartedAt: "2026-12-25T09:58:00Z", SeenAt: "2026-12-25T10:00:00Z"}
	dead := heartbeatPath(working, SetupMode_GRPC_BACKGROUND)
	runs := heartbeatPath(working, SetupMode_GRPC_BACKGROUND_INSECURE)
	content, _ := json.Marshal(record)
	writeTestFile(t, dead, string(content))
	writeTestFile(t, runs, string(content))
	const wait = 200 * time.Millisecond
	time.AfterFunc(wait+wait/2, func() { // while the second file is watched
		record.SeenAt = "2026-12-25T10:00:10Z"
		content, _ := json.Marshal(record)
		os.WriteFile(runs, content, 0o644)
	})
	archiveDeadRun(context.Background(), working, wait)
	require.NoFileExists(t, dead)
	require.FileExists(t, runs)
	require.Len(t, listCrashReports(working), 1)
}

// A phone that restarted while memory was short left an OOM report, which was offered as a crash.
func TestAnOOMReportIsNoCrashWhenTheRunsEndIsKnown(t *testing.T) {
	for name, rebooted := range map[string]bool{"restarted": true, "ended": false} {
		t.Run(name, func(t *testing.T) {
			working := t.TempDir()
			writeTestFile(t, filepath.Join(working, "oom_reports", "2026-12-25T09-58-10", "metadata.json"), `{"startedAt":"2026-12-25T09:57:58Z","recordedAt":"2026-12-25T09:59:58Z"}`)
			reports := listCrashReports(working)
			require.Len(t, reports, 1)
			require.True(t, reports[0].IsCrash, "nothing else tells of this run")
			content, _ := json.Marshal(heartbeatRecord{StartedAt: "2026-12-25T09:58:00Z", SeenAt: "2026-12-25T10:00:00Z", Rebooted: rebooted})
			writeTestFile(t, filepath.Join(working, uncleanExitsDirectory, "2026-12-25T10-00-00", heartbeatReportName), string(content))
			for _, report := range listCrashReports(working) {
				require.Equal(t, report.Source == uncleanExitsDirectory && !rebooted, report.IsCrash, report.Source)
			}
		})
	}
}
