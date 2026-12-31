package hcore

import "testing"

func TestSpoofNeedsPrivilege(t *testing.T) {
	for method, want := range map[string]bool{"embed": false, " Embed ": false, "fake-ttl": false, "wrong-sequence": true, "junk": true} {
		if got := spoofNeedsPrivilege(map[string]any{"tls-tricks": map[string]any{"spoof-method": method}}); got != want {
			t.Errorf("%q: %v", method, got)
		}
	}
}
