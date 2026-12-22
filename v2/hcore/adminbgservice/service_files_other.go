//go:build !windows

package adminbgservice

// serviceExecutable: the service is registered with this program itself. macOS's installer copies the
// app before (macos/AdminBgService), and Linux's packages install it as root.
func serviceExecutable() (string, error) { return "", nil }

func copyServiceFiles(string) error { return nil }

func removeServiceFiles() {}

// goneForGood says whether the app at path, which is not there, was removed. A file system that is not
// mounted cannot be told from that, but the service runs from the same one, and would not run.
func goneForGood(path string) bool { return true }

func isServiceCopy(string) bool { return false }
