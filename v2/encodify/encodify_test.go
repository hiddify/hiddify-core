package encodify

import (
	"bytes"
	"errors"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func TestEveryMethodRoundTrips(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	random := make([]byte, 700)
	r.Read(random)
	for _, content := range [][]byte{[]byte("vless://id@203.0.113.1:443#n"), []byte(`{"a":1}`), random} {
		for _, method := range Methods {
			for _, lang := range Langs {
				for _, secret := range []string{"", "secret"} {
					if method == MethodCompressed && secret != "" {
						continue
					}
					text, err := Encode(content, Options{Method: method, Lang: lang, Secret: secret})
					if err != nil {
						t.Fatal(err)
					}
					if result, err := Decode(text, secret); err != nil || !bytes.Equal(result.Content, content) {
						t.Errorf("%s %s secret %q: %v", method, lang, secret, err)
					}
				}
			}
		}
	}
}

// The longest mini text that can be written can be read, and one that could not is refused.
func TestMiniLength(t *testing.T) {
	content := make([]byte, 38000)
	rand.New(rand.NewSource(1)).Read(content)
	text, err := Encode(content, Options{Method: MethodMini, Lang: LangEn})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := Decode(text); err != nil || !bytes.Equal(result.Content, content) {
		t.Fatal(err)
	}
	frame := bytes.Repeat([]byte{0xff}, miniMaxCode*5/8)
	text, err = encodeMini(frame, LangEn, "{}")
	if err != nil || len(text) > miniMaxCode {
		t.Fatalf("a code of %d letters: %v", len(text), err)
	}
	if _, err = encodeMini(append(frame, 0), LangEn, ""); !errors.Is(err, errMiniTooLong) {
		t.Fatal(err)
	}
}

// 3 MB of letters took over 2 minutes.
func TestLongWordIsQuick(t *testing.T) {
	start := time.Now()
	if _, err := Decode(strings.Repeat("dmVzc", 600000) + "+"); !errors.Is(err, ErrNotEncoded) {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("took %v", took)
	}
}
