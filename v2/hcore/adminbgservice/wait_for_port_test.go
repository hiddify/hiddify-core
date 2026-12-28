package adminbgservice

import (
	"net"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/hcore/buildid"
	"github.com/hiddify/hiddify-core/v2/killswitch"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// A service that found its port taken ended, with the kill switch's firewall it had just set again in
// place: the computer was offline, and the app had nobody to ask.
func TestTheServiceWaitsForItsPort(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	previousPort, previousID, previousInterval := port, buildid.ID, portRetryInterval
	port, buildid.ID, portRetryInterval = taken.Addr().(*net.TCPAddr).Port, "test", 10*time.Millisecond
	t.Cleanup(func() { port, buildid.ID, portRetryInterval = previousPort, previousID, previousInterval })

	service := &hiddifyNext{}
	if err := service.Start(nil); err != nil {
		t.Fatalf("the service ended: %v", err)
	}
	address := taken.Addr().String()
	taken.Close()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if connection, err := net.Dial("tcp", address); err == nil {
			connection.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the service does not listen on the port that is free now")
		}
	}
	if err := service.Stop(nil); err != nil {
		t.Fatal(err)
	}
}

// The AppImage's service has nobody to start it again, and tells the app at once; it leaves a firewall
// it does not serve as it was.
func TestTheForegroundServiceFailsOnATakenPort(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", directory)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	next := &hiddifyNext{secret: "s"}
	if _, err := next.StartAdminBgGrpcServer(taken.Addr().String()); err == nil {
		t.Fatal("it serves on a port another program has")
	}
	if next.adminBg != nil {
		t.Fatal("the kill switch's firewall was touched")
	}
	if _, found := killswitch.New(directory).Saved(); found {
		t.Fatal("a firewall was recorded")
	}
}

// A service stopped while it waits does not take the port afterwards.
func TestWaitForPortEndsWithTheService(t *testing.T) {
	previous := portRetryInterval
	portRetryInterval = time.Hour
	t.Cleanup(func() { portRetryInterval = previous })
	ended := make(chan struct{})
	close(ended)
	if listener := waitForPort(freeAddress(t), ended); listener != nil {
		listener.Close()
		t.Fatal("it listens after the stop")
	}
}
