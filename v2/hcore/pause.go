package hcore

import (
	"context"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/common/monitoring"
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
// app ends it with WakeNow when the screen turns on. Elsewhere the callback is a real wake. On a Mac
// the wake also resets the network (resetNetworkAfterWake).
func Wake() {
	if C.IsIos {
		return
	}
	WakeNow()
	if C.IsDarwin {
		resetNetworkAfterWake()
	}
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

// networkResetter is the part of the box's network a wake resets.
type networkResetter interface {
	ResetNetwork(ctx context.Context)
}

// networkChangeListener is the outbound monitoring, told that the network changed.
type networkChangeListener interface {
	NetworkChanged()
}

// resetNetworkAfterWake drops the connections the sleep left behind and has every proxy tested
// again, after a macOS wake (the packet tunnel's wake()). The sockets of the connections that
// were open when the Mac slept are dead after the wake, often on another network, and the
// connections through them stalled until each timed out: the TUN looked stuck until the user
// reconnected (hiddify-app#2856). Windows (power events) and Linux (logind) do the same inside
// hiddify-sing-box, which sees their power events itself; the Mac tells only the extension.
func resetNetworkAfterWake() {
	ins := static.Instance()
	if ins == nil || ins.Box() == nil {
		return // no running core: nothing to reset
	}
	ctx := ins.Context()
	var listener networkChangeListener
	if monitor := monitoring.Get(ctx); monitor != nil {
		listener = monitor
	}
	resetBoxNetwork(ctx, ins.Box().Network(), listener)
}

func resetBoxNetwork(ctx context.Context, network networkResetter, listener networkChangeListener) {
	if network != nil {
		network.ResetNetwork(ctx)
	}
	if listener != nil {
		listener.NetworkChanged()
	}
}
