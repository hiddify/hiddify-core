package hcore

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/encodify"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/sagernet/sing-box/hiddify/redact"
	"github.com/sagernet/sing-box/option"
)

// While an encrypted profile runs, its plain config stays in memory: it is
// not saved as current-config.json, not dumped in debug, not kept in the
// last start request, the sing-box log file is off, and its server
// addresses, names and secrets are hidden in the log lines the app gets.
//
// What is hidden is kept in hiddify/redact of sing-box, which hides it in the ways out of its own too.

// protectedRun reports whether the running profile is encrypted.
func protectedRun() bool { return redact.Active() }

type protectedSourceKey struct{}

// withProtectedSource marks a start whose request holds an already built, so plain, config of an
// encrypted profile (the standalone mode): it is protected as that profile is.
func withProtectedSource(ctx context.Context) context.Context {
	return context.WithValue(ctx, protectedSourceKey{}, true)
}

// isProtectedContent reports whether a start request's profile is encrypted.
func isProtectedContent(ctx context.Context, in *StartRequest) bool {
	if marked, _ := ctx.Value(protectedSourceKey{}).(bool); marked {
		return true
	}
	content, err := config.ReadContent(ctx, &config.ReadOptions{Content: in.ConfigContent, Path: in.ConfigPath})
	return err == nil && config.Protected(ctx, content)
}

// protectRun records whether the config about to run is protected, and
// prepares it: no log file, and the redactor for log lines.
func protectRun(ctx context.Context, protected bool, options *option.Options) {
	if !protected {
		redact.Set(nil)
		return
	}
	if options.Log != nil {
		options.Log.Output = os.DevNull
	}
	if options.Experimental != nil && options.Experimental.CacheFile != nil {
		options.Experimental.CacheFile.StoreDNS = false // the servers' names and addresses
	}
	proxies := option.Options{Outbounds: options.Outbounds, Endpoints: options.Endpoints}
	content, _ := proxies.MarshalJSONContext(ctx)
	redact.Set(redact.New(confenc.SecretStrings(content)))
}

// protectedConfigError is why an encrypted profile could not be read or built, without the values the
// reason may quote.
func protectedConfigError(ctx context.Context, in *StartRequest, err error) error {
	content, readErr := config.ReadContent(ctx, &config.ReadOptions{Content: in.ConfigContent, Path: in.ConfigPath})
	if readErr != nil {
		return err
	}
	opened, openErr := config.Unprotect(ctx, content)
	if openErr != nil {
		return err // it was not opened: there is nothing to tell
	}
	return redact.New(confenc.SecretStrings(opened.Content)).Error(err)
}

// saveCurrentConfig writes data/current-config.json, unless the running
// profile is encrypted: then any older copy is removed.
func saveCurrentConfig(ctx context.Context, path string, options option.Options) {
	if protectedRun() {
		os.Remove(path)
		return
	}
	config.SaveCurrentConfig(ctx, path, options)
}

// lastStartContent is what the last start request keeps of the config:
// an encrypted content as it is, never the plain config of an encrypted profile.
func lastStartContent(in *StartRequest) string {
	if protectedRun() && confenc.Detect([]byte(in.ConfigContent)) == confenc.None {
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
		opened, err := confenc.Reveal(u.Stored, in.Password)
		if err != nil {
			return failed(err)
		}
		u = &config.Unprotected{Stored: opened.Content, Content: opened.Content}
	}
	ctx, skipped := config.WithSkippedLinks(ctx)
	normalized, err := config.ParseConfigBytes(ctx, &config.ReadOptions{Content: string(u.Content)}, true, static.settings(), false)
	if err != nil {
		if u.Protection != confenc.None {
			err = redact.New(confenc.SecretStrings(u.Content)).Error(err)
		}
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
		Skipped:       skippedLinks(skipped.Links),
	}, nil
}

func skippedLinks(links []ray2sing.SkippedLink) []*SkippedLink {
	list := make([]*SkippedLink, len(links))
	for i, link := range links {
		list[i] = &SkippedLink{Number: int32(link.Number), Reason: link.Reason}
	}
	return list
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
	// first: a bare envelope can look like a locked encodify text by chance, and one that opens is none
	if confenc.IsEnvelope(resp.Content) {
		if opened, _, err := confenc.OpenEnvelope(resp.Content, in.Secrets...); err == nil {
			return openedEnvelope(resp, opened), nil
		}
	}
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
		case errors.Is(err, confenc.ErrOtherRecipient):
			return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_OTHER_DEVICE}, nil
		case err != nil:
			// this build has no app private key: hand it on with its
			// prefix, so the app says the text is encrypted and this build cannot open it, rather
			// than that no server was found
			rest, _ := confenc.CutPrefix(string(resp.Content))
			full := confenc.FullPrefix + rest
			return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_DECODED, Content: []byte(full)}, nil
		}
		return openedEnvelope(resp, opened), nil
	}
	return resp, nil
}

// openedEnvelope is resp with what an envelope held.
func openedEnvelope(resp *EncodifyDecodeResponse, opened []byte) *EncodifyDecodeResponse {
	// a link stays encrypted, so the app adds it as an encrypted subscription and never shows it
	content, err := confenc.HideLink(opened)
	if err != nil {
		return &EncodifyDecodeResponse{Status: EncodifyStatus_ENCODIFY_NOT_ENCODED}
	}
	resp.Content, resp.Locked = content, true
	return resp
}

// DeviceKey gives the public key of this device, which it makes when there is none yet, or a new
// one in its place. The private key stays in the core.
func (s *CoreService) DeviceKey(ctx context.Context, in *DeviceKeyRequest) (*DeviceKeyResponse, error) {
	read := confenc.DevicePublicKey
	if in.Renew {
		read = confenc.RenewDeviceKey
	}
	key, err := read()
	if err != nil {
		return &DeviceKeyResponse{Error: err.Error()}, nil
	}
	return &DeviceKeyResponse{PublicKey: key}, nil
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
	resp.IsLink = prot == confenc.Full && confenc.IsSubscriptionLink(opened.Content)
	return resp, nil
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
	if !confenc.IsSubscriptionLink(opened.Content) {
		return "", errors.New("the encrypted content is not a subscription link")
	}
	return strings.TrimSpace(string(opened.Content)), nil
}
