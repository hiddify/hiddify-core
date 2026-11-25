package adminbgservice

import (
	"context"
	"fmt"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/killswitch"
)

// KillSwitchCommand is `admin_bgservice killswitch release|status`: the way out when the kill
// switch's firewall keeps the computer offline and the app cannot remove it (not installed any
// more, or broken). It asks the running service first, which needs only the control secret; without
// one it works on the firewall itself, which needs administrator rights.
func KillSwitchCommand(action string) (string, error) {
	switch action {
	case "release", "status":
	default:
		return "", fmt.Errorf("usage: admin_bgservice killswitch release|status")
	}
	if response, err := askServiceKillSwitch(action); err == nil {
		if action == "release" && response.GetMessage() != "OK" {
			return "", fmt.Errorf("the VPN service could not remove the kill switch firewall: %s", response.GetMessage())
		}
		return killSwitchLine(response.GetKillSwitchFirewall(), response.GetKillSwitchDetail()), nil
	}
	firewall := killswitch.New(controlDataDir())
	if action == "release" {
		if err := firewall.Release(); err != nil {
			return "", fmt.Errorf("remove the kill switch firewall (run it as administrator or root): %w", err)
		}
	}
	active, err := firewall.Active()
	if err != nil {
		return "", err
	}
	return killSwitchLine(active, ""), nil
}

func askServiceKillSwitch(action string) (*AdminBgResponse, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, ctx, err := dialTunnel(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	client := NewHiddifyAdminBGClient(conn)
	if action == "release" {
		return client.ReleaseKillSwitch(ctx, &hcommon.Empty{})
	}
	return client.Status(ctx, &hcommon.Empty{})
}

func killSwitchLine(active bool, detail string) string {
	line := "kill switch firewall: not in place"
	if active {
		line = "kill switch firewall: in place"
	}
	if detail != "" {
		line += " (" + detail + ")"
	}
	return line
}
