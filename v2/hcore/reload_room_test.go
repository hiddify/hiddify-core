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

// The chain hop takes its proxies from another profile: an update of that one alone is a change.
func TestAsksWhatRunsChainProfile(t *testing.T) {
	enabled, applied, settings := oomKillerEnabled, appliedRequest, static.HiddifyOptions
	defer func() { oomKillerEnabled, appliedRequest, static.HiddifyOptions = enabled, applied, settings }()
	oomKillerEnabled = func() bool { return true }
	t.Chdir(t.TempDir())
	os.Mkdir("configs", 0o700)
	hop := filepath.Join("configs", "hop.json")
	os.WriteFile(hop, []byte("a"), 0o600)
	os.WriteFile("long.json", make([]byte, longProfile), 0o600)
	static.HiddifyOptions = config.DefaultHiddifyOptions()
	static.HiddifyOptions.ChainStatus = config.ChainStatusExtraSecurity
	static.HiddifyOptions.ExtraSecurity.Mode = config.ChainModeProfile
	static.HiddifyOptions.ExtraSecurity.Profile.Path = hop
	request := &StartRequest{ConfigPath: "long.json"}
	appliedRequest = startRequestKey(request)

	if !asksWhatRuns(request) {
		t.Error("the same profiles count as changed")
	}
	os.WriteFile(hop, []byte("b"), 0o600)
	if asksWhatRuns(request) {
		t.Error("a changed profile of the chain hop counts as none")
	}
}

// A long profile that was only renamed keeps running, under its new name.
func TestHotReloadLongProfileRenamed(t *testing.T) {
	enabled, applied, settings, previous, state := oomKillerEnabled, appliedRequest, static.HiddifyOptions, static.previousStartRequest, currentCoreState()
	defer func() {
		oomKillerEnabled, appliedRequest, static.HiddifyOptions, static.previousStartRequest = enabled, applied, settings, previous
		SetCoreStatus(state, MessageType_EMPTY, "")
	}()
	t.Chdir(t.TempDir())
	oomKillerEnabled = func() bool { return true }
	static.HiddifyOptions = config.DefaultHiddifyOptions()
	os.WriteFile("long.json", make([]byte, longProfile), 0o600)
	static.previousStartRequest = &StartRequest{ConfigPath: "long.json", ConfigName: "old"}
	appliedRequest = startRequestKey(static.previousStartRequest)
	SetCoreStatus(CoreStates_STARTED, MessageType_EMPTY, "")

	response, err := hotReloadLocked(t.Context(), &StartRequest{ConfigPath: "long.json", ConfigName: "new"})
	if err != nil || response.CoreState != CoreStates_STARTED {
		t.Fatalf("%v, %v", response, err)
	}
	if name := static.previousStartRequest.ConfigName; name != "new" {
		t.Errorf("runs as %q", name)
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
