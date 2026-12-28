package config

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/encodify"
)

// ErrNeedPassword: the content is an encodify text locked with a password
// that was not given (or was wrong).
var ErrNeedPassword = errors.New("the content is locked: enter its password")

// ErrProtected refuses to hand out the plain config of an encrypted profile.
var ErrProtected = errors.New("this profile is encrypted: its config cannot be shown")

// Protected reports whether content is an encrypted config, also inside an encodify text.
func Protected(ctx context.Context, content []byte) bool {
	u, err := decodeStored(ctx, content)
	return err == nil && confenc.Detect(u.Stored) != confenc.None
}

// refuseProtected is the gate of every function that gives out a config as text: an encrypted
// profile runs, but what it hides is never written or returned. A chain hop from an encrypted
// profile puts its secrets in the built config, so that is refused too (opt; nil when nothing is
// built).
func refuseProtected(ctx context.Context, input *ReadOptions, opt *HiddifyOptions) error {
	if input.Options == nil {
		content, err := ReadContent(ctx, input)
		if err != nil {
			return err
		}
		if Protected(ctx, content) {
			return ErrProtected
		}
	}
	if opt != nil && ChainProfileProtected(ctx, opt) {
		return ErrProtected
	}
	return nil
}

type secretsKey struct{}

// Secrets open an encodify text: the HWID first, then a password.
type Secrets struct {
	HWID     string
	Password string
}

// WithSecrets returns ctx carrying the secrets for encodify texts.
func WithSecrets(ctx context.Context, s Secrets) context.Context {
	return context.WithValue(ctx, secretsKey{}, s)
}

func secretsOf(ctx context.Context) Secrets {
	s, _ := ctx.Value(secretsKey{}).(Secrets)
	return s
}

// Unprotected is a content with encodify decoded and config encryption opened.
type Unprotected struct {
	// Stored is the content after encodify, still encrypted: what may be written to disk.
	Stored []byte
	// Content is the plain content, only for memory.
	Content    []byte
	Protection confenc.Protection
	Opened     *confenc.Opened
	Encodified bool
}

// Unprotect decodes an encodify text (trying no secret, the HWID, then the
// password of ctx), opens an envelope and opens config encryption with the app key. Content
// that is neither comes back as it is.
func Unprotect(ctx context.Context, content []byte) (*Unprotected, error) {
	u, err := decodeStored(ctx, content)
	if err != nil || confenc.Detect(u.Stored) == confenc.None {
		return u, err
	}
	opened, err := confenc.Open(u.Stored, "")
	if err != nil {
		return nil, err
	}
	u.Content, u.Protection, u.Opened = opened.Content, opened.Protection, opened
	return u, nil
}

// decodeStored is the first half of Unprotect: encodify is decoded, config encryption stays.
func decodeStored(ctx context.Context, content []byte) (*Unprotected, error) {
	u := &Unprotected{Stored: content, Content: content}
	opened, envelopeErr := openEnvelope(ctx, content)
	if opened != nil {
		u.Stored, u.Content = opened, opened
		return u, nil
	}
	if looksEncodified(content) {
		s := secretsOf(ctx)
		res, err := encodify.Decode(string(content), s.HWID, s.Password)
		switch {
		case err == nil:
			u.Stored, u.Content, u.Encodified = res.Content, res.Content, true
			opened, err := openEnvelope(ctx, res.Content)
			if err != nil {
				return nil, err
			}
			if opened != nil {
				u.Stored, u.Content = opened, opened
			}
			return u, nil
		case errors.Is(err, encodify.ErrNeedSecret):
			// A locked text can not be checked without its secret, and a text that is none can look like
			// one by chance. A locked text is no config, so one that reads as a config is not locked.
			if _, err := parseOpenedContent(ctx, content, DefaultHiddifyOptions(), false); err != nil {
				return nil, ErrNeedPassword
			}
		}
	}
	if envelopeErr != nil {
		// other base64 text can look like an envelope by chance: one that reads as a config is none
		if _, err := parseOpenedContent(ctx, content, DefaultHiddifyOptions(), false); err != nil {
			return nil, envelopeErr
		}
	}
	return u, nil
}

// openEnvelope opens content when it is an envelope, with the app key or this device's own, and the
// secrets of ctx when it has an opening password: so a subscription can send its content encrypted
// for one device. Comment lines ("#profile-title: ...") may stand before it. What it holds is then
// used as if it had come as it is. It returns nil when content is no envelope.
func openEnvelope(ctx context.Context, content []byte) ([]byte, error) {
	envelope := afterComments(content)
	if !confenc.IsEnvelope(envelope) {
		return nil, nil
	}
	s := secretsOf(ctx)
	opened, _, err := confenc.OpenEnvelope(envelope, s.HWID, s.Password)
	if errors.Is(err, confenc.ErrNeedOpeningPassword) {
		return nil, ErrNeedPassword
	}
	return opened, err
}

// afterComments is content from its first line that is neither empty nor a comment.
func afterComments(content []byte) []byte {
	for rest := content; len(rest) > 0; {
		line, next, _ := bytes.Cut(rest, []byte("\n"))
		line = bytes.TrimSpace(line)
		if len(line) > 0 && !bytes.HasPrefix(line, []byte("#")) && !bytes.HasPrefix(line, []byte("//")) {
			return rest
		}
		rest = next
	}
	return nil
}

// looksEncodified skips the encodify detection for content that is plainly
// a config: JSON, YAML, links (in base64 too), anything with a URL scheme in it, or an OpenVPN
// profile, whose certificates, being base64, can look like a locked text.
func looksEncodified(content []byte) bool {
	t := bytes.TrimSpace(content)
	if encodify.IsCompressedText(string(t)) {
		return true // gz:// and zstd:// look like links, but are compressed content
	}
	if len(t) == 0 || t[0] == '{' || t[0] == '[' || bytes.Contains(t, []byte("://")) {
		return false
	}
	if bytes.HasPrefix(t, []byte(confenc.FullPrefix)) || bytes.HasPrefix(t, []byte(confenc.LegacyPrefix)) {
		return false
	}
	if bytes.Contains(t, []byte("-----BEGIN ")) || isBase64Links(t) {
		return false
	}
	if strings.Contains(string(t), "\nproxies:") || bytes.HasPrefix(t, []byte("proxies:")) {
		return false
	}
	return true
}

// isBase64Links reports a subscription of links in base64, on one line or several. An encodify text in
// English letters is base64 too, and may hold a link as it is, but its first byte is never a letter: it
// is the frame's version and flags.
func isBase64Links(text []byte) bool {
	joined := strings.TrimRight(strings.Join(strings.Fields(string(text)), ""), "=")
	encoding := base64.RawStdEncoding
	if strings.ContainsAny(joined, "-_") {
		encoding = base64.RawURLEncoding
	}
	links, err := encoding.DecodeString(joined)
	if err != nil || len(links) == 0 {
		return false
	}
	first := links[0] | 0x20 // lower case
	return (first >= 'a' && first <= 'z' || links[0] == '#') && bytes.Contains(links, []byte("://"))
}
