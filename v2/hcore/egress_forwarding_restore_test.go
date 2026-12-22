package hcore

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// An adapter whose forwarding could not be turned back on was forgotten once another one's was
// turned off: its line of the marker was written over.
func TestForwardingNotRestoredIsKeptWhenAnotherIsTurnedOff(t *testing.T) {
	path, read, set := sWorkingPath, readForwarding, setForwarding
	t.Cleanup(func() { sWorkingPath, readForwarding, setForwarding, egressForwarding.off = path, read, set, nil })
	sWorkingPath = t.TempDir()
	on, unplugged := map[uint64]bool{1: true, 2: true}, false
	readForwarding = func(luid uint64) (bool, error) {
		if luid == 1 && unplugged {
			return false, errors.New("element not found")
		}
		return on[luid], nil
	}
	setForwarding = func(luid uint64, value bool) error { on[luid] = value; return nil }

	require.NoError(t, turnForwardingOffLocked(forwardingSwitch{LUID: 1, Name: "Wi-Fi"}))
	unplugged = true
	restoreEgressForwarding()
	require.NoError(t, turnForwardingOffLocked(forwardingSwitch{LUID: 2, Name: "Ethernet"}))
	content, err := os.ReadFile(leftoverPath(sWorkingPath, forwardingMarker))
	require.NoError(t, err)
	require.Contains(t, string(content), "Wi-Fi")
	require.Contains(t, string(content), "Ethernet")

	unplugged = false
	restoreEgressForwarding()
	require.Equal(t, map[uint64]bool{1: true, 2: true}, on)
	require.NoFileExists(t, leftoverPath(sWorkingPath, forwardingMarker))
}
