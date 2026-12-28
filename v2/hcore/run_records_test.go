package hcore

import (
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/hutils"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// On a router the working directory is the flash, and the core wrote its heartbeat there every 10
// seconds, all day.
func TestTheStandaloneCoreWritesNoRunRecords(t *testing.T) {
	heartbeat.mu.Lock()
	previousPath := heartbeat.path
	heartbeat.path, heartbeat.once = "", sync.Once{}
	heartbeat.mu.Unlock()
	goroutineSnapshotsOnce = sync.Once{}
	t.Cleanup(func() {
		runRecordsOff = false
		heartbeat.mu.Lock()
		heartbeat.path = previousPath
		heartbeat.mu.Unlock()
	})
	SkipRunRecords()
	setupOperationTest(t)
	_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: profile(socks("proxy-a", 1080))})
	require.NoError(t, err)
	beat()
	for _, pattern := range []string{"running*", "goroutines-*"} {
		found, err := filepath.Glob(filepath.Join(sWorkingPath, "data", pattern))
		require.NoError(t, err)
		require.Empty(t, found)
	}
	snapshots := false
	goroutineSnapshotsOnce.Do(func() { snapshots = true })
	require.True(t, snapshots, "the goroutines are written")
}

// The app's core gets the request of the VPN service, with its files, before the service does.
func TestTheCoreTakesLargeRequests(t *testing.T) {
	mode := SetupMode_GRPC_NORMAL_INSECURE
	CloseGrpcServer(mode)
	t.Cleanup(func() { CloseGrpcServer(mode) })
	_, err := StartGrpcServerByMode("127.0.0.1:0", mode)
	require.NoError(t, err)
	connection, err := grpc.NewClient(GrpcListenAddress(mode), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer connection.Close()
	_, err = NewCoreClient(connection).ConfigInspect(t.Context(), &ConfigInspectRequest{Content: make([]byte, 33<<20)})
	require.NoError(t, err)
}

// Another program on the VPN service's port was taken for the service: every connect failed, and the
// service, with a kill switch's firewall it may have left, was not installed again.
func TestAnotherProgramOnTheServicePortIsNotTheService(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("HIDDIFY_TUNNEL_DATA", directory)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
			_, _ = connection.Write([]byte("220 another program\r\n"))
			connection.Close()
		}
	}()
	address := listener.Addr().String()
	require.NoError(t, adminBgServiceAnswers(address), "a service of a version without a certificate")
	writeServiceCertificate(t, directory)
	require.ErrorIs(t, adminBgServiceAnswers(address), errServicePortTaken)

	server := serveWithServiceCertificate(t)
	require.NoError(t, adminBgServiceAnswers(server))
}

var serviceCertificate tls.Certificate

func writeServiceCertificate(t *testing.T, directory string) {
	t.Helper()
	pair, err := hutils.GenerateCertificatePair()
	require.NoError(t, err)
	serviceCertificate, err = tls.X509KeyPair(pair.Certificate, pair.PrivateKey)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "control.crt"), pair.Certificate, 0o644))
}

func serveWithServiceCertificate(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{serviceCertificate}, MinVersion: tls.VersionTLS12})))
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}
