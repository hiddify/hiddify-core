package hcore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
)

// A long profile whose update brought nothing new needs no restart: the request asks for what runs.
func TestAsksWhatRuns(t *testing.T) {
	enabled, applied, settings := oomKillerEnabled, appliedRequest, static.HiddifyOptions
	defer func() { oomKillerEnabled, appliedRequest, static.HiddifyOptions = enabled, applied, settings }()
	oomKillerEnabled = func() bool { return true }
	static.HiddifyOptions = config.DefaultHiddifyOptions()
	profile := filepath.Join(t.TempDir(), "long.json")
	os.WriteFile(profile, make([]byte, longProfile), 0o600)
	request := &StartRequest{ConfigPath: profile}
	appliedRequest = startRequestKey(request)

	if !asksWhatRuns(&StartRequest{ConfigPath: profile, ConfigName: "renamed"}) {
		t.Error("the same profile and settings count as changed")
	}
	static.HiddifyOptions.LogLevel = "trace"
	if asksWhatRuns(request) {
		t.Error("a changed setting counts as none")
	}
	static.HiddifyOptions = config.DefaultHiddifyOptions()
	os.WriteFile(profile, append(make([]byte, longProfile), 'x'), 0o600)
	if asksWhatRuns(request) {
		t.Error("a changed profile counts as none")
	}
	os.Remove(profile)
	appliedRequest = nil
	if asksWhatRuns(request) {
		t.Error("a profile that is gone counts as unchanged")
	}
}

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
