package adminbgservice

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// The service takes 32 MB of local files with a profile, but gRPC refused more than 4 MB.
func TestAProfileWithLargeFilesReachesTheService(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	previous := foregroundSecret
	t.Cleanup(func() { foregroundSecret = previous })
	secret := "0123456789012345678901234567890123456789"
	address := freeAddress(t)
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
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs(adminbg.SecretHeader, secret))
	_, err = NewHiddifyAdminBGClient(connection).Reload(ctx, &AdminBgStartRequest{
		ConfigContent: "{}", Resources: map[string][]byte{"rules.srs": make([]byte, 32<<20)},
	})
	if err == nil || !strings.Contains(err.Error(), "no running engine to reload") {
		t.Fatalf("the request did not reach the service: %v", err)
	}
}
