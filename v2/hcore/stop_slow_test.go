package hcore

import (
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// slowCloser blocks the box's close until released.
type slowCloser struct {
	release chan struct{}
	once    sync.Once
}

func (s *slowCloser) Name() string { return "slow-closer" }
func (s *slowCloser) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage == adapter.StartStateInitialize {
		scope.Add(func() error { <-s.release; return nil })
	}
	return nil
}
func (s *slowCloser) unblock() { s.once.Do(func() { close(s.release) }) }

// The note that a close takes long became the last step of the hang report, with the full path of the
// goroutine dump, whose home folder has the user's name: the report's crash part is not encrypted.
func TestHangReportOfASlowStopHasNoPath(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	previous := extraServices
	closer := &slowCloser{release: make(chan struct{})}
	extraServices = func() []adapter.LifecycleService { return []adapter.LifecycleService{closer} }
	t.Cleanup(func() { extraServices = previous })

	began := time.Now()
	instance, err := NewService(libbox.BaseContext(nil), option.Options{}, nil)
	require.NoError(t, err)
	closed := make(chan struct{})
	go func() { defer close(closed); closeService(instance) }()
	time.Sleep(3500 * time.Millisecond) // past the note, which comes after 3s
	report := hangReport("stop", began, "it has run", CoreStates_STOPPING, lastStep.Load(), "")
	closer.unblock()
	<-closed

	require.NotContains(t, report, dir)
	require.Contains(t, report, "last step done: start/service: starting the inbounds", "the step before the one it hangs in")
}
