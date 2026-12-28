package confenc

import (
	"bytes"
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hiddify/hiddify-core/v2/encodify"
	"github.com/sagernet/sing-box/hiddify/secret"
	"github.com/sagernet/sing-box/schema"
)

// Options for encrypting.
type Options struct {
	PublicKey string // empty = the app's own public key
	Password  string // optional decryption password
}

// ---- full mode ----

// EncryptFull encrypts the whole content into one "henc://" line. JSON is
// compacted first, and the content is compressed when that makes it smaller.
func EncryptFull(content []byte, opt Options) (string, error) {
	if err := opt.checkKey(); err != nil {
		return "", err
	}
	return secret.Seal(opt.PublicKey, opt.Password, encodify.CompactJSON(content))
}

// ---- envelope ----

// ErrOtherRecipient means an envelope was encrypted for another device or key.
var ErrOtherRecipient = secret.ErrOtherRecipient

// ErrNeedOpeningPassword means an envelope needs its opening password, or the one given is wrong.
var ErrNeedOpeningPassword = secret.ErrNeedOpeningPassword

// EncryptEnvelope encrypts content for publicKey (empty = the app's own; a device key, "hdk_...",
// for one device alone) and an opening password together: the official
// app opens it only with that password (with no password, by itself), and then uses what it holds as if it had been pasted (a
// config, a subscription link, or a config encrypted with EncryptFull or EncryptFields). JSON is
// compacted first, and the content is compressed when that makes it smaller.
func EncryptEnvelope(content []byte, publicKey, openingPassword string) (string, error) {
	publicKey, _, err := recipientKey(publicKey)
	if err != nil {
		return "", err
	}
	return secret.SealEnvelope(publicKey, openingPassword, encodify.CompactJSON(content))
}

// IsEnvelope reports whether content is an envelope.
func IsEnvelope(content []byte) bool { return secret.IsEnvelope(string(content)) }

// OpenEnvelope opens an envelope with the first of secrets that fits (for example this device's
// HWID, then a password the user typed), and returns its content and that secret's index. It is
// opened with the app key or with this device's own.
func OpenEnvelope(content []byte, secrets ...string) ([]byte, int, error) {
	keys, keyErr := devicePrivateKeys()
	plain, index, err := openEnvelopeWith(content, secrets, keys)
	if keyErr != nil && errors.Is(err, ErrOtherRecipient) {
		return nil, -1, keyErr // it may be for this device, whose key can not be read
	}
	return plain, index, err
}

func openEnvelopeWith(content []byte, secrets []string, keys []*ecdh.PrivateKey) ([]byte, int, error) {
	if !secret.EnvelopeNeedsPassword(string(content)) {
		plain, err := secret.OpenEnvelope(string(content), "", keys...)
		return plain, -1, err
	}
	err := ErrNeedOpeningPassword
	for i, s := range secrets {
		if s == "" {
			continue
		}
		var plain []byte
		if plain, err = secret.OpenEnvelope(string(content), s, keys...); err == nil {
			return plain, i, nil
		}
		if !errors.Is(err, ErrNeedOpeningPassword) {
			return nil, -1, err
		}
	}
	return nil, -1, err
}

// IsSubscriptionLink reports whether content is one http(s) link.
func IsSubscriptionLink(content []byte) bool {
	s := strings.TrimSpace(string(content))
	return !strings.ContainsAny(s, " \n") && (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://"))
}

// HideLink is what may be shown of an opened envelope: a subscription link that was shared
// encrypted stays so, encrypted for the app key; anything else comes back as it is.
func HideLink(opened []byte) ([]byte, error) {
	if !IsSubscriptionLink(opened) {
		return opened, nil
	}
	sealed, err := EncryptFull(opened, Options{})
	return []byte(sealed), err
}

// fullLine returns the "henc://" line of content. Comment lines (for
// example "#profile-title: ...") may stand before it.
func fullLine(content []byte) (string, bool) {
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := secret.CutPrefix(line); ok {
			return rest, true
		}
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "//") {
			return "", false
		}
	}
	return "", false
}

func openFull(blob, password string) ([]byte, error) {
	return secret.Open(blob, password)
}

// ---- fields mode ----

// EncryptFields encrypts the sensitive values of a sing-box JSON config (a
// full config, one outbound, or a list of them). Values that are already
// "enc:" strings are kept.
func EncryptFields(content []byte, opt Options) ([]byte, error) {
	if err := opt.checkKey(); err != nil {
		return nil, err
	}
	k, err := secret.NewKey(opt.PublicKey, opt.Password)
	if err != nil {
		return nil, err
	}
	return encryptFieldsWithKey(content, k.Content(), []string{k.Header()}, nil)
}

func encryptFieldsWithKey(content []byte, key []byte, headers []string, extra map[string]bool) ([]byte, error) {
	doc, err := decode(content)
	if err != nil {
		return nil, errors.New("fields encryption needs a sing-box JSON config: " + err.Error())
	}
	root, isObj := doc.(*object)
	sealer := func(v any) (any, error) {
		b, err := marshal(v)
		if err != nil {
			return nil, err
		}
		return FieldPrefix + encode(sealRandom(key, b)), nil
	}
	sensitive := func(name string) bool { return schema.IsSensitiveField(name) || extra[name] }
	if isObj {
		_, hasOut := root.get("outbounds")
		_, hasEnd := root.get("endpoints")
		if hasOut || hasEnd {
			for _, section := range []string{"outbounds", "endpoints"} {
				if v, ok := root.get(section); ok {
					nv, err := sealTree(v, sensitive, sealer)
					if err != nil {
						return nil, err
					}
					root.set(section, nv)
				}
			}
		} else if doc, err = sealTree(doc, sensitive, sealer); err != nil {
			return nil, err
		}
		root = doc.(*object)
		root.del(HeaderKey)
		hs := headerValue(headers)
		// The header goes first, so it is easy to see the config is encrypted.
		root.keys = append([]string{HeaderKey}, root.keys...)
		root.vals[HeaderKey] = hs
		return marshal(root)
	}
	if _, ok := doc.([]any); !ok {
		return nil, errors.New("fields encryption needs a sing-box JSON config")
	}
	sealed, err := sealTree(doc, sensitive, sealer)
	if err != nil {
		return nil, err
	}
	// A bare list of outbounds becomes {"_enc": ..., "outbounds": [...]}.
	wrapped := &object{vals: map[string]any{}}
	wrapped.set(HeaderKey, headerValue(headers))
	wrapped.set("outbounds", sealed)
	return marshal(wrapped)
}

func headerValue(headers []string) any {
	if len(headers) == 1 {
		return headers[0]
	}
	out := make([]any, len(headers))
	for i, h := range headers {
		out[i] = h
	}
	return out
}

func sealTree(v any, sensitive func(string) bool, sealer func(any) (any, error)) (any, error) {
	switch t := v.(type) {
	case *object:
		for _, k := range t.keys {
			val := t.vals[k]
			if sensitive(k) && !isEmpty(val) && !isFieldCipher(val) {
				sealed, err := sealer(val)
				if err != nil {
					return nil, err
				}
				t.vals[k] = sealed
				continue
			}
			nv, err := sealTree(val, sensitive, sealer)
			if err != nil {
				return nil, err
			}
			t.vals[k] = nv
		}
	case []any:
		for i, e := range t {
			nv, err := sealTree(e, sensitive, sealer)
			if err != nil {
				return nil, err
			}
			t[i] = nv
		}
	}
	return v, nil
}

func isEmpty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case []any:
		return len(t) == 0
	case *object:
		return len(t.keys) == 0
	}
	return false
}

func isFieldCipher(v any) bool {
	s, ok := v.(string)
	return ok && strings.HasPrefix(s, FieldPrefix)
}

// fieldsResult is a fields-mode config opened in memory.
type fieldsResult struct {
	plain   []byte
	keys    [][]byte
	headers []string
	names   map[string]bool // field names that arrived encrypted
}

// openFields decrypts every "enc:" value, in whichever section it is.
func openFields(root *object, password string) (*fieldsResult, error) {
	hv, _ := root.get(HeaderKey)
	var headers []string
	switch t := hv.(type) {
	case string:
		headers = []string{t}
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				headers = append(headers, s)
			}
		}
	}
	if len(headers) == 0 {
		return nil, ErrCorrupt
	}
	res := &fieldsResult{headers: headers, names: map[string]bool{}}
	var firstErr error
	for _, h := range headers {
		k, err := openHeader(h, password)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		res.keys = append(res.keys, k)
	}
	if len(res.keys) == 0 {
		return nil, firstErr
	}
	root.del(HeaderKey)
	if err := openTree(root, "", res); err != nil {
		return nil, err
	}
	b, err := marshal(root)
	if err != nil {
		return nil, err
	}
	res.plain = b
	return res, nil
}

// openField opens the encrypted value s of the field name. Only a field that EncryptFields encrypts may
// hold one: moved to another, such as a proxy's tag, the app would show the user what it hides.
func openField(s, name string, res *fieldsResult) (any, error) {
	if !schema.IsSensitiveField(name) {
		return nil, fmt.Errorf("the field %q of this config holds an encrypted value, and that field is never encrypted: put a plain value there, or update Hiddify if a newer version encrypted this config", name)
	}
	plain, err := openValue(s, res.keys)
	if err != nil {
		return nil, err
	}
	res.names[name] = true
	return plain, nil
}

func openTree(v any, name string, res *fieldsResult) error {
	switch t := v.(type) {
	case *object:
		for _, k := range t.keys {
			if s, ok := t.vals[k].(string); ok && strings.HasPrefix(s, FieldPrefix) {
				plain, err := openField(s, k, res)
				if err != nil {
					return err
				}
				t.vals[k] = plain
				continue
			}
			if err := openTree(t.vals[k], k, res); err != nil {
				return err
			}
		}
	case []any:
		for i, e := range t {
			if s, ok := e.(string); ok && strings.HasPrefix(s, FieldPrefix) {
				plain, err := openField(s, name, res)
				if err != nil {
					return err
				}
				t[i] = plain
				continue
			}
			if err := openTree(e, name, res); err != nil {
				return err
			}
		}
	}
	return nil
}

func openValue(s string, keys [][]byte) (any, error) {
	data, err := decodeB64(s[len(FieldPrefix):])
	if err != nil {
		return nil, ErrCorrupt
	}
	for _, k := range keys {
		if plain, err := openRandom(k, data); err == nil {
			return decode(plain)
		}
	}
	return nil, errors.New("an encrypted value of this config cannot be opened: it was encrypted with a key this config does not carry")
}

// ---- detection and opening ----

// Detect reports how content is protected, without opening it.
func Detect(content []byte) Protection {
	if _, ok := fullLine(content); ok {
		return Full
	}
	t := bytes.TrimSpace(content)
	if len(t) > 0 && t[0] == '{' && bytes.Contains(t, []byte(`"`+HeaderKey+`"`)) {
		if doc, err := decode(t); err == nil {
			if o, ok := doc.(*object); ok {
				if _, ok := o.get(HeaderKey); ok {
					return Fields
				}
			}
		}
	}
	return None
}

// Opened is decrypted content and what is needed to protect it again.
type Opened struct {
	Content    []byte
	Protection Protection
	// Revealable is true when the content was opened with the decryption password.
	Revealable bool
	fields     *fieldsResult
}

// Open decrypts content with the app private key, or with password when it
// is not empty (reveal). Content that is not encrypted comes back unchanged
// with Protection None.
func Open(content []byte, password string) (*Opened, error) {
	switch Detect(content) {
	case Full:
		blob, _ := fullLine(content)
		plain, err := openFull(blob, password)
		if err != nil {
			return nil, err
		}
		// The inner content may itself be a fields-mode config.
		if Detect(plain) == Fields {
			inner, err := Open(plain, password)
			if err != nil {
				return nil, err
			}
			inner.Protection = Full
			return inner, nil
		}
		return &Opened{Content: plain, Protection: Full, Revealable: password != ""}, nil
	case Fields:
		doc, _ := decode(bytes.TrimSpace(content))
		res, err := openFields(doc.(*object), password)
		if err != nil {
			return nil, err
		}
		return &Opened{Content: res.plain, Protection: Fields, Revealable: password != "", fields: res}, nil
	}
	return &Opened{Content: content, Protection: None}, nil
}

// Reveal turns an encrypted config back into a plain one for the user, which takes its decryption
// password: the app key, which Open uses when there is none, only runs it.
func Reveal(content []byte, password string) (*Opened, error) {
	if password == "" {
		return nil, ErrWrongPassword
	}
	return Open(content, password)
}

// Reseal encrypts a normalized sing-box JSON config again with the key the
// config arrived with: the sensitive fields plus every field name that
// arrived encrypted. Only for Fields protection.
//
// A config that lists several keys gets a new one, that only the app opens: a user can add a key of
// their own to the list, and values sealed with it would be theirs to read.
func (o *Opened) Reseal(normalized []byte) ([]byte, error) {
	if o.fields == nil || len(o.fields.keys) == 0 {
		return nil, errors.New("confenc: nothing to reseal")
	}
	if len(o.fields.headers) == 1 {
		return encryptFieldsWithKey(normalized, o.fields.keys[0], o.fields.headers, o.fields.names)
	}
	k, err := secret.NewKey("", "")
	if err != nil {
		return nil, err
	}
	return encryptFieldsWithKey(normalized, k.Content(), []string{k.Header()}, o.fields.names)
}

// HasPasswordSlot reports whether protected content can be revealed with a password.
func HasPasswordSlot(content []byte) bool {
	switch Detect(content) {
	case Full:
		blob, _ := fullLine(content)
		raw, err := decodeB64(blob)
		return err == nil && len(raw) > 1 && HasPassword(encode(raw[:2]))
	case Fields:
		doc, _ := decode(bytes.TrimSpace(content))
		hv, _ := doc.(*object).get(HeaderKey)
		switch t := hv.(type) {
		case string:
			return HasPassword(t)
		case []any:
			for _, e := range t {
				if s, ok := e.(string); ok && HasPassword(s) {
					return true
				}
			}
		}
	}
	return false
}

// IsJSON reports whether b is a JSON document (used to pick the default mode).
func IsJSON(b []byte) bool { return json.Valid(bytes.TrimSpace(b)) }

// SecretStrings returns the string values of the sensitive fields of a
// plain sing-box JSON config, to hide them in logs while it runs.
func SecretStrings(content []byte) []string {
	doc, err := decode(bytes.TrimSpace(content))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	var collect func(v any, inSecret bool)
	collect = func(v any, inSecret bool) {
		switch t := v.(type) {
		case *object:
			for _, k := range t.keys {
				collect(t.vals[k], inSecret || schema.IsSensitiveField(k))
			}
		case []any:
			for _, e := range t {
				collect(e, inSecret)
			}
		case string:
			if inSecret && len(t) >= 3 && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	collect(doc, false)
	return out
}
