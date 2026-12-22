package adminbgservice

import (
	"crypto/tls"
	"fmt"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/hiddify/hiddify-core/v2/hutils"
	"google.golang.org/grpc"
)

// foregroundSecret is the control secret of a service run in the foreground (RunForeground): it
// has no secret file, the app that starts it passes the secret.
var foregroundSecret string

// ForegroundService is the VPN service run in the foreground by RunForeground.
type ForegroundService struct {
	server *grpc.Server
	next   *hiddifyNext
	// Certificate is the one the API is served with, PEM, made for this run: the app that started the
	// service gets it from it, and accepts no other (see certificate.go).
	Certificate []byte
}

// RunForeground serves the VPN service's API on listen in this process, authenticated by secret,
// instead of as a system service: the AppImage's VPN, started as root through pkexec.
func RunForeground(listen string, secret string) (*ForegroundService, error) {
	if len(secret) < adminbg.MinSecretLength {
		return nil, fmt.Errorf("the control secret is too short")
	}
	foregroundSecret = secret
	pair, err := hutils.GenerateCertificatePair()
	if err != nil {
		return nil, err
	}
	certificate, err := tls.X509KeyPair(pair.Certificate, pair.PrivateKey)
	if err != nil {
		return nil, err
	}
	next := &hiddifyNext{secret: secret, certificate: &certificate}
	server, err := next.StartAdminBgGrpcServer(listen)
	if err != nil {
		return nil, err
	}
	return &ForegroundService{server: server, next: next, Certificate: pair.Certificate}, nil
}

// Close stops the engine, restoring what it changed (TUN, routes), and the API. The service ends
// here, so the kill switch's firewall goes too (see stopService).
func (f *ForegroundService) Close() {
	if f.next.adminBg != nil {
		_ = f.next.adminBg.stopService()
	}
	f.server.Stop()
}
