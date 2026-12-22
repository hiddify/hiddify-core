package hcore

import (
	"context"
	"errors"
	"os"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/encodify"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/option"
)

// While an encrypted profile runs, its plain config stays in memory: it is
// not saved as current-config.json, not dumped in debug, not kept in the
// last start request, the sing-box log file is off, and its server
// addresses, names and secrets are hidden in the log lines the app gets.
// errEncryptedConfig refuses to hand out the plain config of an encrypted profile.
var errEncryptedConfig = errors.New("this profile is encrypted: its config cannot be shown")

var (
	protectedRun      atomic.Bool
	protectedRedactor atomic.Pointer[strings.Replacer]
)

// isProtectedContent reports whether a start request's profile is encrypted.
func isProtectedContent(ctx context.Context, in *StartRequest) bool {
	content, err := config.ReadContent(ctx, &config.ReadOptions{Content: in.ConfigContent, Path: in.ConfigPath})
	return err == nil && confenc.Detect(content) != confenc.None
}

// protectRun records whether the config about to run is protected, and
// prepares it: no log file, and the redactor for log lines.
func protectRun(ctx context.Context, protected bool, options *option.Options) {
	protectedRun.Store(protected)
	if !protected {
		protectedRedactor.Store(nil)
		return
	}
	if options.Log != nil {
		options.Log.Output = os.DevNull
	}
	proxies := option.Options{Outbounds: options.Outbounds, Endpoints: options.Endpoints}
	content, _ := proxies.MarshalJSONContext(ctx)
	secrets := confenc.SecretStrings(content)
	// longest first, so a host is hidden before a part of it
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	pairs := make([]string, 0, 2*len(secrets))
	for _, s := range secrets {
		pairs = append(pairs, s, "***")
	}
	protectedRedactor.Store(strings.NewReplacer(pairs...))
}

// redactProtected hides the running encrypted profile's secrets in a log line.
func redactProtected(message string) string {
	if r := protectedRedactor.Load(); r != nil {
		return r.Replace(message)
	}
	return message
}

// saveCurrentConfig writes data/current-config.json, unless the running
// profile is encrypted: then any older copy is removed.
func saveCurrentConfig(ctx context.Context, path string, options option.Options) {
	if protectedRun.Load() {
		os.Remove(path)
		return
	}
	config.SaveCurrentConfig(ctx, path, options)
}

// lastStartContent is what the last start request keeps of the config:
// an encrypted content as it is, never the plain config of an encrypted profile.
func lastStartContent(in *StartRequest) string {
	if protectedRun.Load() && confenc.Detect([]byte(in.ConfigContent)) == confenc.None {
		return ""
	}
	return in.ConfigContent
}

// parseProtected is Parse for every profile: it opens encodify and config
// encryption, validates in memory, and stores what may be stored.
func parseProtected(ctx context.Context, in *ParseRequest, path string) (*ParseResponse, error) {
	failed := func(err error) (*ParseResponse, error) {
		return &ParseResponse{
			ResponseCode: hcommon.ResponseCode_FAILED,
			Message:      err.Error(),
			NeedPassword: errors.Is(err, config.ErrNeedPassword) || errors.Is(err, confenc.ErrWrongPassword),
		}, err
	}
	raw, err := config.ReadContent(ctx, &config.ReadOptions{Content: in.Content, Path: path})
	if err != nil {
		return failed(err)
	}
	ctx = config.WithSecrets(ctx, config.Secrets{HWID: in.Hwid, Password: in.Password})
	u, err := config.Unprotect(ctx, raw)
	if err != nil {
		return failed(err)
	}
	if in.Unlock && u.Protection != confenc.None {
		opened, err := confenc.Open(u.Stored, in.Password)
		if err != nil {
			return failed(err)
		}
		u = &config.Unprotected{Stored: opened.Content, Content: opened.Content}
	}
	ctx, skipped := config.WithSkippedLinks(ctx)
	normalized, err := config.ParseConfigBytes(ctx, &config.ReadOptions{Content: string(u.Content)}, true, static.HiddifyOptions, false)
	if err != nil {
		return failed(err)
	}
	stored, returned := normalized, normalized
	switch u.Protection {
	case confenc.Fields:
		if stored, err = u.Opened.Reseal(normalized); err != nil {
			return failed(err)
		}
		returned = stored
	case confenc.Full:
		stored, returned = u.Stored, nil
	}
	if in.ConfigPath != "" {
		if err := os.WriteFile(in.ConfigPath, stored, 0o600); err != nil {
			return failed(err)
		}
	}
	return &ParseResponse{
		ResponseCode:  hcommon.ResponseCode_OK,
		Content:       string(returned),
		Protection:    Protection(u.Protection),
		HasPassword:   u.Protection != confenc.None && confenc.HasPasswordSlot(u.Stored),
		SkippedLinks:  int32(skipped.Count),
		SkippedReason: skipped.FirstReason,
	}, nil
}

func (s *CoreService) EncodifyEncode(ctx context.Context, in *EncodifyEncodeRequest) (*EncodifyEncodeResponse, error) {
	text, err := encodify.Encode(in.Content, encodify.Options{
		Method: encodify.Method(in.Method), Lang: encodify.Lang(in.Lang), Secret: in.Secret, Carrier: in.Carrier,
	})
	if err != nil {
		return &EncodifyEncodeResponse{Error: err.Error()}, nil
	}
	return &EncodifyEncodeResponse{Text: text}, nil
}

// EncodifyDecode decodes an encodify text, and opens an envelope (a text that needs its opening
// password), whether it came out of the encodify text or was pasted as it is. Secrets are tried in
// order for both: this device's HWID, then a password the user typed.
func (s *CoreService) EncodifyDecode(ctx context.Context, in *EncodifyDecodeRequest) (*EncodifyDecodeResponse, error) {
	resp := &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_DECODED, Content: []byte(in.Text)}
	res, err := encodify.Decode(in.Text, in.Secrets...)
	switch {
	case errors.Is(err, encodify.ErrNeedSecret):
		return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_NEED_PASSWORD}, nil
	case err == nil:
		resp.Content, resp.Method, resp.Lang, resp.Locked = res.Content, string(res.Method), string(res.Lang), res.Locked
	case confenc.IsEnvelope([]byte(in.Text)):
	default:
		if full, ok := bareSealed(in.Text); ok {
			return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_DECODED, Content: []byte(full)}, nil
		}
		return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_NOT_ENCODED}, nil
	}
	if confenc.IsEnvelope(resp.Content) {
		opened, _, err := confenc.OpenEnvelope(resp.Content, in.Secrets...)
		switch {
		case errors.Is(err, confenc.ErrNeedOpeningPassword):
			return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_NEED_PASSWORD}, nil
		case err != nil:
			// this build has no app private key (or it was sealed for another): hand it on with its
			// prefix, so the app says the text is encrypted and this build cannot open it, rather
			// than that no server was found
			rest, _ := confenc.CutPrefix(string(resp.Content))
			full := confenc.FullPrefix + rest
			return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_DECODED, Content: []byte(full)}, nil
		}
		resp.Content, resp.Locked = opened, true
		if isSubscriptionLink(opened) {
			// the link was shared encrypted: it stays encrypted (for this app's key), so the app adds
			// it as an encrypted subscription and never shows it
			sealed, err := confenc.EncryptFull(opened, confenc.Options{})
			if err != nil {
				return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_NOT_ENCODED}, nil
			}
			resp.Content = []byte(sealed)
		}
	}
	return resp, nil
}

// bareSealed gives back the prefix of a config encrypted for the app key that was shared without
// it, when this build opens it.
func bareSealed(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if _, prefixed := confenc.CutPrefix(t); prefixed || len(t) < 44 || strings.ContainsAny(t, " \n:/.{") {
		return "", false
	}
	full := confenc.FullPrefix + t
	if o, err := confenc.Open([]byte(full), ""); err != nil || o.Protection != confenc.Full {
		return "", false
	}
	return full, true
}

func (s *CoreService) ConfigEncrypt(ctx context.Context, in *ConfigEncryptRequest) (*ConfigEncryptResponse, error) {
	opt := confenc.Options{PublicKey: in.PublicKey, Password: in.Password}
	switch in.Mode {
	case "full":
		out, err := confenc.EncryptFull(in.Content, opt)
		if err != nil {
			return &ConfigEncryptResponse{Error: err.Error()}, nil
		}
		return &ConfigEncryptResponse{Content: out}, nil
	case "open": // an empty password: the app key alone opens it
		out, err := confenc.EncryptEnvelope(in.Content, in.PublicKey, in.Password)
		if err != nil {
			return &ConfigEncryptResponse{Error: err.Error()}, nil
		}
		return &ConfigEncryptResponse{Content: out}, nil
	case "fields", "":
		out, err := confenc.EncryptFields(encodify.CompactJSON(in.Content), opt)
		if err != nil {
			return &ConfigEncryptResponse{Error: err.Error()}, nil
		}
		return &ConfigEncryptResponse{Content: string(out)}, nil
	}
	return &ConfigEncryptResponse{Error: "mode must be fields, full or open"}, nil
}

func (s *CoreService) ConfigInspect(ctx context.Context, in *ConfigInspectRequest) (*ConfigInspectResponse, error) {
	resp := &ConfigInspectResponse{PublicKey: confenc.PublicKey(), CanOpen: confenc.CanOpen()}
	prot := confenc.Detect(in.Content)
	resp.Protection = Protection(prot)
	if prot == confenc.None {
		return resp, nil
	}
	resp.HasPassword = confenc.HasPasswordSlot(in.Content)
	opened, err := confenc.Open(in.Content, "")
	if err != nil {
		resp.Error = err.Error()
		return resp, nil
	}
	resp.IsLink = prot == confenc.Full && isSubscriptionLink(opened.Content)
	return resp, nil
}

func isSubscriptionLink(b []byte) bool {
	s := strings.TrimSpace(string(b))
	return !strings.ContainsAny(s, " \n") && (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://"))
}

// subscriptionTarget opens a subscription link encrypted with the app key
// ("henc://..."); the plain link stays inside the core.
func subscriptionTarget(link string) (string, error) {
	if confenc.Detect([]byte(link)) != confenc.Full {
		return link, nil
	}
	opened, err := confenc.Open([]byte(link), "")
	if err != nil {
		return "", err
	}
	if !isSubscriptionLink(opened.Content) {
		return "", errors.New("the encrypted content is not a subscription link")
	}
	return strings.TrimSpace(string(opened.Content)), nil
}
