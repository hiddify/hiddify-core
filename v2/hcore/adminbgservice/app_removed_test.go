package adminbgservice

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func installedFor(t *testing.T, app string) {
	t.Helper()
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	if err := os.WriteFile(app, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appPathFile(), []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAppRemoved(t *testing.T) {
	app := filepath.Join(t.TempDir(), "HiddifyCli")
	installedFor(t, app)
	if appRemoved() {
		t.Fatal("an app that is there")
	}
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	if !appRemoved() {
		t.Fatal("an app that was removed is not noticed")
	}
	// a service installed by a version that did not note its app
	if err := os.Remove(appPathFile()); err != nil {
		t.Fatal(err)
	}
	if appRemoved() {
		t.Fatal("an app nothing is known of is taken for removed")
	}
}

func watchedService(t *testing.T) (service *hiddifyAdminBG, removed chan struct{}) {
	t.Helper()
	previous := appLookInterval
	appLookInterval = 20 * time.Millisecond
	service = &hiddifyAdminBG{}
	removed = make(chan struct{})
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		service.watchApp(done, func() { close(removed) })
	}()
	t.Cleanup(func() {
		close(done)
		<-ended
		appLookInterval = previous
	})
	return service, removed
}

func isRemoved(removed chan struct{}, within time.Duration) bool {
	select {
	case <-removed:
		return true
	case <-time.After(within):
		return false
	}
}

// Without this, the kill switch's rule of a removed portable or Store app stayed for good.
func TestServiceRemovesItselfWithTheApp(t *testing.T) {
	app := filepath.Join(t.TempDir(), "HiddifyCli")
	installedFor(t, app)
	_, removed := watchedService(t)
	if isRemoved(removed, 200*time.Millisecond) {
		t.Fatal("removed with the app in place")
	}
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	if !isRemoved(removed, 2*time.Second) {
		t.Fatal("the service stays without the app")
	}
}

// An update takes the program away for a moment, and a VPN that runs is in use: the protection stays.
func TestServiceStaysThroughAnUpdateAndARunningVPN(t *testing.T) {
	app := filepath.Join(t.TempDir(), "HiddifyCli")
	installedFor(t, app)
	service, removed := watchedService(t)
	for range 4 {
		_ = os.Remove(app)
		if isRemoved(removed, 25*time.Millisecond) {
			t.Fatal("removed during an update")
		}
		if err := os.WriteFile(app, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		if isRemoved(removed, 60*time.Millisecond) {
			t.Fatal("removed after an update")
		}
	}
	service.running.Store(true)
	_ = os.Remove(app)
	if isRemoved(removed, 200*time.Millisecond) {
		t.Fatal("removed with a running VPN")
	}
	service.running.Store(false)
	if !isRemoved(removed, 2*time.Second) {
		t.Fatal("the service stays once the VPN stopped")
	}
}

func TestServiceRemovesTheRuleBeforeItself(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	firewall := &fakeFirewall{}
	guard := newKillSwitchGuardWith(firewall, time.Hour)
	guard.apply(`{"kill-switch":true,"kill-switch-firewall":true}`)
	if active, _ := firewall.Active(); !active {
		t.Fatal("the rule is not set")
	}
	next := &hiddifyNext{adminBg: &hiddifyAdminBG{killSwitch: guard}}
	var steps []string
	next.removeItself(func() error {
		if active, _ := firewall.Active(); active {
			t.Error("the service is removed with its rule in place")
		}
		steps = append(steps, "uninstall")
		return nil
	}, func() error {
		steps = append(steps, "stop")
		return nil
	})
	if len(steps) != 2 || steps[0] != "uninstall" || steps[1] != "stop" {
		t.Fatal(steps)
	}
}
