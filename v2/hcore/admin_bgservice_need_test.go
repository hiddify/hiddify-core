//go:build (linux && !android) || windows

package hcore

import (
	"context"
	"testing"
)

// The kill switch's firewall is the service's: an app with administrator rights uses the service for
// it too, and runs every other connection itself.
func TestNeedAdminBgServiceElevated(t *testing.T) {
	was := isAdmin
	t.Cleanup(func() { isAdmin = was })

	const (
		no     = AdminBgServiceDecision_ADMIN_BG_SERVICE_NO
		needed = AdminBgServiceDecision_ADMIN_BG_SERVICE_NEEDS_ADMIN
		runs   = AdminBgServiceDecision_ADMIN_BG_SERVICE_ALREADY_CONNECTED
	)
	for _, c := range []struct {
		name, mode, settings string
		elevated, service    bool
	}{
		{"kill switch with its firewall", "vpn", `{"kill-switch":true,"kill-switch-firewall":true}`, true, true},
		{"router mode too", "router", `{"kill-switch":true,"kill-switch-firewall":true}`, true, true},
		{"firewall off", "vpn", `{"kill-switch":true,"kill-switch-firewall":false}`, true, false},
		{"kill switch off", "vpn", `{"kill-switch":false,"kill-switch-firewall":true}`, true, false},
		{"a proxy mode has no kill switch", "system-proxy", `{"kill-switch":true,"kill-switch-firewall":true}`, true, false},
		{"not elevated", "vpn", `{"kill-switch":false}`, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			isAdmin = func() bool { return c.elevated }
			got, err := (&CoreService{}).NeedAdminBgService(context.Background(), &NeedAdminBgServiceRequest{
				ServiceMode:         c.mode,
				HiddifySettingsJson: c.settings,
			})
			if err != nil {
				t.Fatal(err)
			}
			// needed or runs: whether the service is installed on this machine is not the test's
			if service := got.Decision == needed || got.Decision == runs; service != c.service || (!service && got.Decision != no) {
				t.Fatalf("decision %v, want the service: %v", got.Decision, c.service)
			}
		})
	}
}
