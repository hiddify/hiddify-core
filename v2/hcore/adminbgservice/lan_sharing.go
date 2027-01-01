package adminbgservice

import (
	"log"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
)

// The LAN sharing ports (adminbg.SharedPorts) need an inbound rule in the Windows firewall: Windows
// asks the user about a program that listens, but a service has no desktop to ask on, and its port
// is blocked in silence. The rules are for this program and those ports, from the
// local network unless a port is for the internet too, and is there only while an
// engine shares: it is removed before the engine stops, and one a crash left goes as the service
// starts again. Linux and macOS have no such rule (lan_sharing_other.go).

// lanFirewall is the system's firewall (a fake in the tests).
type lanFirewall interface {
	// Allow lets the network reach the ports, in place of those allowed before.
	Allow(ports adminbg.Ports) error
	// Remove removes what Allow set; it is no error when there is nothing.
	Remove() error
}

// lanSharingGuard keeps the rule in step with the engine; the service's mutex is held, or no engine
// can run yet. Nil in tests.
type lanSharingGuard struct {
	firewall lanFirewall
	// ports are those the rule allows, none for no rule
	ports adminbg.Ports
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
// still reach the ports.
func (g *lanSharingGuard) apply(settingsJSON string) {
	if g == nil {
		return
	}
	ports := adminbg.SharedPorts(settingsJSON)
	if ports == (adminbg.Ports{}) {
		g.remove()
		return
	}
	if ports == g.ports {
		return
	}
	if err := g.firewall.Allow(ports); err != nil {
		g.ports, g.leftover = adminbg.Ports{}, true
		log.Printf("admin_bgservice: LAN sharing: the system firewall could not be opened for %+v, other devices may not reach them: %v", ports, err)
		return
	}
	g.ports, g.leftover = ports, false
	log.Printf("admin_bgservice: LAN sharing: the system firewall is open for %+v", ports)
}

func (g *lanSharingGuard) remove() {
	if g == nil || (g.ports == (adminbg.Ports{}) && !g.leftover) {
		return
	}
	err := g.firewall.Remove()
	g.ports, g.leftover = adminbg.Ports{}, err != nil
	if err != nil {
		log.Printf("admin_bgservice: LAN sharing: the system firewall's rule could not be removed: %v", err)
	}
}
