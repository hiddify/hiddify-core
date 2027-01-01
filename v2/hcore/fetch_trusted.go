package hcore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/hex"
	"errors"

	utls "github.com/refraction-networking/utls"
)

type trustedKey struct{}

// withTrustedKey has the download take the server with that public key, and no other.
func withTrustedKey(ctx context.Context, key string) context.Context {
	if key == "" {
		return ctx
	}
	return context.WithValue(ctx, trustedKey{}, key)
}

func publicKeyHash(certificate *x509.Certificate) string {
	hash := sha256.Sum256(certificate.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(hash[:])
}

// trustKey checks the key of ctx in place of the certificate's chain, name and dates: the handshake
// has proved that the server holds it.
func trustKey(ctx context.Context, config *utls.Config) {
	key, ok := ctx.Value(trustedKey{}).(string)
	if !ok {
		return
	}
	config.InsecureSkipVerify = true
	config.VerifyConnection = func(state utls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("the server sent no certificate")
		}
		leaf := state.PeerCertificates[0]
		if subtle.ConstantTimeCompare([]byte(publicKeyHash(leaf)), []byte(key)) != 1 {
			return x509.UnknownAuthorityError{Cert: leaf}
		}
		return nil
	}
}

// selfSignedKey is the public key of the self-signed certificate that failed the download with err,
// empty for any other failure.
func selfSignedKey(err error) string {
	var leaf *x509.Certificate
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &unknown):
		leaf = unknown.Cert
	case errors.As(err, &hostname):
		leaf = hostname.Certificate
	case errors.As(err, &invalid):
		leaf = invalid.Cert
	}
	if leaf == nil || !bytes.Equal(leaf.RawIssuer, leaf.RawSubject) ||
		leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return ""
	}
	return publicKeyHash(leaf)
}
