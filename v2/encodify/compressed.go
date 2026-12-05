package encodify

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"io"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// MethodCompressed writes the content compressed with gzip or zstd, whichever
// is smaller, as "gz://" or "zstd://" and base64url. It is plain standard
// compression, not a disguise: any tool can open it, and it takes no lock.
const MethodCompressed Method = "compressed"

const (
	gzipScheme = "gz://"
	zstdScheme = "zstd://"
)

// errCompressedLock refuses a password on compressed text, which has no frame to hold it.
var errCompressedLock = errors.New("encodify: compressed text cannot have a password; use another method")

// EncodeCompressed returns content (JSON compacted first) as gz:// or zstd:// text.
func EncodeCompressed(content []byte) (string, error) {
	if len(content) > MaxContentSize {
		return "", errors.New("encodify: content too large")
	}
	content = CompactJSON(content)
	var gz bytes.Buffer
	w, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	w.Write(content)
	w.Close()
	best, scheme := gz.Bytes(), gzipScheme
	if enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression)); err == nil {
		z := enc.EncodeAll(content, nil)
		enc.Close()
		if len(z) < len(best) {
			best, scheme = z, zstdScheme
		}
	}
	return scheme + base64.RawURLEncoding.EncodeToString(best), nil
}

// decodeCompressed opens gz:// or zstd:// text; ok is false for any other text.
func decodeCompressed(text string) (content []byte, ok bool) {
	t := strings.TrimSpace(text)
	var scheme string
	switch {
	case strings.HasPrefix(t, gzipScheme):
		scheme = gzipScheme
	case strings.HasPrefix(t, zstdScheme):
		scheme = zstdScheme
	default:
		return nil, false
	}
	data := strings.TrimRight(t[len(scheme):], "=")
	raw, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(data); err != nil {
			return nil, false
		}
	}
	var r io.Reader
	if scheme == gzipScheme {
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, false
		}
		defer gr.Close()
		r = gr
	} else {
		zr, err := zstd.NewReader(bytes.NewReader(raw), zstd.WithDecoderMaxMemory(MaxContentSize+1))
		if err != nil {
			return nil, false
		}
		defer zr.Close()
		r = zr
	}
	out, err := io.ReadAll(io.LimitReader(r, MaxContentSize+1))
	if err != nil || len(out) > MaxContentSize {
		return nil, false
	}
	return out, true
}

// IsCompressedText reports whether text starts with the gz:// or zstd:// scheme.
func IsCompressedText(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, gzipScheme) || strings.HasPrefix(t, zstdScheme)
}
