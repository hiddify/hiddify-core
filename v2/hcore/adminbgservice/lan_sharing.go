package adminbgservice

import (
	"log"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
)

// The LAN sharing port (adminbg.SharedPort) needs an inbound rule in the Windows firewall: Windows
// asks the user about a program that listens, but a service has no desktop to ask on, and its port
// is blocked in silence. The rule is for this program and that one port, and is there only while an
// engine shares: it is removed before the engine stops, and one a crash left goes as the service
// starts again. Linux and macOS have no such rule (lan_sharing_other.go).

// lanFirewall is the system's firewall (a fake in the tests).
type lanFirewall interface {
	// Allow lets the network reach the TCP port, in place of the port allowed before.
	Allow(port uint16) error
	// Remove removes what Allow set; it is no error when there is nothing.
	Remove() error
}

// lanSharingGuard keeps the rule in step with the engine; the service's mutex is held, or no engine
// can run yet. Nil in tests.
type lanSharingGuard struct {
	firewall lanFirewall
	// port is the one the rule allows, 0 for no rule
	port uint16
	// leftover says that a rule may be there that could not be removed: it is tried again
	leftover bool
}

// restore removes the rule of a service that ended without doing so.
func (g *lanSharingGuard) restore() {
	if g != nil {
		g.leftover = true
		g.remove()
	}
}

// apply sets the rule for what the running engine shares with settingsJSON, or removes it. A rule
// that cannot be set does not stop the VPN: this computer and those the firewall lets in anyway
// still reach the port.
func (g *lanSharingGuard) apply(settingsJSON string) {
	if g == nil {
		return
	}
	port := adminbg.SharedPort(settingsJSON)
	if port == 0 {
		g.remove()
		return
	}
	if port == g.port {
		return
	}
	if err := g.firewall.Allow(port); err != nil {
		g.port, g.leftover = 0, true
		log.Printf("admin_bgservice: LAN sharing: the system firewall could not be opened for port %d, other devices may not reach it: %v", port, err)
		return
	}
	g.port, g.leftover = port, false
	log.Printf("admin_bgservice: LAN sharing: port %d is shared with the local network", port)
}

func (g *lanSharingGuard) remove() {
	if g == nil || (g.port == 0 && !g.leftover) {
		return
	}
	err := g.firewall.Remove()
	g.port, g.leftover = 0, err != nil
	if err != nil {
		log.Printf("admin_bgservice: LAN sharing: the system firewall's rule could not be removed: %v", err)
	}
}
