//go:build !windows

package hcore

import "errors"

// Only Windows sends the core's connections back into its TUN for forwarding (interfaceEgressRouting).
var errForwardingNotSupported = errors.New("only on Windows")

func interfaceLUID(int) (uint64, error) { return 0, errForwardingNotSupported }

func ipv4Forwarding(uint64) (bool, error) { return false, errForwardingNotSupported }

func setIPv4Forwarding(uint64, bool) error { return errForwardingNotSupported }
