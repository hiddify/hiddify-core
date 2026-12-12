package killswitch

import (
	"fmt"
	"net/netip"
	"syscall"
)

// The rule on Windows is a set of persistent WFP filters (they stay until deleted, also across a
// reboot) in a sublayer of their own, at the ALE layers that authorise a connection or a first
// datagram, going out (connect) and coming in (receive/accept), for each address family. In the
// sublayer a block of the lowest weight takes everything that no permit above it matches.
//
// WFP decides each sublayer apart, and a block in any sublayer wins over a permit in another
// (unless that permit is a hard one in a sublayer evaluated first). So the permits live in the same
// sublayer as the block, and their sublayer has the highest weight: no other software's permit
// overrides the block, and the block lets through nothing that another sublayer blocks (sing-tun's
// strict-route filters live in their own dynamic sublayer and keep working).

type wfpLayer int

const (
	wfpConnectV4 wfpLayer = iota
	wfpConnectV6
	wfpReceiveV4
	wfpReceiveV6
)

var wfpLayers = []wfpLayer{wfpConnectV4, wfpConnectV6, wfpReceiveV4, wfpReceiveV6}

func (l wfpLayer) family() int {
	if l == wfpConnectV4 || l == wfpReceiveV4 {
		return 4
	}
	return 6
}

func (l wfpLayer) String() string {
	return [...]string{"connect/v4", "connect/v6", "receive/v4", "receive/v6"}[l]
}

const (
	wfpPermitWeight = 10
	wfpBlockWeight  = 0
	// wfpMaxFilters is the number of filter keys the rule may use: Release deletes every key up to
	// it, also those a rule of another version set.
	wfpMaxFilters = 64
)

// wfpFilter is one filter. Its conditions of different fields must all match; several values of
// the same field match any (WFP ORs the conditions of one field).
type wfpFilter struct {
	name       string
	layer      wfpLayer
	permit     bool
	loopback   bool
	app        bool
	protocol   uint8
	localPort  uint16
	remotePort uint16
	icmpTypes  []uint8
	local      []netip.Prefix
	remote     []netip.Prefix
}

func (f wfpFilter) weight() uint8 {
	if f.permit {
		return wfpPermitWeight
	}
	return wfpBlockWeight
}

// wfpFilters is the rule's filters for options: the passes of each layer, then its block.
func wfpFilters(options Options) ([]wfpFilter, error) {
	var filters []wfpFilter
	for _, layer := range wfpLayers {
		family := layer.family()
		for _, item := range passes(options) {
			if item.family != 0 && item.family != family {
				continue
			}
			filter := wfpFilter{name: item.name, layer: layer, permit: true}
			switch {
			case item.loopback:
				filter.loopback = true
			case item.tunnel:
				filter.local = tunNetworks(options, family)
				if len(filter.local) == 0 {
					continue
				}
			case item.core:
				filter.app = true
			default:
				filter.protocol = item.protocol
				filter.localPort = item.localPort
				filter.remotePort = item.remotePort
				filter.icmpTypes = item.icmpTypes
				filter.remote = item.remote
			}
			filters = append(filters, filter)
		}
		filters = append(filters, wfpFilter{name: "block", layer: layer})
	}
	if len(filters) > wfpMaxFilters {
		return nil, fmt.Errorf("the kill switch needs %d filters, more than %d", len(filters), wfpMaxFilters)
	}
	return filters, nil
}

// String is the filter in words, for the logs and the tests.
func (f wfpFilter) String() string {
	text := fmt.Sprintf("%s %s", f.layer, map[bool]string{true: "permit", false: "block"}[f.permit])
	if f.loopback {
		text += " loopback"
	}
	if f.app {
		text += " app"
	}
	if f.protocol != 0 {
		text += fmt.Sprintf(" protocol=%d", f.protocol)
	}
	if f.localPort != 0 {
		text += fmt.Sprintf(" local-port=%d", f.localPort)
	}
	if f.remotePort != 0 {
		text += fmt.Sprintf(" remote-port=%d", f.remotePort)
	}
	if len(f.icmpTypes) > 0 {
		text += fmt.Sprintf(" icmp-type=%v", f.icmpTypes)
	}
	if len(f.local) > 0 {
		text += fmt.Sprintf(" local=%v", f.local)
	}
	if len(f.remote) > 0 {
		text += fmt.Sprintf(" remote=%v", f.remote)
	}
	return text + " # " + f.name
}

// wfpResult is the error of a WFP function's result. The functions return a 32-bit DWORD and the
// upper half of the register that holds it is undefined, so only the lower half is the code: with
// the whole register a "not found" may not equal fwpErr*NotFound and become a failure.
func wfpResult(result uintptr) error {
	if code := uint32(result); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
