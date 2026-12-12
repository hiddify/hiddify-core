package hcore

import (
	"context"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing/service/pause"
)

func (s *CoreService) Close(ctx context.Context, closeReq *CloseRequest) (*hcommon.Empty, error) {
	if closeReq == nil {
		return nil, nil
	}
	CloseGrpcServer(closeReq.Mode) // it looks at grpcServer under its lock
	return &hcommon.Empty{}, nil
}

type idleConnectionCloser interface {
	CloseIdleConnections()
}

// Pause is called when the device goes to sleep (iOS sleep, Android Doze, macOS sleep). As
// sing-box's libbox does, it first closes the idle connections, so that no stale socket to a
// server is reused after the wake, then pauses the pause-aware parts of the box (URL tests,
// WARP failover, ...). It stays paused until WakeNow (or Wake, off iOS).
func Pause() {
	ins := static.Instance()
	if ins == nil || ins.Box() == nil {
		return // no running core: nothing to pause
	}
	pauseBox(ins.Box(), ins.PauseManager())
}

func pauseBox(box idleConnectionCloser, manager pause.Manager) {
	if manager == nil {
		return
	}
	box.CloseIdleConnections()
	manager.DevicePause()
}

// Wake is the platform's wake callback. iOS calls the packet tunnel's wake() for every push and
// background task, while the device stays asleep, so there it does not end the pause; the iOS
// app ends it with WakeNow when the screen turns on. Elsewhere the callback is a real wake.
func Wake() {
	if C.IsIos {
		return
	}
	WakeNow()
}

// WakeNow ends the pause of the running core.
func WakeNow() {
	ins := static.Instance()
	if ins == nil {
		return // no running core: nothing to wake
	}
	wakeBox(ins.PauseManager())
}

func wakeBox(manager pause.Manager) {
	if manager == nil {
		return
	}
	manager.DeviceWake()
}
