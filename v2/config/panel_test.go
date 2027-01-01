package config

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"

	"github.com/hiddify/hiddify-core/v2/panel"
)

func sharingOptions() *HiddifyOptions {
	hopt := DefaultHiddifyOptions()
	hopt.AllowConnectionFromLAN = true
	hopt.LanSharingPort = 12338
	hopt.Panel = PanelOptions{
		Users:         []panel.User{{ID: "1", Name: "Sara", Password: "nine-Green-7-boats"}},
		Hysteria2Port: 12341, VLESSPort: 12343, ShadowsocksPort: 12344, IKEv2: true,
		Certificates: &panel.Certificates{Secret: "s", VLESSPrivate: "private-part", IKEv2Cert: "cert", IKEv2Key: "key"},
	}
	return hopt
}

func TestPanelPortsDiffer(t *testing.T) {
	hopt := sharingOptions()
	require.NoError(t, addPanel(&option.Options{}, hopt))
	hopt.Panel.VLESSPort = hopt.LanSharingPort
	require.ErrorContains(t, addPanel(&option.Options{}, hopt), "the connection sharing and VLESS have the same port, 12338")
	hopt = sharingOptions()
	hopt.Panel.ShadowsocksPort = panel.DefaultPagePort
	require.ErrorContains(t, addPanel(&option.Options{}, hopt), "the same port")
	hopt = sharingOptions()
	hopt.Panel.Hysteria2Port = 12343 // UDP beside TCP
	hopt.LanSharingPort = hopt.MixedPort
	require.NoError(t, addPanel(&option.Options{}, hopt))
	hopt.Panel.VLESSPort = hopt.MixedPort
	require.ErrorContains(t, addPanel(&option.Options{}, hopt), "the same port")
}

func TestSharingPortHasPasswordsOfItsOwn(t *testing.T) {
	hopt := sharingOptions()
	users := sharedUsers(hopt)
	last := users[len(users)-1]
	require.Equal(t, "Sara", last.Username)
	require.Equal(t, hopt.Panel.Certificates.SOCKSPassword(hopt.Panel.Users[0]), last.Password)
	require.NotEqual(t, hopt.Panel.Users[0].Password, last.Password)
}

// The allowed addresses and the trusted Wi-Fi are for IKEv2 too, whose clients have another address in the tunnel.
func TestIKEv2KeepsTheSharingLimits(t *testing.T) {
	hopt := sharingOptions()
	hopt.LanSharingAllowedIPs = []string{"192.168.1.9"}
	hopt.LanSharingTrustedWifi = []string{"Home"}
	options := &option.Options{}
	require.NoError(t, addPanel(options, hopt))
	require.Len(t, options.Endpoints, 1)
	listen := options.Endpoints[0].Options.(*option.IKEv2ServerEndpointOptions).ListenOptions
	require.True(t, listen.PrivateSourceOnly)
	require.Contains(t, *listen.AllowedSourceIPs, netip.MustParsePrefix("192.168.1.9/32"))
	rules, err := lanSharingGuardRules(options, hopt)
	require.NoError(t, err)
	content, err := json.Marshal(rules)
	require.NoError(t, err)
	var wifi, addresses string
	for _, rule := range rules {
		one, _ := json.Marshal(rule)
		if strings.Contains(string(one), "Home") {
			wifi = string(one)
		} else {
			addresses = string(one)
		}
	}
	require.Contains(t, wifi, EndpointPanelIKEv2Tag, string(content))
	require.NotContains(t, addresses, "ikev2")
	require.Contains(t, addresses, InboundPanelVLESSTag)
}

func TestDiagnosticsHideThePanelKeys(t *testing.T) {
	options := &option.Options{}
	require.NoError(t, addPanel(options, sharingOptions()))
	for _, inbound := range options.Inbounds {
		if inbound.Type != C.TypeVLESS {
			continue
		}
		content, err := json.Marshal(inbound.Options)
		require.NoError(t, err)
		require.Contains(t, string(content), "private-part")
		require.NotContains(t, string(SanitizeConfigJSON(content)), "private-part")
	}
}

// A name that leads to this device or its network passes the rules on addresses, unless it is looked up before them.
func TestNamesOfAllPeopleAreLookedUp(t *testing.T) {
	hopt := sharingOptions()
	options := &option.Options{Inbounds: []option.Inbound{{Type: C.TypeMixed, Tag: InboundLanSharingTag + "0.0.0.0"}}}
	require.NoError(t, addPanel(options, hopt))
	rules := panelGuardRules(options, hopt)
	require.Equal(t, C.RuleActionTypeResolve, rules[0].DefaultOptions.Action)
	require.Contains(t, rules[0].DefaultOptions.Inbound, InboundLanSharingTag+"0.0.0.0")
	require.Contains(t, rules[0].DefaultOptions.Inbound, InboundPanelVLESSTag)
}

// It has the keys and passwords of every server.
func TestRunningConfigIsTheUsersAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "current-config.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	require.NoError(t, SaveCurrentConfig(context.Background(), path, option.Options{}))
	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}
