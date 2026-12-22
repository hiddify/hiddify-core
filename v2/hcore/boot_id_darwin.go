package hcore

import (
	"sync"

	"golang.org/x/sys/unix"
)

// bootID names this run of the system: another one after each restart, whatever the clock says.
// Empty when the system does not tell. A variable for the tests.
var bootID = sync.OnceValue(func() string {
	id, err := unix.Sysctl("kern.bootsessionuuid")
	if err != nil {
		return ""
	}
	return id
})
