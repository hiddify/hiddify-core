// Package confenc encrypts proxy configs for the official Hiddify app.
//
// A provider encrypts with the app's public key (shown in the app's settings
// and printed by `HiddifyCli config pubkey`). Only a core built with the
// matching private key, which comes from the GitHub Actions secret
// HIDDIFY_PRIVATE_KEY (hiddify-sing-box hiddify/secret holds the key pair), can run
// the config; the user cannot read it. A provider may add a decryption
// password: with it, and only with it, the config can be turned back into a
// plain one.
//
// Two modes:
//
//   - Fields: a sing-box JSON config whose sensitive values (the list is
//     schema.IsSensitiveField in hiddify-sing-box) are replaced one by one by
//     "enc:..." strings. Everything else stays readable and editable, and a
//     value is not bound to its place: a user who edits the config can have
//     the app send a value to a server of their own, and read it there. It
//     hides the values from sight, not from such a user; full mode does not
//     have this gap.
//   - Full: the whole content (any format the core reads, or a subscription
//     link) becomes one "henc://..." string.
//
// This is unrelated to encodify: no HWID, no light keys.
package confenc

import (
	"github.com/sagernet/sing-box/hiddify/secret"
)

const (
	// FieldPrefix starts an encrypted value in fields mode.
	FieldPrefix = "enc:"
	// FullPrefix starts a fully encrypted content.
	FullPrefix = secret.FullPrefix
	// LegacyPrefix is what earlier versions wrote; it is still read.
	LegacyPrefix = secret.LegacyPrefix
	// HeaderKey is the top-level key that holds the key header(s) in fields mode.
	HeaderKey = "_enc"
)

// Protection says how a profile's content is protected.
type Protection int

const (
	None Protection = iota
	Fields
	Full
)

func (p Protection) String() string {
	return [...]string{"none", "fields", "full"}[p]
}

var (
	// ErrNoPrivateKey means this build has no app private key, so it cannot run encrypted configs.
	ErrNoPrivateKey = secret.ErrNoPrivateKey
	// ErrWrongPassword means the decryption password is wrong or the config has none.
	ErrWrongPassword = secret.ErrWrongPassword
	// ErrCorrupt means the encrypted data is damaged.
	ErrCorrupt = secret.ErrCorrupt
)

// PublicKey is the app public key providers encrypt for.
func PublicKey() string { return secret.PublicKey }

// CanOpen reports whether this build can run configs encrypted for the app.
func CanOpen() bool { return secret.CanOpen() }

// GenerateKeyPair returns a new app key pair, base64url encoded.
func GenerateKeyPair() (private, public string, err error) { return secret.GenerateKeyPair() }

// HasPassword reports whether a header has a decryption password slot.
func HasPassword(header string) bool { return secret.HasPassword(header) }

// SetPrivateKeyForTest sets the app key pair; for tests only.
func SetPrivateKeyForTest(private, public string) (restore func()) {
	return secret.SetPrivateKeyForTest(private, public)
}

func encode(b []byte) string                      { return secret.Encode(b) }
func decodeB64(s string) ([]byte, error)          { return secret.DecodeB64(s) }
func sealRandom(key, plain []byte) []byte         { return secret.SealRandom(key, plain) }
func openRandom(key, data []byte) ([]byte, error) { return secret.OpenRandom(key, data) }
func openHeader(header, password string) ([]byte, error) {
	return secret.OpenHeader(header, password)
}

// CutPrefix returns value without spaces around it and without FullPrefix or LegacyPrefix, and
// whether it had one.
func CutPrefix(value string) (string, bool) { return secret.CutPrefix(value) }
