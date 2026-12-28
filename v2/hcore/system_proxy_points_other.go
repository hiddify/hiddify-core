//go:build !linux || android

package hcore

// systemProxyMayPointAt: macOS's restoreSystemProxy looks at it itself, and Windows's turns the proxy
// off wherever it points, as before.
func systemProxyMayPointAt(string) bool { return true }
