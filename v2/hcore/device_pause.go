package hcore

import "sync"

type idleConnectionCloser interface {
	CloseIdleConnections()
}

type devicePauseManager interface {
	DevicePause()
	DeviceWake()
}

// Closing idle connections may block. A wake arriving during it must run after
// DevicePause, otherwise the final state is paused despite the wake.
var devicePauseAccess sync.Mutex

func pauseBox(box idleConnectionCloser, manager devicePauseManager) {
	devicePauseAccess.Lock()
	defer devicePauseAccess.Unlock()
	if manager == nil {
		return
	}
	box.CloseIdleConnections()
	manager.DevicePause()
}

func wakeBox(manager devicePauseManager) {
	devicePauseAccess.Lock()
	defer devicePauseAccess.Unlock()
	if manager == nil {
		return
	}
	manager.DeviceWake()
}
