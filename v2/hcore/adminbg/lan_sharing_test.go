package adminbg

import (
	"encoding/json"
	"testing"
)

// A root engine is reached from the local network only on the port that asks for a password (#3107).
func TestLanSharingOfThePrivilegedEngine(t *testing.T) {
	for name, test := range map[string]struct {
		settings string
		port     uint16
	}{
		"shared":           {`{"allow-connection-from-lan":true,"lan-sharing-port":12338,"lan-sharing-password":"s"`, 12338},
		"without a secret": {`{"allow-connection-from-lan":true,"lan-sharing-port":12338`, 0},
		"without a port":   {`{"allow-connection-from-lan":true,"lan-sharing-port":0,"lan-sharing-password":"s"`, 0},
		"off":              {`{"lan-sharing-port":12338,"lan-sharing-password":"s"`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			settings := test.settings + `,"tproxy-port":1,"redirect-port":2,"direct-port":3}`
			if port := SharedPort(settings); port != test.port {
				t.Fatalf("shared port %d, want %d", port, test.port)
			}
			hardened, err := hardenedSettings(&Options{SettingsJSON: settings})
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(hardened), &got); err != nil {
				t.Fatal(err)
			}
			if got["allow-connection-from-lan"] != (test.port > 0) || got["tproxy-port"] != 0.0 {
				t.Fatalf("settings %v", got)
			}
			if test.port > 0 && (got["redirect-port"] != 0.0 || got["direct-port"] != 0.0) {
				t.Fatalf("a port without a password is open to the network: %v", got)
			}
		})
	}
}
