package hprocess

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wsExToolWindow    = 0x00000080
	wsPopup           = 0x80000000

	sessionWindowClass = "HiddifySessionEnd"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procRegisterClass = user32.NewProc("RegisterClassExW")
	procCreateWindow  = user32.NewProc("CreateWindowExW")
	procDefWindowProc = user32.NewProc("DefWindowProcW")
	procGetMessage    = user32.NewProc("GetMessageW")
	procDispatch      = user32.NewProc("DispatchMessageW")
)

// windowClass is WNDCLASSEXW.
type windowClass struct {
	size       uint32
	style      uint32
	windowProc uintptr
	classExtra int32
	wndExtra   int32
	instance   windows.Handle
	icon       windows.Handle
	cursor     windows.Handle
	background windows.Handle
	menuName   *uint16
	className  *uint16
	iconSmall  windows.Handle
}

// windowMessage is MSG.
type windowMessage struct {
	window  uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
}

// WatchSessionEnd calls end once when Windows ends the user's session: a shutdown, a restart or a
// logoff. Windows tells only processes with a window, and ends the others without a word, so this
// makes one that is never shown. It is not a message-only window: those get no broadcasts.
//
// Windows may end the process as soon as the message is answered, so it is answered when end
// returns; end must take less than the 5 seconds after which Windows ends the process anyway.
func WatchSessionEnd(end func()) error {
	ready := make(chan error, 1)
	go func() {
		// a window belongs to the thread that made it, which must read its messages
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if _, err := createSessionWindow(end); err != nil {
			ready <- err
			return
		}
		ready <- nil
		var message windowMessage
		for {
			// 0 is WM_QUIT, -1 an error
			if got, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0); int32(got) <= 0 {
				return
			}
			procDispatch.Call(uintptr(unsafe.Pointer(&message)))
		}
	}()
	return <-ready
}

func createSessionWindow(end func()) (uintptr, error) {
	for _, proc := range []*windows.LazyProc{procRegisterClass, procCreateWindow, procDefWindowProc, procGetMessage, procDispatch} {
		if err := proc.Find(); err != nil {
			return 0, err
		}
	}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return 0, fmt.Errorf("module handle: %w", err)
	}
	name, err := windows.UTF16PtrFromString(sessionWindowClass)
	if err != nil {
		return 0, err
	}
	var once sync.Once
	class := windowClass{
		instance:  instance,
		className: name,
		windowProc: windows.NewCallback(func(window, message, wParam, lParam uintptr) uintptr {
			switch message {
			case wmQueryEndSession:
				return 1
			case wmEndSession:
				// 0: another program kept the session from ending
				if wParam != 0 {
					once.Do(end)
				}
				return 0
			}
			result, _, _ := procDefWindowProc.Call(window, message, wParam, lParam)
			return result
		}),
	}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := procRegisterClass.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return 0, fmt.Errorf("register the window class: %w", err)
	}
	window, _, err := procCreateWindow.Call(wsExToolWindow, uintptr(unsafe.Pointer(name)), 0, wsPopup,
		0, 0, 0, 0, 0, 0, uintptr(instance), 0)
	if window == 0 {
		return 0, fmt.Errorf("create the window: %w", err)
	}
	return window, nil
}
