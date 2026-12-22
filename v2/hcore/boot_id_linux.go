package hcore

import (
	"os"
	"strings"
	"sync"
)

// bootID names this run of the system: another one after each restart, whatever the clock says.
// Empty when the system does not tell. Android has it too. A variable for the tests.
var bootID = sync.OnceValue(func() string {
	content, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(content))
})
