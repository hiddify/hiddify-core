// encryptconfig seals the Psiphon config for embedding at build time.
//
// It reads PSIPHON_CONFIG (the Psiphon config, raw JSON or base64) and HIDDIFY_PRIVATE_KEY (the app
// private key, base64url) from the environment, seals the config for the public key of that private
// key (hiddify-sing-box hiddify/secret), and prints the "henc://..." value for -ldflags -X.
// Used by the Makefile.
package main

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sagernet/sing-box/hiddify/secret"
)

func main() {
	encrypted, err := encrypt(os.Getenv("HIDDIFY_PRIVATE_KEY"), os.Getenv("PSIPHON_CONFIG"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "encryptconfig:", err)
		os.Exit(1)
	}
	fmt.Print(encrypted)
}

func encrypt(privateKey, config string) (string, error) {
	public, err := publicKeyOf(privateKey)
	if err != nil {
		return "", err
	}
	plaintext := []byte(strings.TrimSpace(config))
	if !json.Valid(plaintext) {
		decoded, err := base64.StdEncoding.DecodeString(string(plaintext))
		if err != nil {
			return "", fmt.Errorf("PSIPHON_CONFIG is neither JSON nor base64: %w", err)
		}
		plaintext = decoded
	}
	if !json.Valid(plaintext) {
		return "", fmt.Errorf("PSIPHON_CONFIG is not a valid JSON config")
	}
	return secret.Seal(public, "", plaintext)
}

// publicKeyOf is the public key the embedded config is sealed for: that of the build's private key,
// so the build opens it.
func publicKeyOf(privateKey string) (string, error) {
	raw, err := secret.DecodeB64(privateKey)
	if err != nil {
		return "", fmt.Errorf("HIDDIFY_PRIVATE_KEY is not base64: %w", err)
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", fmt.Errorf("HIDDIFY_PRIVATE_KEY is not an X25519 private key: %w", err)
	}
	return secret.Encode(priv.PublicKey().Bytes()), nil
}
