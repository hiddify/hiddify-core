package hcore

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/encodify"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/hiddify/redact"
	"github.com/stretchr/testify/require"
)

const hiddenProfile = `{"outbounds":[{"type":"socks","tag":"a","server":"hidden.example","server_port":1080}]}`

func encryptedProfiles(t *testing.T, password string) map[string]string {
	t.Helper()
	private, public, err := confenc.GenerateKeyPair()
	require.NoError(t, err)
	t.Cleanup(confenc.SetPrivateKeyForTest(private, public))
	full, err := confenc.EncryptFull([]byte(hiddenProfile), confenc.Options{Password: password})
	require.NoError(t, err)
	fields, err := confenc.EncryptFields([]byte(hiddenProfile), confenc.Options{Password: password})
	require.NoError(t, err)
	return map[string]string{"full": full, "fields": string(fields)}
}

// Unlock with no password opened the profile with the app key, and gave out and saved its plain config.
func TestUnlockTakesTheProvidersPassword(t *testing.T) {
	previous := static.HiddifyOptions.Load()
	t.Cleanup(func() { static.HiddifyOptions.Store(previous) })
	static.HiddifyOptions.Store(config.DefaultHiddifyOptions())
	ctx := libbox.BaseContext(nil)
	for _, provider := range []string{"", "provider"} {
		for name, profile := range encryptedProfiles(t, provider) {
			path := filepath.Join(t.TempDir(), "profile.json")
			for _, password := range []string{"", "wrong"} {
				response, err := Parse(ctx, &ParseRequest{Content: profile, ConfigPath: path, Unlock: true, Password: password})
				require.ErrorIs(t, err, confenc.ErrWrongPassword, name)
				require.True(t, response.NeedPassword, name)
				require.Empty(t, response.Content, name)
				require.NoFileExists(t, path, name)
			}
			response, err := Parse(ctx, &ParseRequest{Content: profile, ConfigPath: path})
			require.NoError(t, err, name)
			require.NotContains(t, response.Content, "hidden.example", name)
			stored, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NotContains(t, string(stored), "hidden.example", name)

			if provider == "" {
				continue
			}
			response, err = Parse(ctx, &ParseRequest{Content: profile, Unlock: true, Password: provider})
			require.NoError(t, err, name)
			require.Contains(t, response.Content, "hidden.example", name)
		}
	}
}

// The standalone mode (`HiddifyCli run`) starts an already built config, which was taken for a plain
// profile: current-config.json and the last start request held it.
func TestStandaloneKeepsAnEncryptedProfileProtected(t *testing.T) {
	previous := static.HiddifyOptions.Load()
	t.Cleanup(func() {
		static.HiddifyOptions.Store(previous)
		redact.Set(nil)
	})
	ctx := libbox.BaseContext(nil)
	profiles := encryptedProfiles(t, "")
	profiles["plain"] = hiddenProfile
	for name, profile := range profiles {
		dir := t.TempDir()
		source := filepath.Join(dir, "profile")
		require.NoError(t, os.WriteFile(source, []byte(profile), 0o600))
		built, err := readAndBuildConfig(ctx, "", source, nil)
		require.NoError(t, err, name)
		require.Equal(t, name != "plain", built.Protected, name)

		static.HiddifyOptions.Store(built.HiddifyHiddifyOptions)
		request := &StartRequest{ConfigContent: built.Config, EnableRawConfig: true}
		start := ctx
		if built.Protected {
			start = withProtectedSource(ctx)
		}
		options, err := buildConfigToRun(start, request, static.settings())
		require.NoError(t, err, name)
		saved := filepath.Join(dir, "current-config.json")
		require.NoError(t, os.WriteFile(saved, []byte("older"), 0o600))
		saveCurrentConfig(ctx, saved, *options)
		if name == "plain" {
			require.FileExists(t, saved)
			require.NotEmpty(t, lastStartContent(request))
			continue
		}
		require.NoFileExists(t, saved, name)
		require.Empty(t, lastStartContent(request), name)
		require.Equal(t, "dial ***", redact.String("dial hidden.example"), name)
		_, err = BuildConfigJson(start, request)
		require.ErrorIs(t, err, config.ErrProtected, name)
	}
}

// A hot reload to a plain profile that failed stopped hiding the values of the encrypted one, which
// went on running.
func TestAFailedHotReloadKeepsTheRunningProfileHidden(t *testing.T) {
	t.Cleanup(func() { redact.Set(nil) })
	profiles := encryptedProfiles(t, "")
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "data"), 0o755))
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: hotReloadSettings(t, freeTCPPort(t), "warn")}, false)
	require.NoError(t, err)
	t.Cleanup(func() { Stop() })
	_, err = StartService(static.BaseContext, &StartRequest{ConfigContent: profiles["fields"]})
	require.NoError(t, err)
	require.Equal(t, "***", redact.String("hidden.example"))

	plain := &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))}
	cancelled, cancel := context.WithCancel(static.BaseContext)
	cancel()
	static.lock.Lock()
	_, err = reloadRunning(cancelled, plain, static.settings())
	static.lock.Unlock()
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, "***", redact.String("hidden.example"))

	_, err = Stop()
	require.NoError(t, err)
	_, err = StartService(static.BaseContext, plain)
	require.NoError(t, err)
	require.False(t, redact.Active(), "the plain profile runs now")
}

func TestAnErrorOfAnEncryptedProfileHidesItsValues(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	profile := encryptedProfiles(t, "")["full"]
	err := protectedConfigError(ctx, &StartRequest{ConfigContent: profile}, errors.New("bad server hidden.example"))
	require.EqualError(t, err, "bad server ***")
}

// A bare envelope that looks like a locked encodify text by chance opens without asking for a password.
func TestABareEnvelopeIsNotTakenForALockedText(t *testing.T) {
	private, public, err := confenc.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(confenc.SetPrivateKeyForTest(private, public))
	const plain = `{"outbounds":[{"type":"direct","tag":"a"}]}`
	for i := 0; i < 200000; i++ {
		text, err := confenc.EncryptEnvelope([]byte(plain), "", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := encodify.Decode(text, "hwid"); err != encodify.ErrNeedSecret {
			continue
		}
		r, err := (&CoreService{}).EncodifyDecode(context.Background(), &EncodifyDecodeRequest{Text: text, Secrets: []string{"hwid"}})
		if err != nil || r.Status != EncodifyStatus_ENCODIFY_DECODED || string(r.Content) != plain {
			t.Fatalf("try %d: %v %v %q", i, err, r.Status, r.Content)
		}
		return
	}
	t.Skip("no envelope looked like a locked text")
}

// What the app shares with "Lock: All" has no prefix. Pasted (EncodifyDecode) or downloaded (Parse), it
// is added and stays locked (hiddify-app #3155).
func TestASharedLockedProfileIsReadAgain(t *testing.T) {
	previous := static.HiddifyOptions.Load()
	t.Cleanup(func() { static.HiddifyOptions.Store(previous) })
	static.HiddifyOptions.Store(config.DefaultHiddifyOptions())
	ctx := libbox.BaseContext(nil)
	full := encryptedProfiles(t, "")["full"]
	bare, _ := confenc.CutPrefix(full)
	texts := map[string]string{"normal": bare}
	for _, method := range encodify.Methods {
		for _, lang := range encodify.Langs {
			for name, content := range map[string]string{"bare": bare, "prefixed": full} {
				text, err := encodify.Encode([]byte(content), encodify.Options{Method: method, Lang: lang})
				require.NoError(t, err)
				texts[string(method)+" "+string(lang)+" "+name] = text
			}
		}
	}
	for name, text := range texts {
		pasted, err := (&CoreService{}).EncodifyDecode(ctx, &EncodifyDecodeRequest{Text: text, Secrets: []string{"hwid"}})
		require.NoError(t, err, name)
		require.Equal(t, EncodifyStatus_ENCODIFY_DECODED, pasted.Status, name)
		require.Equal(t, full, string(pasted.Content), name)

		path := filepath.Join(t.TempDir(), "profile.json")
		response, err := Parse(ctx, &ParseRequest{Content: text, ConfigPath: path})
		require.NoError(t, err, name)
		require.Equal(t, Protection(confenc.Full), response.Protection, name)
		require.Empty(t, response.Content, name)
		stored, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, full, string(stored), name)
	}
}

// The text the app shares with an opening password could be pasted, but a subscription that served it
// failed with "none of the 1 lines is a config" (hiddify-app#3185).
func TestParseOpensAnEnvelope(t *testing.T) {
	previous := static.HiddifyOptions.Load()
	t.Cleanup(func() { static.HiddifyOptions.Store(previous) })
	static.HiddifyOptions.Store(config.DefaultHiddifyOptions())
	ctx := libbox.BaseContext(nil)
	profiles := encryptedProfiles(t, "")
	profiles["plain"] = hiddenProfile
	for name, inner := range profiles {
		envelope, err := confenc.EncryptEnvelope([]byte(inner), "", "open-me")
		require.NoError(t, err)
		texts := map[string]string{"bare": envelope, "prefixed": confenc.FullPrefix + envelope}
		for _, method := range []encodify.Method{"letters", "mini", "compact", "sentence", "stealth", "zwc"} {
			text, err := encodify.Encode([]byte(envelope), encodify.Options{Method: method, Lang: "en"})
			require.NoError(t, err)
			texts[string(method)] = text
		}
		for form, text := range texts {
			at := name + " " + form
			path := filepath.Join(t.TempDir(), "profile.json")
			// a file on a server usually ends with a new line
			for _, password := range []string{"", "wrong"} {
				response, err := Parse(ctx, &ParseRequest{Content: text + "\n", ConfigPath: path, Hwid: "device", Password: password})
				require.ErrorIs(t, err, config.ErrNeedPassword, at)
				require.True(t, response.NeedPassword, at)
				require.NoFileExists(t, path, at)
			}
			for _, secrets := range []*ParseRequest{{Hwid: "device", Password: "open-me"}, {Hwid: "open-me"}} {
				secrets.Content, secrets.ConfigPath = text+"\n", path
				response, err := Parse(ctx, secrets)
				require.NoError(t, err, at)
				require.Equal(t, name != "plain", response.Protection != Protection_PROTECTION_NONE, at)
				stored, err := os.ReadFile(path)
				require.NoError(t, err)
				if name != "plain" {
					require.NotContains(t, string(stored), "hidden.example", at)
				}
				// the stored profile opens with no password
				_, err = Parse(ctx, &ParseRequest{Content: string(stored)})
				require.NoError(t, err, at)
			}
		}
	}
}

// Base64 of links whose first byte reads as an envelope's header is still a subscription.
func TestLinksThatLookLikeAnEnvelopeAreRead(t *testing.T) {
	encryptedProfiles(t, "")
	links := "//profile-title: some\nvless://b831381d-6324-4d53-ad4f-8cda48b30811@example.com:443?security=tls&type=tcp#a"
	text := base64.RawURLEncoding.EncodeToString([]byte(links))
	require.True(t, confenc.IsEnvelope([]byte(text)))
	_, err := Parse(libbox.BaseContext(nil), &ParseRequest{Content: text})
	require.NoError(t, err)
}
