package hcore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// What could not be turned back on stays in the marker and is tried again: at the next start, and at
// the stop of a core that turned another interface off meanwhile.
func TestForwardingThatCouldNotBeRestoredIsKept(t *testing.T) {
	previousPath, previousRead, previousSet := sWorkingPath, readForwarding, setForwarding
	t.Cleanup(func() {
		egressForwarding.off = nil
		sWorkingPath, readForwarding, setForwarding = previousPath, previousRead, previousSet
	})
	sWorkingPath = t.TempDir()
	marker := filepath.Join(sWorkingPath, "data", forwardingMarker)
	logf := func(LogLevel, string) {}

	unplugged := true
	on := map[uint64]bool{1: false, 2: false, 3: true}
	readForwarding = func(luid uint64) (bool, error) {
		if luid == 1 && unplugged {
			return false, errors.New("element not found")
		}
		return on[luid], nil
	}
	setForwarding = func(luid uint64, value bool) error { on[luid] = value; return nil }
	marked := func() []forwardingSwitch {
		switches, err := readForwardingMarker(marker)
		require.NoError(t, err)
		return switches
	}

	first, second, third := forwardingSwitch{1, "Wi-Fi"}, forwardingSwitch{2, "Ethernet"}, forwardingSwitch{3, "LTE"}
	writeForwardingMarker([]forwardingSwitch{first, second})
	cleanupForwarding(sWorkingPath, logf)
	require.True(t, on[2])
	require.Equal(t, []forwardingSwitch{first}, marked(), "the unplugged one stays")

	require.NoError(t, turnForwardingOffLocked(third))
	require.Equal(t, []forwardingSwitch{first, third}, marked(), "beside what this core turned off")

	unplugged = false
	restoreEgressForwarding()
	require.True(t, on[1])
	require.True(t, on[3])
	require.NoFileExists(t, marker)

	// a damaged marker names nothing to keep
	require.NoError(t, os.WriteFile(marker, []byte("{"), 0o644))
	cleanupForwarding(sWorkingPath, logf)
	require.NoFileExists(t, marker)
}
