package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/encodify"
	"github.com/stretchr/testify/require"
)

const secretProfile = `{"outbounds":[{"type":"socks","tag":"a","server":"hidden.example","server_port":1080,"password":"hidden-password","username":"u"}]}`

func protectedProfiles(t *testing.T) map[string]string {
	t.Helper()
	private, public, err := confenc.GenerateKeyPair()
	require.NoError(t, err)
	t.Cleanup(confenc.SetPrivateKeyForTest(private, public))
	full, err := confenc.EncryptFull([]byte(secretProfile), confenc.Options{Password: "provider"})
	require.NoError(t, err)
	fields, err := confenc.EncryptFields([]byte(secretProfile), confenc.Options{})
	require.NoError(t, err)
	wrapped, err := encodify.Encode([]byte(full), encodify.Options{Method: encodify.DefaultMethod, Lang: encodify.LangFa})
	require.NoError(t, err)
	return map[string]string{"full": full, "titled": "#profile-title: x\n" + full, "fields": string(fields), "full in an encodify text": wrapped}
}

// `parse` and `build` printed the plain config of an encrypted profile: only GenerateConfig refused,
// and not when the profile was inside an encodify text.
func TestAnEncryptedProfileIsNeverGivenOutAsText(t *testing.T) {
	ctx := testContext(t)
	for name, profile := range protectedProfiles(t) {
		require.True(t, Protected(ctx, []byte(profile)), name)

		_, err := ParseConfigBytes(ctx, &ReadOptions{Content: profile}, true, nil, false)
		require.ErrorIs(t, err, ErrProtected, name)
		_, err = BuildConfigJson(ctx, DefaultHiddifyOptions(), &ReadOptions{Content: profile})
		require.ErrorIs(t, err, ErrProtected, name)
		_, err = ParseBuildConfigBytes(ctx, DefaultHiddifyOptions(), &ReadOptions{Content: profile})
		require.ErrorIs(t, err, ErrProtected, name)

		path := filepath.Join(t.TempDir(), "profile")
		require.NoError(t, os.WriteFile(path, []byte(profile), 0o600))
		response, err := (&server{}).ParseConfig(ctx, &ParseConfigRequest{Path: path})
		require.NoError(t, err, name)
		require.Equal(t, ErrProtected.Error(), response.GetError(), name)
		kept, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, profile, string(kept), name)

		// it still runs
		options, err := ParseBuildConfig(ctx, DefaultHiddifyOptions(), &ReadOptions{Content: profile})
		require.NoError(t, err, name)
		built, err := options.MarshalJSONContext(ctx)
		require.NoError(t, err)
		require.Contains(t, string(built), "hidden.example", name)
	}

	require.False(t, Protected(ctx, []byte(secretProfile)))
	plain, err := ParseConfigBytes(ctx, &ReadOptions{Content: secretProfile}, true, nil, false)
	require.NoError(t, err)
	require.Contains(t, string(plain), "hidden.example")
	_, err = BuildConfigJson(ctx, DefaultHiddifyOptions(), &ReadOptions{Content: secretProfile})
	require.NoError(t, err)
}

// The body of a subscription link that holds what the app shares with "Lock: All": no prefix, bare or
// disguised (hiddify-app #3155).
func TestASealedConfigWithoutItsPrefixIsRead(t *testing.T) {
	ctx := testContext(t)
	full := protectedProfiles(t)["full"]
	bare, ok := confenc.CutPrefix(full)
	require.True(t, ok)
	check := func(name, text string) {
		t.Helper()
		u, err := Unprotect(ctx, []byte(text))
		require.NoError(t, err, name)
		require.Equal(t, confenc.Full, u.Protection, name)
		require.Equal(t, full, string(u.Stored), name)
		require.JSONEq(t, secretProfile, string(u.Content), name)
		require.True(t, Protected(ctx, []byte(text)), name)
	}
	check("bare", bare+"\n")
	for _, method := range encodify.Methods {
		for _, lang := range encodify.Langs {
			for _, content := range []string{bare, full} {
				text, err := encodify.Encode([]byte(content), encodify.Options{Method: method, Lang: lang})
				require.NoError(t, err)
				check(string(method)+" "+string(lang), text)
			}
		}
	}
}
