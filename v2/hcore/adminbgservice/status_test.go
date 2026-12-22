package adminbgservice

import (
	"context"
	"errors"
	"os"
	"runtime"
	"testing"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/hiddify/hiddify-core/v2/hcore/buildid"
)

// Status answers while a start, a stop or a reload holds the service: the app asks it every two
// seconds, and two answers that did not come in time made it give up on a VPN that ran.
func TestStatusAnswersDuringAnOperation(t *testing.T) {
	s := &hiddifyAdminBG{fullCore: true}
	s.setRunning()
	s.mutex.Lock() // a reload under way
	defer s.mutex.Unlock()
	answered := make(chan *AdminBgResponse, 1)
	go func() {
		response, _ := s.Status(context.Background(), &hcommon.Empty{})
		answered <- response
	}()
	select {
	case response := <-answered:
		if response.Message != "started" {
			t.Fatalf("status %q, want started", response.Message)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Status waited for the operation")
	}
}

// Exit has the service manager stop the service, which starts a process that only ended again.
func TestExitStopsThroughTheServiceManager(t *testing.T) {
	previous := exitProcess
	exited := make(chan int, 1)
	exitProcess = func(code int) { exited <- code }
	t.Cleanup(func() { exitProcess = previous })

	asked := make(chan struct{}, 1)
	s := &hiddifyAdminBG{stopByManager: func() error { asked <- struct{}{}; return nil }}
	response, err := s.Exit(context.Background(), nil)
	if err != nil || response.Message != "OK" {
		t.Fatalf("exit answered %v %v", response, err)
	}
	select {
	case <-asked:
	case <-exited:
		t.Fatal("the process ended by itself")
	case <-time.After(5 * time.Second):
		t.Fatal("the service manager was not asked")
	}
	select {
	case <-exited:
		t.Fatal("the process ended before the manager's stop")
	case <-time.After(50 * time.Millisecond):
	}

	// without a manager, or with one that refuses, the process ends by itself
	for _, stop := range []func() error{nil, func() error { return errors.New("refused") }} {
		s = &hiddifyAdminBG{stopByManager: stop}
		_, _ = s.Exit(context.Background(), nil)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Fatal("the process did not end")
		}
	}
}

// A service whose secret is gone does not serve root's API without one; the next install keeps the
// new secret.
func TestServiceWithoutItsSecretMakesOne(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	previousPort, previousID := port, buildid.ID
	port, buildid.ID = 0, "test"
	t.Cleanup(func() { port, buildid.ID = previousPort, previousID })

	service := &hiddifyNext{}
	if err := service.Start(nil); err != nil {
		t.Fatal(err)
	}
	if len(service.secret) < adminbg.MinSecretLength {
		t.Fatalf("the service runs with the secret %q", service.secret)
	}
	info, err := os.Stat(controlSecretPath())
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("the secret file: %v %v", info, err)
	}
	if kept, err := EnsureControlSecret(""); err != nil || kept != service.secret {
		t.Fatalf("an install changed the secret: %v", err)
	}
}
