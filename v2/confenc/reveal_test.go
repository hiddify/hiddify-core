package confenc

import (
	"encoding/json"
	"testing"

	"github.com/sagernet/sing-box/hiddify/secret"
	"github.com/stretchr/testify/require"
)

const fieldsProfile = `{"outbounds":[{"type":"socks","tag":"a","server":"hidden.example","server_port":1080}]}`

// The app adds nothing to a config it reveals: without the provider's password there is no way.
func TestRevealTakesThePassword(t *testing.T) {
	testKeys(t)
	for _, password := range []string{"", "provider"} {
		full, err := EncryptFull([]byte(fieldsProfile), Options{Password: password})
		require.NoError(t, err)
		fields, err := EncryptFields([]byte(fieldsProfile), Options{Password: password})
		require.NoError(t, err)
		for _, content := range []string{full, string(fields)} {
			_, err = Reveal([]byte(content), "")
			require.ErrorIs(t, err, ErrWrongPassword)
			opened, err := Reveal([]byte(content), "provider")
			if password == "" {
				require.ErrorIs(t, err, ErrWrongPassword)
				continue
			}
			require.NoError(t, err)
			require.Contains(t, string(opened.Content), "hidden.example")
		}
	}
}

// A user who put a key of their own first in the list got every value sealed with it.
func TestResealNeverUsesAKeyTheUserAdded(t *testing.T) {
	testKeys(t)
	sealed, err := EncryptFields([]byte(fieldsProfile), Options{Password: "provider"})
	require.NoError(t, err)
	mine, err := secret.NewKey("", "mine")
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(sealed, &doc))
	doc[HeaderKey] = []any{mine.Header(), doc[HeaderKey]}
	edited, err := json.Marshal(doc)
	require.NoError(t, err)

	opened, err := Open(edited, "")
	require.NoError(t, err)
	stored, err := opened.Reseal(opened.Content)
	require.NoError(t, err)
	require.NotContains(t, string(stored), "hidden.example")
	_, err = Open(stored, "mine")
	require.ErrorIs(t, err, ErrWrongPassword)
	again, err := Open(stored, "")
	require.NoError(t, err, "it still runs")
	require.Contains(t, string(again.Content), "hidden.example")
}

func TestHideLink(t *testing.T) {
	testKeys(t)
	hidden, err := HideLink([]byte("https://example.com/sub\n"))
	require.NoError(t, err)
	require.Equal(t, Full, Detect(hidden))
	require.NotContains(t, string(hidden), "example.com")
	same, err := HideLink([]byte(fieldsProfile))
	require.NoError(t, err)
	require.Equal(t, fieldsProfile, string(same))
}
