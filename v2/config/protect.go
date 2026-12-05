package config

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/encodify"
)

// ErrNeedPassword: the content is an encodify text locked with a password
// that was not given (or was wrong).
var ErrNeedPassword = errors.New("the content is locked: enter its password")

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
// password of ctx) and opens config encryption with the app key. Content
// that is neither comes back as it is.
func Unprotect(ctx context.Context, content []byte) (*Unprotected, error) {
	u := &Unprotected{Stored: content, Content: content}
	if looksEncodified(content) {
		s := secretsOf(ctx)
		res, err := encodify.Decode(string(content), s.HWID, s.Password)
		switch {
		case err == nil:
			u.Stored, u.Content, u.Encodified = res.Content, res.Content, true
		case errors.Is(err, encodify.ErrNeedSecret):
			return nil, ErrNeedPassword
		}
	}
	if confenc.Detect(u.Stored) == confenc.None {
		return u, nil
	}
	opened, err := confenc.Open(u.Stored, "")
	if err != nil {
		return nil, err
	}
	u.Content, u.Protection, u.Opened = opened.Content, opened.Protection, opened
	return u, nil
}

// looksEncodified skips the encodify detection for content that is plainly
// a config: JSON, YAML, links, or anything with a URL scheme in it.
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
	if strings.Contains(string(t), "\nproxies:") || bytes.HasPrefix(t, []byte("proxies:")) {
		return false
	}
	return true
}
