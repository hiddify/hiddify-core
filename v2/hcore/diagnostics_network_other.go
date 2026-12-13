//go:build !windows

package hcore

// systemInterfaces has nothing to add outside Windows: there the monitor follows the routing
// table, which the default interface already shows.
func systemInterfaces() any {
	return nil
}

// interfaceEgressRouting is known only on Windows, the one system where forwarding on the egress
// interface is known to break the binding of the core's dials.
func interfaceEgressRouting(int) *egressRouting {
	return nil
}
