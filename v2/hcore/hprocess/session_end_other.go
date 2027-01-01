//go:build !windows

package hprocess

// WatchSessionEnd does nothing here: the other systems end a process with a signal.
func WatchSessionEnd(func()) error { return nil }
