package hcore

import (
	"strconv"
	"sync"

	"golang.org/x/sys/windows/registry"
)

// bootID names this run of the system: Windows counts its boots, whatever the clock says. Empty when
// the system does not tell. A variable for the tests.
var bootID = sync.OnceValue(func() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management\PrefetchParameters`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	count, _, err := key.GetIntegerValue("BootId")
	if err != nil {
		return ""
	}
	return strconv.FormatUint(count, 10)
})
