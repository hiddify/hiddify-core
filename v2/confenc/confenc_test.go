package confenc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/schema"
)

func testKeys(t *testing.T) {
	t.Helper()
	private, public, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetPrivateKeyForTest(private, public))
}

// Whatever the encrypter writes opens again: every field it encrypts, with values of every kind, in a
// whole config, one outbound and a list of them, and once more after Reseal.
func TestFieldsRoundTrip(t *testing.T) {
	testKeys(t)
	outbound := map[string]any{"type": "x", "tag": "a", "server_port": 443, "tls": map[string]any{"enabled": true}}
	values := []any{"text", 7, true, []any{"a", "b"}, map[string]any{"password": "p", "list": []any{1}}}
	for i, field := range schema.SensitiveFields() {
		outbound[field] = values[i%len(values)]
		outbound["tls"].(map[string]any)[field] = values[(i+1)%len(values)]
	}
	for _, config := range []any{map[string]any{"outbounds": []any{outbound}, "endpoints": []any{outbound}, "log": map[string]any{}}, outbound, []any{outbound}} {
		plain, _ := json.Marshal(config)
		for _, password := range []string{"", "pw"} {
			sealed, err := EncryptFields(plain, Options{Password: password})
			if err != nil {
				t.Fatal(err)
			}
			opened, err := Open(sealed, password)
			if err != nil {
				t.Fatal(err)
			}
			want := plain
			if _, isList := config.([]any); isList {
				want = []byte(`{"outbounds":` + string(plain) + `}`)
			}
			if !sameJSON(t, opened.Content, want) {
				t.Fatalf("opened as %s, want %s", opened.Content, want)
			}
			again, err := opened.Reseal(opened.Content)
			if err != nil {
				t.Fatal(err)
			}
			if opened, err = Open(again, password); err != nil || !sameJSON(t, opened.Content, want) {
				t.Fatal("sealed again: ", err)
			}
		}
	}
}

func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		t.Fatalf("not JSON: %s, %s", a, b)
	}
	p, _ := json.Marshal(x)
	q, _ := json.Marshal(y)
	return string(p) == string(q)
}

// A password moved to the tag was shown as the proxy's name.
func TestEncryptedValueInAnotherField(t *testing.T) {
	testKeys(t)
	sealed, err := EncryptFields([]byte(`{"outbounds":[{"type":"socks","tag":"a","server":"s","password":"hidden-word"}]}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(sealed, &config); err != nil {
		t.Fatal(err)
	}
	password := config.Outbounds[0]["password"].(string)
	for _, moved := range []string{`"tag":"` + password + `"`, `"tag":"a","alpn":["` + password + `"]`} {
		text := strings.Replace(string(sealed), `"tag":"a"`, moved, 1)
		if _, err := Open([]byte(text), ""); err == nil || !strings.Contains(err.Error(), "never encrypted") || strings.Contains(err.Error(), "hidden-word") {
			t.Errorf("%s: %v", moved, err)
		}
	}
	// to another field that is encrypted, or in a list of one, it still opens
	for _, moved := range []string{`"tag":"a","username":"` + password + `"`, `"tag":"a","certificate":["` + password + `"]`} {
		if _, err := Open([]byte(strings.Replace(string(sealed), `"tag":"a"`, moved, 1)), ""); err != nil {
			t.Errorf("%s: %v", moved, err)
		}
	}
}
