package hprocess

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Alive reports whether the process with the id is still running. That it can be opened says
// nothing: Windows keeps an ended process for as long as anyone holds a handle to it, so ask the
// process itself, and give our own handle back at once.
func Alive(pid int32) bool {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		// it is there, only not ours to open
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(handle)
	event, err := windows.WaitForSingleObject(handle, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}
