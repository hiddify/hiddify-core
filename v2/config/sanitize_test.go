package config

import (
	"strings"
	"testing"
)

// The link of a call is the key of its tunnel, and its cookies are a login; diagnostics had both.
func TestSanitizeConfigJSONHidesCalls(t *testing.T) {
	sanitized := string(SanitizeConfigJSON([]byte(`{"outbounds":[{"type":"call","platform":"vk","join_link":"https://vk.com/call/join/SECRETLINK","cookies":[{"name":"sid","value":"SECRETCOOKIE"}]}]}`)))
	for _, secret := range []string{"SECRETLINK", "SECRETCOOKIE"} {
		if strings.Contains(sanitized, secret) {
			t.Errorf("%s is in the diagnostics: %s", secret, sanitized)
		}
	}
	if !strings.Contains(sanitized, `"platform": "vk"`) {
		t.Errorf("the platform is gone: %s", sanitized)
	}
}
