//go:build windows

package adminbgservice

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
)

// The rules as the Windows firewall has them. It needs administrator rights and HIDDIFY_FIREWALL_TEST=1, as it changes the
// firewall of this computer for a moment.
func TestWindowsFirewallRules(t *testing.T) {
	if os.Getenv("HIDDIFY_FIREWALL_TEST") == "" {
		t.Skip("HIDDIFY_FIREWALL_TEST is not set")
	}
	firewall := windowsLanFirewall{}
	show := func() string {
		output, err := exec.Command("powershell", "-NoProfile", "-Command",
			`Get-NetFirewallRule -DisplayName 'Hiddify*sharing*' -ErrorAction SilentlyContinue | Sort-Object DisplayName | ForEach-Object { $p = $_ | Get-NetFirewallPortFilter; $a = $_ | Get-NetFirewallAddressFilter; "$($_.DisplayName)|$($p.Protocol)|$($p.LocalPort -join ',')|$($a.RemoteAddress -join ',')" }`).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(output))
		}
		return strings.TrimSpace(strings.ReplaceAll(string(output), "\r", ""))
	}
	defer func() { _ = firewall.Remove() }()
	if err := firewall.Allow(adminbg.Ports{TCP: "12338,12342", UDP: "12341"}); err != nil {
		t.Fatal(err)
	}
	local := show()
	t.Log(local)
	lines := strings.Split(local, "\n")
	if len(lines) != 2 {
		t.Fatal("rules: ", local)
	}
	for _, line := range lines {
		for _, network := range []string{"LocalSubnet", "10.0.0.0", "172.16.0.0", "192.168.0.0", "fc00::"} {
			if !strings.Contains(line, network) {
				t.Errorf("%s is not in %s", network, line)
			}
		}
	}
	if err := firewall.Allow(adminbg.Ports{TCP: "12338", OpenTCP: "12342", OpenUDP: "12341"}); err != nil {
		t.Fatal(err)
	}
	open := show()
	t.Log(open)
	if !strings.Contains(open, "Hiddify internet sharing|TCP|12342|Any") || !strings.Contains(open, "Hiddify internet sharing (UDP)|UDP|12341|Any") ||
		!strings.Contains(open, "Hiddify LAN sharing|TCP|12338|") || strings.Contains(open, "12338|Any") {
		t.Fatal("rules: ", open)
	}
	if err := firewall.Remove(); err != nil {
		t.Fatal(err)
	}
	if left := show(); left != "" {
		t.Fatal("left: ", left)
	}
}
