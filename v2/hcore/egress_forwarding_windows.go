package hcore

import (
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

func interfaceLUID(index int) (uint64, error) {
	luid, err := winipcfg.LUIDFromIndex(uint32(index))
	return uint64(luid), err
}

func ipv4Forwarding(luid uint64) (bool, error) {
	row, err := winipcfg.LUID(luid).IPInterface(windows.AF_INET)
	if err != nil {
		return false, err
	}
	return row.ForwardingEnabled, nil
}

func setIPv4Forwarding(luid uint64, on bool) error {
	// Init fills the values SetIpInterfaceEntry leaves as they are: only forwarding changes
	var row winipcfg.MibIPInterfaceRow
	row.Init()
	row.Family = windows.AF_INET
	row.InterfaceLUID = winipcfg.LUID(luid)
	row.ForwardingEnabled = on
	return row.Set()
}
