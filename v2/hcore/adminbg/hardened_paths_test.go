package adminbg

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
)

// A program of the user's sent the root engine the settings, and with them the file it wrote its log to
// and one it read. encoding/json takes the names in any case, the last one winning.
func TestThePrivilegedEngineTakesNoPath(t *testing.T) {
	hardened, err := hardenedSettings(&Options{SettingsJSON: `{
		"log-file":"/etc/evil", "LOG-FILE":"/etc/evil", "log-level":"trace", "enable-full-config":true,
		"enable-tun-ſervice":true, "Enable-Tun-Service":true, "Allow-Connection-From-LAN":true, "tproxy-port":1, "TPROXY-PORT":1,
		"chain-status":"extra-security",
		"extra-security":{"mode":"profile","profile":{"id":"a","path":"/root/secret","Path":"/root/secret"}},
		"Unblocker":{"mode":"profile","PROFILE":{"content":"kept","path":"/root/secret"}}}`})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(hardened, "evil") || strings.Contains(hardened, "/root/secret") {
		t.Fatalf("a path is left: %s", hardened)
	}
	options := config.DefaultHiddifyOptions()
	if err := json.Unmarshal([]byte(hardened), options); err != nil {
		t.Fatal(err)
	}
	if options.LogFile != "data/box.log" || options.ExtraSecurity.Profile.Path != "" || options.Unblocker.Profile.Path != "" {
		t.Fatalf("log %q, hops %+v %+v", options.LogFile, options.ExtraSecurity.Profile, options.Unblocker.Profile)
	}
	if options.EnableFullConfig {
		t.Fatal("root runs the inbounds a profile brings")
	}
	if options.EnableTunService || options.AllowConnectionFromLAN || options.TProxyPort != 0 || !options.EnableTun {
		t.Fatalf("a setting written in another case is not hardened: %+v", options.InboundOptions)
	}
	if options.LogLevel != "trace" || options.Unblocker.Profile.Content != "kept" || *options.ExtraSecurity.Profile.ID != "a" {
		t.Fatalf("a setting of the user's is lost: %s", hardened)
	}

	if _, err := hardenedSettings(&Options{SettingsJSON: "null"}); err != nil {
		t.Fatal(err)
	}
}
