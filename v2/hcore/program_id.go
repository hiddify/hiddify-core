package hcore

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// programID names the installed app where an update ends a VPN that runs: iOS puts each install into a directory of its
// own. The VPN's extension and the app, which reads what the extension left, are two programs in that directory, so it
// is the directory that counts. "" on the other systems: an update does not end the VPN there, and an AppImage runs from
// another path at each start. A variable for the tests.
var programID = sync.OnceValue(func() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	return installID(runtime.GOOS, path)
})

// installID is of the directory that holds the app of the program at path; a hash, as it names the device's container.
func installID(system, path string) string {
	if system != "ios" {
		return ""
	}
	for path != filepath.Dir(path) {
		directory := filepath.Dir(path)
		if strings.HasSuffix(path, ".app") {
			// its name alone: the system gives the same directory with and without /private before it
			sum := sha256.Sum256([]byte(filepath.Base(directory)))
			return hex.EncodeToString(sum[:8])
		}
		path = directory
	}
	return ""
}
