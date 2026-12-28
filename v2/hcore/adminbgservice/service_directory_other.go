//go:build (!linux && !windows) || android

package adminbgservice

import "os"

func prepareServiceDirectory(dir, action string) error {
	return os.MkdirAll(dir, 0o755)
}

func writeBuildStamp(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

// prepareCoreDirectory makes the engine's folder.
func prepareCoreDirectory(path string) error { return os.MkdirAll(path, 0o700) }
