package adminbgservice

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/hiddify/hiddify-core/v2/hutils"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
)

// impostor takes the service's port and keeps the secrets it is sent.
type impostor struct {
	UnimplementedHiddifyAdminBGServer
	secrets chan string
}

func (i *impostor) Status(ctx context.Context, _ *hcommon.Empty) (*AdminBgResponse, error) {
	incoming, _ := metadata.FromIncomingContext(ctx)
	for _, secret := range incoming.Get(adminbg.SecretHeader) {
		i.secrets <- secret
	}
	return &AdminBgResponse{Message: "started"}, nil
}

func serveStatus(t *testing.T, transport credentials.TransportCredentials) *impostor {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var options []grpc.ServerOption
	if transport != nil {
		options = append(options, grpc.Creds(transport))
	}
	server := grpc.NewServer(options...)
	service := &impostor{secrets: make(chan string, 8)}
	RegisterHiddifyAdminBGServer(server, service)
	go server.Serve(listener)
	previous := adminBgServiceAddress
	adminBgServiceAddress = listener.Addr().String()
	t.Cleanup(func() {
		server.Stop()
		adminBgServiceAddress = previous
	})
	return service
}

func askStatus(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	connection, ctx, err := dialTunnel(ctx)
	if err != nil {
		return err
	}
	defer connection.Close()
	_, err = NewHiddifyAdminBGClient(connection).Status(ctx, &hcommon.Empty{})
	return err
}

// Another program on the service's port got the control secret, and the profile, with the first call.
func TestSecretGoesToTheServiceOnly(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	secret, err := EnsureControlSecret("")
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := EnsureControlCertificate()
	if err != nil {
		t.Fatal(err)
	}

	service := serveStatus(t, serverCredentials(certificate))
	if err := askStatus(t); err != nil {
		t.Fatalf("the service itself: %v", err)
	}
	if got := <-service.secrets; got != secret {
		t.Fatal("the service did not get the secret")
	}

	plain := serveStatus(t, nil)
	if askStatus(t) == nil || len(plain.secrets) != 0 {
		t.Fatal("a program without a certificate was spoken to")
	}

	pair, err := hutils.GenerateCertificatePair()
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(t.TempDir(), "own")
	_ = os.WriteFile(own+".crt", pair.Certificate, 0o600)
	_ = os.WriteFile(own+".key", pair.PrivateKey, 0o600)
	transport, err := credentials.NewServerTLSFromFile(own+".crt", own+".key")
	if err != nil {
		t.Fatal(err)
	}
	other := serveStatus(t, transport)
	if askStatus(t) == nil || len(other.secrets) != 0 {
		t.Fatal("a program with a certificate of its own was spoken to")
	}
}

// The certificate stays over restarts and updates; the key is the service's alone.
func TestControlCertificateStays(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", directory)
	if _, err := EnsureControlCertificate(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(controlCertificatePath())
	if _, err := EnsureControlCertificate(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(controlCertificatePath()); string(before) != string(after) {
		t.Fatal("another certificate at the second start")
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(directory, controlKeyFileName)); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("the key's mode: %v %v", info, err)
		}
	}
	if err := os.WriteFile(filepath.Join(directory, controlKeyFileName), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureControlCertificate(); err != nil {
		t.Fatalf("a damaged key is not replaced: %v", err)
	}
}

// The AppImage's service: the app gets its certificate from it, and speaks to no other.
func TestForegroundServiceHasItsOwnCertificate(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	previous := foregroundSecret
	t.Cleanup(func() { foregroundSecret = previous })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	secret := "0123456789012345678901234567890123456789"
	service, err := RunForeground(address, secret)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	transport, err := pinnedCredentials(service.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(transport))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs(adminbg.SecretHeader, secret))
	if _, err := NewHiddifyAdminBGClient(connection).Status(ctx, &hcommon.Empty{}); err != nil {
		t.Fatal(err)
	}
}
