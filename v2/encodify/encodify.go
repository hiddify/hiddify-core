// Package encodify turns any text (a config, a subscription link, a list of
// links) into Persian, English, Russian or Chinese looking text that survives SMS and
// messengers, and back. It is an obfuscation, not encryption: the optional
// password or HWID lock is light by design and keeps the output short.
//
// Encoding: compact JSON5 to JSON, compress when it helps, optionally XOR
// with a key stream seeded by the secret, frame it with a 3-byte check, then
// write the frame with one of the text methods in methods.go.
//
// Decoding needs no hint: every method whose shape fits the text is tried,
// and a result is accepted only when the frame check matches.
package encodify

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/andybalholm/brotli"
	"golang.org/x/crypto/chacha20"
)

// Frame layout:
//
//	flags(1) | salt(2, when locked) | body | check(3) | parity
//
// flags: high nibble = format version (2: followed by Reed-Solomon parity, see recovery.go;
// 1: no parity, still read), bits 0-1 = compression
// (0 none, 1 deflate, 2 brotli), bit 2 = locked, bit 3 = sealed: the content
// is a "henc://" text (or "hiddify-enc:", as earlier versions wrote) and the body holds its bytes, not its base64,
// which would add a third to an already incompressible ciphertext.
// check = first 3 bytes of SHA-256 of (lock key, content), so a wrong
// method, a wrong secret or a damaged text is never accepted.
const (
	frameVersion = 2
	frameV1      = 1 // no parity
	compNone     = 0
	compDeflate  = 1
	compBrotli   = 2
	flagLocked   = 1 << 2
	flagSealed   = 1 << 3
	sealedPrefix = "henc://"
	legacySealed = "hiddify-enc:"
	saltLen      = 2
	checkLen     = 3
	minFrameLen  = 1 + checkLen

	// MaxContentSize bounds decompression so a crafted text cannot exhaust memory.
	MaxContentSize = 16 << 20
)

var (
	// ErrNotEncoded means the text is not encodify output of any method.
	ErrNotEncoded = errors.New("encodify: text is not encoded")
	// ErrNeedSecret means the text is encodify output locked with a password
	// or HWID, and none of the given secrets opens it.
	ErrNeedSecret = errors.New("encodify: text is locked, a password is needed")
	errBadFrame   = errors.New("encodify: bad frame")
)

// Options choose how Encode writes the text.
type Options struct {
	Method Method
	Lang   Lang
	Secret string // password or recipient HWID; empty = no lock
	// Carrier is the cover text for stealth and zwc, and the sentence around the code for mini
	// ("{}" marks the place of the code; without it the code goes at the end). Empty = built-in.
	Carrier string
}

// Result is a decoded text.
type Result struct {
	Content []byte
	Method  Method
	Lang    Lang
	Locked  bool
	// SecretIndex is the index of the secret that opened a locked text, -1 when not locked.
	SecretIndex int
}

// Encode returns content written with the chosen method.
func Encode(content []byte, opt Options) (string, error) {
	if opt.Method == MethodCompressed {
		if opt.Secret != "" {
			return "", errCompressedLock
		}
		return EncodeCompressed(content)
	}
	m, err := methodOf(opt.Method)
	if err != nil {
		return "", err
	}
	lang := opt.Lang
	if lang == "" {
		lang = LangFa
	}
	if !slices.Contains(Langs, lang) {
		return "", errors.New("encodify: unknown language " + string(lang))
	}
	frame, err := Pack(content, opt.Secret)
	if err != nil {
		return "", err
	}
	return m.encode(frame, lang, opt.Carrier)
}

// Decode detects the method and returns the content. secrets are tried in
// order on a locked text (for example the HWID, then a password).
func Decode(text string, secrets ...string) (*Result, error) {
	if content, ok := decodeCompressed(text); ok {
		return &Result{Content: content, Method: MethodCompressed, SecretIndex: -1}, nil
	}
	needSecret := false
	for _, m := range methods {
		for _, c := range m.decode(text) {
			content, idx, err := unpack(c.frame, c.erased, secrets)
			if err == nil {
				name := m.name
				if c.method != "" {
					name = c.method
				}
				return &Result{Content: content, Method: name, Lang: c.lang, Locked: idx >= 0, SecretIndex: idx}, nil
			}
			if errors.Is(err, ErrNeedSecret) {
				needSecret = true
			}
		}
	}
	if needSecret {
		return nil, ErrNeedSecret
	}
	return nil, ErrNotEncoded
}

// Pack builds a frame from content, followed by its recovery parity.
func Pack(content []byte, secret string) ([]byte, error) {
	frame, err := pack(content, secret)
	if err != nil {
		return nil, err
	}
	return addRecovery(frame), nil
}

func pack(content []byte, secret string) ([]byte, error) {
	if len(content) > MaxContentSize {
		return nil, errors.New("encodify: content too large")
	}
	content = CompactJSON(content)
	payload, flags := content, byte(frameVersion<<4)
	if trimmed := bytes.TrimSpace(content); len(trimmed) != len(content) {
		if _, ok := sealedBytes(trimmed); ok {
			content = trimmed // a sealed text is one line: a trailing newline is not part of it
		}
	}
	if raw, ok := sealedBytes(content); ok {
		payload, flags = raw, flags|flagSealed
		// decoding writes it back with today's prefix: the check is of that text
		content = []byte(sealedPrefix + base64.RawURLEncoding.EncodeToString(raw))
	}
	body, comp := compress(payload)
	flags |= comp
	out := make([]byte, 0, 1+saltLen+len(body)+checkLen)
	if secret != "" {
		flags |= flagLocked
		salt := make([]byte, saltLen)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		key := lockKey(salt, secret)
		out = append(out, flags)
		out = append(out, salt...)
		out = append(out, xorStream(body, key)...)
		return append(out, checkOf(content, key)...), nil
	}
	out = append(out, flags)
	out = append(out, body...)
	return append(out, checkOf(content, nil)...), nil
}

// Unpack opens a frame, correcting it with its parity first. It returns the index of the secret
// used, or -1.
func Unpack(wire []byte, secrets []string) ([]byte, int, error) { return unpack(wire, nil, secrets) }

// unpack opens wire, whose bytes at erased are known to be unreadable.
func unpack(wire []byte, erased []int, secrets []string) ([]byte, int, error) {
	if frame, ok := recoverFrame(wire, erased); ok && frame[0]>>4 == frameVersion {
		content, idx, err := openFrame(frame, secrets)
		if err == nil || errors.Is(err, ErrNeedSecret) {
			return content, idx, err
		}
	}
	if len(wire) > 0 && wire[0]>>4 == frameV1 {
		return openFrame(wire, secrets)
	}
	return nil, -1, errBadFrame
}

func openFrame(frame []byte, secrets []string) ([]byte, int, error) {
	if len(frame) < minFrameLen {
		return nil, -1, errBadFrame
	}
	flags := frame[0]
	comp := flags & 3
	if comp > compBrotli {
		return nil, -1, errBadFrame
	}
	sealed := flags&flagSealed != 0
	check := frame[len(frame)-checkLen:]
	if flags&flagLocked == 0 {
		content, err := openBody(frame[1:len(frame)-checkLen], comp, sealed, check, nil)
		return content, -1, err
	}
	if len(frame) < 1+saltLen+checkLen {
		return nil, -1, errBadFrame
	}
	salt := frame[1 : 1+saltLen]
	body := frame[1+saltLen : len(frame)-checkLen]
	for i, s := range secrets {
		if s == "" {
			continue
		}
		key := lockKey(salt, s)
		if content, err := openBody(xorStream(body, key), comp, sealed, check, key); err == nil {
			return content, i, nil
		}
	}
	return nil, -1, ErrNeedSecret
}

func openBody(body []byte, comp byte, sealed bool, check []byte, key []byte) ([]byte, error) {
	content, err := decompress(body, comp)
	if err != nil {
		return nil, errBadFrame
	}
	if sealed {
		content = []byte(sealedPrefix + base64.RawURLEncoding.EncodeToString(content))
	}
	if !bytes.Equal(checkOf(content, key), check) {
		return nil, errBadFrame
	}
	return content, nil
}

// sealedBytes returns the bytes of a "henc://" text, when writing them
// back as base64url gives the very same text.
func sealedBytes(content []byte) ([]byte, bool) {
	s, ok := strings.CutPrefix(string(content), sealedPrefix)
	if !ok {
		if s, ok = strings.CutPrefix(string(content), legacySealed); !ok {
			return nil, false
		}
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) == 0 || base64.RawURLEncoding.EncodeToString(raw) != s {
		return nil, false
	}
	return raw, true
}

// checkOf is the frame check. A locked frame's check covers the key too, so
// a wrong key is caught even when it happens to give back the same bytes.
func checkOf(content, key []byte) []byte {
	h := sha256.New()
	h.Write(key)
	h.Write(content)
	return h.Sum(nil)[:checkLen]
}

func lockKey(salt []byte, secret string) []byte {
	h := sha256.New()
	h.Write([]byte("hiddify-encodify-1"))
	h.Write(salt)
	h.Write([]byte(secret))
	return h.Sum(nil)
}

// xorStream XORs data with a ChaCha20 key stream. It is light on purpose: it
// hides the content from a casual reader, not from someone who brute-forces
// a weak password.
func xorStream(data, key []byte) []byte {
	c, _ := chacha20.NewUnauthenticatedCipher(key, make([]byte, chacha20.NonceSize))
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

func compress(content []byte) ([]byte, byte) {
	best, comp := content, byte(compNone)
	var d bytes.Buffer
	if w, err := flate.NewWriter(&d, flate.BestCompression); err == nil {
		w.Write(content)
		w.Close()
		if d.Len() < len(best) {
			best, comp = d.Bytes(), compDeflate
		}
	}
	var b bytes.Buffer
	w := brotli.NewWriterLevel(&b, brotli.BestCompression)
	w.Write(content)
	w.Close()
	if b.Len() < len(best) {
		best, comp = b.Bytes(), compBrotli
	}
	return best, comp
}

func decompress(body []byte, comp byte) ([]byte, error) {
	var r io.Reader
	switch comp {
	case compNone:
		return body, nil
	case compDeflate:
		fr := flate.NewReader(bytes.NewReader(body))
		defer fr.Close()
		r = fr
	case compBrotli:
		r = brotli.NewReader(bytes.NewReader(body))
	default:
		return nil, errBadFrame
	}
	out, err := io.ReadAll(io.LimitReader(r, MaxContentSize+1))
	if err != nil {
		return nil, err
	}
	if len(out) > MaxContentSize {
		return nil, errors.New("encodify: content too large")
	}
	return out, nil
}

// CompactJSON returns JSON or JSON5-style content (comments, trailing
// commas) as compact JSON. Anything else is returned unchanged.
func CompactJSON(content []byte) []byte {
	t := bytes.TrimSpace(content)
	if len(t) == 0 || (t[0] != '{' && t[0] != '[') {
		return content
	}
	clean := stripJSON5(t)
	var out bytes.Buffer
	if err := json.Compact(&out, clean); err != nil {
		return content
	}
	return out.Bytes()
}

// stripJSON5 removes // and /* */ comments and trailing commas outside strings.
func stripJSON5(in []byte) []byte {
	out := make([]byte, 0, len(in))
	inStr := false
	for i := 0; i < len(in); i++ {
		c := in[i]
		if inStr {
			out = append(out, c)
			if c == '\\' && i+1 < len(in) {
				i++
				out = append(out, in[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			out = append(out, c)
		case c == '/' && i+1 < len(in) && in[i+1] == '/':
			for i < len(in) && in[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(in) && in[i+1] == '*':
			i += 2
			for i+1 < len(in) && !(in[i] == '*' && in[i+1] == '/') {
				i++
			}
			i++
		case c == ',':
			j := i + 1
			for j < len(in) && (in[j] == ' ' || in[j] == '\t' || in[j] == '\n' || in[j] == '\r') {
				j++
			}
			if j < len(in) && (in[j] == '}' || in[j] == ']') {
				continue
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}
