package hcore

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sync"
	"time"
)

// programID names the installed program: another one after each install (iOS puts each into a directory of its own).
// A hash, as the path names the device's app container. A variable for the tests.
var programID = sync.OnceValue(func() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(path + info.ModTime().UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(sum[:8])
})
