package hcore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// withBootID makes the system tell id, until the test ends.
func withBootID(t *testing.T, id string) {
	t.Helper()
	previous := bootID
	bootID = func() string { return id }
	t.Cleanup(func() { bootID = previous })
}

// A phone turned off with the VPN on left its heartbeat, and the app said "Hiddify crashed last time"
// after each restart. A run killed while the system went on is still told, and so is one whose
// heartbeat names no boot: an older version's file, or a system that does not tell.
func TestAReportOfARunTheRebootEndedIsNoCrash(t *testing.T) {
	for _, tc := range []struct {
		name, before, now string
		crash             bool
	}{
		{"device restarted", "boot-1", "boot-2", false},
		{"killed", "boot-1", "boot-1", true},
		{"file of an older version", "", "boot-2", true},
		{"system does not tell now", "boot-1", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			working := t.TempDir()
			path := heartbeatPath(working, SetupMode_GRPC_NORMAL)
			record := map[string]any{"started_at": "2026-12-22T09:00:00Z", "seen_at": "2026-12-22T10:00:00Z", "up_seconds": 3600}
			if tc.before != "" {
				record["boot_id"] = tc.before
			}
			content, err := json.Marshal(record)
			require.NoError(t, err)
			writeTestFile(t, path, string(content))

			withBootID(t, tc.now)
			require.NotEmpty(t, archiveUncleanExit(working, path))
			require.NoFileExists(t, path)
			archived, err := os.ReadFile(filepath.Join(working, uncleanExitsDirectory, "2026-12-22T10-00-00", heartbeatReportName))
			require.NoError(t, err)
			require.NotContains(t, string(archived), "boot-", "the report leaves the device")
			require.Contains(t, string(archived), `"up_seconds":3600`)

			withBootID(t, "boot-3") // restarted once more before the list is asked for
			reports := listCrashReports(working)
			require.Len(t, reports, 1)
			require.Equal(t, uncleanExitsDirectory, reports[0].Source)
			require.Equal(t, tc.crash, reports[0].IsCrash)
		})
	}
}

func TestTheHeartbeatNamesTheBoot(t *testing.T) {
	require.NotEmpty(t, bootID())
	withBootID(t, "boot-1")
	require.Equal(t, "boot-1", heartbeatNow(heartbeat.started, 0).BootID)
}
