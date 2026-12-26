package hcore

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// iOS ends the VPN to install an update of the app, which then said "Hiddify crashed last time".
func TestAReportOfARunAnUpdateEndedIsNoCrash(t *testing.T) {
	withBootID(t, "boot-1")
	previous := programID
	t.Cleanup(func() { programID = previous })
	require.NotEmpty(t, programID())
	for before, crash := range map[string]bool{"build-1": false, "build-2": true, "": true} {
		working := t.TempDir()
		path := heartbeatPath(working, SetupMode_GRPC_NORMAL)
		content, err := json.Marshal(heartbeatRecord{StartedAt: "2026-12-22T09:00:00Z", SeenAt: "2026-12-22T10:00:00Z", BootID: "boot-1", ProgramID: before, FootprintMB: 47, LeftMB: 1})
		require.NoError(t, err)
		writeTestFile(t, path, string(content))
		programID = func() string { return "build-2" }
		line := archiveUncleanExit(working, path)
		require.NotContains(t, line, "build-")
		reports := listCrashReports(working)
		require.Len(t, reports, 1)
		require.Equal(t, crash, reports[0].IsCrash, before)
		record, found := uncleanExitOf(working + "/" + uncleanExitsDirectory + "/" + reports[0].Name)
		require.True(t, found)
		require.Equal(t, crash, record.OutOfMemory, "nor was it ended for its memory")
		require.Empty(t, record.ProgramID, "the report leaves the device")
	}
}
