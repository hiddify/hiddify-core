package panel

import (
	"net/netip"
	"strings"
	"sync/atomic"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// IKEv2Inbound starts the tag of the IKEv2 server, whose clients' source is their address in the tunnel: where they are
// can not be told.
const IKEv2Inbound = InboundPrefix + "ikev2"

// internet says whether the running config lets users come from the internet.
var internet atomic.Bool

// SetInternet tells the guard of the packets who may come.
func SetInternet(open bool) { internet.Store(open) }

// guardPackets has the rules on a user's destinations (config.panelGuardRules) checked for each packet: the router checks
// the first of a UDP session, and the ones after it can go anywhere.
func guardPackets(conn N.PacketConn, metadata adapter.InboundContext) N.PacketConn {
	source := metadata.Source.Addr.Unmap()
	switch {
	case strings.HasPrefix(metadata.Inbound, InboundPrefix):
	case strings.HasPrefix(metadata.Inbound, SharedPrefix) && !source.IsLoopback(): // this device may use the port itself
	default:
		return conn
	}
	outside := strings.HasPrefix(metadata.Inbound, IKEv2Inbound) || !isLocal(source)
	return &guardedPackets{PacketConn: conn, first: metadata.Destination, local: !(outside && internet.Load())}
}

// guardedPackets hides the connection inside, which a copy would else read itself.
type guardedPackets struct {
	N.PacketConn
	first M.Socksaddr // what the rules allowed
	local bool        // the local network is allowed
}

// The room that the protocol needs around a packet: without it, writing the first answer ends the core. Nothing else of the
// connection inside is told, as a copy would then read it past the guard.
func (c *guardedPackets) FrontHeadroom() int { return N.CalculateFrontHeadroom(c.PacketConn) }
func (c *guardedPackets) RearHeadroom() int  { return N.CalculateRearHeadroom(c.PacketConn) }

func (c *guardedPackets) ReadPacket(buffer *buf.Buffer) (M.Socksaddr, error) {
	start := buffer.Start()
	for {
		destination, err := c.PacketConn.ReadPacket(buffer)
		if err != nil || c.allows(destination) {
			return destination, err
		}
		buffer.Resize(start, 0) // lost, as on a line that leads nowhere
	}
}

func (c *guardedPackets) allows(destination M.Socksaddr) bool {
	if destination.IsFqdn() {
		// the rules looked the first name up; another may lead here
		return destination.Fqdn == c.first.Fqdn
	}
	address := destination.Addr.Unmap()
	return !isOwn(address) && (c.local || !isLocal(address))
}

// isOwn says whether address is this device itself.
func isOwn(address netip.Addr) bool { return address.IsLoopback() || address.IsUnspecified() }
