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

// The app reads what the VPN's extension left. Its own path is another one, and each run that iOS ended was an update.
func TestTheAppAndItsExtensionAreOneInstall(t *testing.T) {
	const first, second = "/containers/Bundle/Application/11111111-AAAA/Hiddify.app", "/containers/Bundle/Application/22222222-BBBB/Hiddify.app"
	extension := installID("ios", "/private/var"+first+"/PlugIns/HiddifyPacketTunnel.appex/HiddifyPacketTunnel")
	require.NotEmpty(t, extension)
	require.Equal(t, extension, installID("ios", "/var"+first+"/Hiddify"))
	require.NotEqual(t, extension, installID("ios", "/var"+second+"/Hiddify"))
	require.Empty(t, installID("ios", "/usr/libexec/other"))
	// an AppImage is mounted anew at each start, and no update ends the VPN there
	require.Empty(t, installID("linux", "/tmp/.mount_Hiddifab12/hiddify"))
	require.Empty(t, installID("darwin", "/Applications/Hiddify.app/Contents/MacOS/Hiddify"))
}
