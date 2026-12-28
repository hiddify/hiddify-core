//go:build unix

package hprocess

import (
	"os"
	"syscall"
)

// Alive reports whether the process with the id is still running.
func Alive(pid int32) bool {
	process, err := os.FindProcess(int(pid))
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}
