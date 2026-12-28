//go:build !unix && !windows

package hprocess

import "os"

// Alive reports whether the process with the id is still running.
func Alive(pid int32) bool {
	_, err := os.FindProcess(int(pid))
	return err == nil
}
