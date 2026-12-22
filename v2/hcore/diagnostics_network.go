package hcore

import (
	"fmt"
	"sync"

	box "github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/control"
)

// networkDiagnostics is network.json in the sensitive part of a report: where the core's own
// connections leave the device.
//
// With auto_detect_interface the core binds every outbound socket to the default interface its
// monitor picks, and says which one only in an info line of box.log, which a report made at the
// warn level does not have. A wrong pick fails every dial the same way a broken network does
// (hiddify-app#2611: "The requested address is not valid in its context" for every server, DNS
// server and direct connection), so the report always names the pick and, where the system tells
// (Windows), the state of every interface it was picked from.
func networkDiagnostics() map[string]any {
	report := map[string]any{"coreRunning": false}
	if box := static.Box(); box != nil {
		report["coreRunning"] = true
		if monitor := box.Network().InterfaceMonitor(); monitor == nil {
			report["defaultInterface"] = "none: the config does not bind to the default interface"
		} else if defaultInterface := monitor.DefaultInterface(); defaultInterface == nil {
			report["defaultInterface"] = "none: the monitor found no default route"
		} else {
			summary := interfaceSummary(defaultInterface)
			if routing := interfaceEgressRouting(defaultInterface.Index); routing != nil {
				summary["routing"] = routing
				summary["routingBlocksTunnel"] = routing.blocksTunnel()
			}
			report["defaultInterface"] = summary
		}
	}
	if interfaces := systemInterfaces(); interfaces != nil {
		report["interfaces"] = interfaces
	}
	return report
}

// egressRouting is how the system routes on the interface the core binds its own dials to.
type egressRouting struct {
	IPv4Forwarding bool `json:"ipv4Forwarding"`
	IPv6Forwarding bool `json:"ipv6Forwarding"`
	WeakHostSend   bool `json:"weakHostSend"`
}

// blocksTunnel tells whether these switches stop a TUN from working. With IPv4 forwarding on the
// egress adapter, Windows stops honouring the IP_UNICAST_IF binding put on every outbound socket:
// the core's own dials follow the tun's default route back into the tun and are refused, so the
// app shows connected while nothing gets through (hiddify-core#207, seen with pktmon). IPv6
// forwarding and weak-host send are only reported: their effect alone was never seen.
func (r *egressRouting) blocksTunnel() bool {
	return r != nil && r.IPv4Forwarding
}

// egressRoutingWatch logs the routing switches of the interface the core's dials leave by, once
// per start and again when the monitor reports a new default interface (a switch flipped on the
// same interface is seen only at the next start or interface change), so a report made at the
// warn level still says why a "connected" VPN passes nothing.
type egressRoutingWatch struct {
	access sync.Mutex
	last   string
	read   func(index int) *egressRouting
	log    func(level LogLevel, message string)
}

func (w *egressRoutingWatch) check(iface *control.Interface) {
	if iface == nil {
		return
	}
	routing := w.read(iface.Index)
	if routing == nil {
		return
	}
	key := fmt.Sprintf("%d %+v", iface.Index, *routing)
	w.access.Lock()
	defer w.access.Unlock()
	if key == w.last {
		return
	}
	first := w.last == ""
	w.last = key
	switch {
	case routing.blocksTunnel():
		w.log(LogLevel_WARNING, fmt.Sprintf("IPv4 forwarding is on for %s, the interface the core's connections leave by: "+
			"Windows then sends them into the VPN's own tunnel and nothing gets through. "+
			"Turn forwarding off on it (Set-NetIPInterface -InterfaceAlias \"%s\" -Forwarding Disabled), "+
			"or stop the Routing and Remote Access service", iface.Name, iface.Name))
	case routing.IPv6Forwarding || routing.WeakHostSend || !first:
		w.log(LogLevel_INFO, fmt.Sprintf("egress interface %s: IPv4 forwarding %t, IPv6 forwarding %t, weak-host send %t",
			iface.Name, routing.IPv4Forwarding, routing.IPv6Forwarding, routing.WeakHostSend))
	}
}

// watchEgressRouting starts the watch for a running box whose TUN takes the default route, the
// only case where the switches matter: without it the core's dials have no tunnel to loop into.
func watchEgressRouting(running *box.Box, options *option.Options) {
	egressThroughTun.Store(routesThroughTun(options))
	if running == nil || !egressThroughTun.Load() {
		return
	}
	monitor := running.Network().InterfaceMonitor()
	if monitor == nil {
		return
	}
	watch := &egressRoutingWatch{
		read: interfaceEgressRouting,
		log:  func(level LogLevel, message string) { Log(level, LogType_CORE, message) },
	}
	// the monitor is the box's own and closes with it, and its callbacks with it
	monitor.RegisterCallback(func(iface *control.Interface, _ int) { watch.check(iface) })
	watch.check(monitor.DefaultInterface())
}

func routesThroughTun(options *option.Options) bool {
	if options == nil {
		return false
	}
	for _, inbound := range options.Inbounds {
		if inbound.Type != C.TypeTun {
			continue
		}
		switch tun := inbound.Options.(type) {
		case option.TunInboundOptions:
			return tun.AutoRoute
		case *option.TunInboundOptions:
			return tun != nil && tun.AutoRoute
		}
	}
	return false
}

// interfaceSummary names an interface and counts its addresses, without the addresses.
func interfaceSummary(iface *control.Interface) map[string]any {
	ipv4, ipv6 := 0, 0
	for _, prefix := range iface.Addresses {
		if prefix.Addr().Unmap().Is4() {
			ipv4++
		} else {
			ipv6++
		}
	}
	return map[string]any{
		"name":  iface.Name,
		"index": iface.Index,
		"ipv4":  ipv4,
		"ipv6":  ipv6,
	}
}
