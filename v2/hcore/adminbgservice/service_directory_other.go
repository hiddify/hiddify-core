//go:build (!linux && !windows) || android

package adminbgservice

import "os"

func prepareServiceDirectory(dir, action string) error {
	return os.MkdirAll(dir, 0o755)
}

func writeBuildStamp(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}
