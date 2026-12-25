package hcore

import (
	"os"
	"path/filepath"
	"testing"
)

// In an iOS VPN a switch of the profile, or a reload of a long one, is a restart: both configs at once
// passed the 50 MB iOS allows.
func TestNeedsRoomToReload(t *testing.T) {
	enabled, previous := oomKillerEnabled, static.previousStartRequest
	defer func() { oomKillerEnabled, static.previousStartRequest = enabled, previous }()
	short, long := filepath.Join(t.TempDir(), "short.json"), filepath.Join(t.TempDir(), "long.json")
	os.WriteFile(short, []byte("{}"), 0o600)
	os.WriteFile(long, make([]byte, longProfile), 0o600)

	for _, test := range []struct {
		name             string
		limited          bool
		running, request string
		want             bool
	}{
		{"another profile", true, short, long, true},
		{"back to a short one", true, long, short, true},
		{"the same short one", true, short, short, false},
		{"the same, not named", true, short, "", false},
		{"the same long one", true, long, long, true},
		{"no limit", false, short, long, false},
	} {
		oomKillerEnabled = func() bool { return test.limited }
		static.previousStartRequest = &StartRequest{ConfigPath: test.running}
		if got := needsRoomToReload(&StartRequest{ConfigPath: test.request}); got != test.want {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}
