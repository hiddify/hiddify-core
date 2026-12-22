package adminbgservice

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/hiddify/hiddify-core/v2/hutils"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// The control API is TLS, and its clients accept only the service's own certificate, which lies in the
// service's directory: every user can read it there, and only an administrator can write it. The port is
// an ordinary one, that any program can take while the service is down: without this, whoever listened
// there got the control secret and the user's profile with the first call. The secret stays what tells
// the service that a client may use it.
//
// Its private key is readable by the service alone.
const (
	controlCertificateFileName = "control.crt"
	controlKeyFileName         = "control.key"
)

func controlCertificatePath() string {
	return filepath.Join(controlDataDir(), controlCertificateFileName)
}

// EnsureControlCertificate is the service's certificate, made at the first call and again when it does
// not read, or ends soon.
func EnsureControlCertificate() (tls.Certificate, error) {
	path, keyPath := controlCertificatePath(), filepath.Join(controlDataDir(), controlKeyFileName)
	if certificate, err := tls.LoadX509KeyPair(path, keyPath); err == nil && certificate.Leaf != nil &&
		time.Until(certificate.Leaf.NotAfter) > 30*24*time.Hour {
		return certificate, nil
	}
	pair, err := hutils.GenerateCertificatePair()
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return tls.Certificate{}, err
	}
	// the certificate last: the clients read it alone, and it names a key that is there
	if err := writeSecretFile(keyPath, pair.PrivateKey); err != nil {
		return tls.Certificate{}, fmt.Errorf("write the control key: %w", err)
	}
	if err := os.Chmod(keyPath, 0o600); err != nil {
		return tls.Certificate{}, fmt.Errorf("write the control key: %w", err)
	}
	if err := writeBuildStamp(path, pair.Certificate); err != nil {
		return tls.Certificate{}, fmt.Errorf("write the control certificate: %w", err)
	}
	return tls.X509KeyPair(pair.Certificate, pair.PrivateKey)
}

func serverCredentials(certificate tls.Certificate) credentials.TransportCredentials {
	return credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
}

// controlCredentials are a client's: the service's certificate and no other. A service of a version
// without one, which the app replaces before it connects, is spoken to as that version was. Once there
// is a certificate, there is no way back to that: only an administrator can remove the file.
func controlCredentials() (credentials.TransportCredentials, error) {
	content, err := os.ReadFile(controlCertificatePath())
	if os.IsNotExist(err) {
		log.Print("the VPN service has no certificate: an older version")
		return insecure.NewCredentials(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the VPN service's certificate: %w", err)
	}
	return pinnedCredentials(content)
}

func pinnedCredentials(certificate []byte) (credentials.TransportCredentials, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certificate) {
		return nil, fmt.Errorf("the VPN service's certificate does not read")
	}
	return credentials.NewTLS(&tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}), nil
}
