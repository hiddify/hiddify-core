package hcore

import (
	"sync"
	"testing"
	"time"
)

type pauseTestManager struct {
	mu     sync.Mutex
	events []string
	woken  chan struct{}
}

func (m *pauseTestManager) add(event string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, event)
}

func (m *pauseTestManager) DevicePause() { m.add("pause") }
func (m *pauseTestManager) DeviceWake() {
	m.add("wake")
	if m.woken != nil {
		close(m.woken)
	}
}

type pauseTestCloser func()

func (f pauseTestCloser) CloseIdleConnections() { f() }

func TestPauseClosesIdleConnectionsFirst(t *testing.T) {
	m := &pauseTestManager{}
	pauseBox(pauseTestCloser(func() { m.add("close") }), m)
	wakeBox(m)
	if got := m.events; len(got) != 3 || got[0] != "close" || got[1] != "pause" || got[2] != "wake" {
		t.Fatalf("events = %v; want close, pause, wake", got)
	}
}

func TestWakeDuringIdleCleanupIsNotLost(t *testing.T) {
	m := &pauseTestManager{woken: make(chan struct{})}
	closing, release, paused := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		pauseBox(pauseTestCloser(func() { close(closing); <-release }), m)
		close(paused)
	}()
	<-closing
	attempted := make(chan struct{})
	go func() { close(attempted); wakeBox(m) }()
	<-attempted
	var wokeEarly bool
	select {
	case <-m.woken:
		wokeEarly = true
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-paused:
	case <-time.After(5 * time.Second):
		t.Fatal("pause did not finish")
	}
	select {
	case <-m.woken:
	case <-time.After(5 * time.Second):
		t.Fatal("wake did not finish")
	}
	if wokeEarly {
		t.Fatal("wake overtook idle cleanup: the subsequent DevicePause loses it")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.events) != 2 || m.events[0] != "pause" || m.events[1] != "wake" {
		t.Fatalf("events = %v; want pause, wake", m.events)
	}
}

func TestDeviceCallbacksWithoutManager(t *testing.T) {
	pauseBox(pauseTestCloser(func() { t.Fatal("closed a box without a pause manager") }), nil)
	wakeBox(nil)
}
