package hcore

import (
	"strings"
	"sync/atomic"

	"github.com/hiddify/hiddify-core/v2/config"
	sbox "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/monitoring"
)

// ConnectionInfo is the running connection as a platform's service shows it where the app does not
// run (the iOS home screen widget): the state, and the proxy and ping of the app's home card.
type ConnectionInfo struct {
	State CoreStates
	// Delay is the ping of the whole path in ms: 0 not known yet, 65000 or more a timeout.
	Delay int32
	// Proxy is the name of the server in use, "" while none is selected; Group is the group that
	// chose it, "" when the user did.
	Proxy    string
	Group    string
	Type     string
	Country  string
	Insecure bool
	// Hop is where the chain hop stands: "on", "connecting", "waiting" or "failed"; "" with no chain.
	Hop string
}

// connectionHandler is told of each change of ConnectionInfo while the core runs.
var connectionHandler atomic.Pointer[func(ConnectionInfo)]

// SetConnectionHandler sets the handler told of the connection when it changes; nil removes it. It
// is called on the connectivity watcher, which a stop waits for: nothing is told after a stop, and
// the handler must not call the core.
func SetConnectionHandler(handler func(ConnectionInfo)) {
	if handler == nil {
		connectionHandler.Store(nil)
		return
	}
	connectionHandler.Store(&handler)
}

// readConnection is replaced in tests, which have no outbound to ping.
var readConnection = (*HiddifyInstance).connectionInfo

// tellConnection tells the handler of the connection in state, unless it is what last holds.
func (h *HiddifyInstance) tellConnection(state CoreStates, last *ConnectionInfo) {
	handler := connectionHandler.Load()
	if handler == nil {
		return
	}
	info := readConnection(h, *last)
	info.State = state
	if info == *last {
		return
	}
	*last = info
	(*handler)(info)
}

// connectionInfo reads the connection as the app does from the main list (ActiveProxyCardData),
// without making that list: it runs at every look at the pings.
func (h *HiddifyInstance) connectionInfo(last ConnectionInfo) ConnectionInfo {
	var info ConnectionInfo
	box, ctx := h.running()
	if ctx == nil || box == nil || h.UrlTestHistory() == nil {
		return info
	}
	monitor := monitoring.Get(ctx)
	if monitor == nil {
		return info
	}
	picked := h.memberInUse(box, config.OutboundSelectTag)
	if picked == "" {
		return info
	}
	server := picked
	if isGroupTag(box, picked) {
		info.Group = TrimTagName(picked)
		if member := h.memberInUse(box, picked); member != "" {
			server = member
		}
	}
	info.Proxy = TrimTagName(server)
	info.Insecure = adapter.InsecureReason(box.Outbound(), server) != ""
	if outbound, ok := box.Outbound().Outbound(server); ok {
		info.Type = plainType(displayTypeWithDetail(outbound))
	}
	serverHistory := monitor.OutboundHistory(server)
	if serverHistory != nil && serverHistory.IpInfo != nil {
		info.Country = serverHistory.IpInfo.CountryCode
	}
	path := serverHistory
	if hop := chainHop(box); hop != "" {
		hopHistory := monitor.OutboundHistory(hop)
		status := adapter.StatusConnecting
		if outbound, ok := box.Outbound().Outbound(hop); ok {
			status = outbound.Status()
		}
		extra := config.IsChainExtraSecurityTag(hop)
		info.Hop = hopState(status, historyDelay(hopHistory), extra, historyDelay(serverHistory))
		if extra {
			path = hopHistory // the traffic leaves through it
		}
	}
	info.Delay = historyDelay(path)
	if path != nil && path.Tentative && last.Proxy == info.Proxy {
		info.Delay = last.Delay // the test still runs: the ping before it stays
	}
	return info
}

// memberInUse is the member the group sends its connections through; for a balancer that spreads
// them the one it stands for (spreadMember).
func (h *HiddifyInstance) memberInUse(box *sbox.Box, tag string) string {
	outbound, ok := box.Outbound().Outbound(tag)
	if !ok {
		return ""
	}
	group, isGroup := outbound.(adapter.OutboundGroup)
	if !isGroup {
		return tag
	}
	if member := connectedVia(group); member != "" {
		return member
	}
	if member := spreadMember(group, h.UrlTestHistory()); member != "" {
		return member
	}
	return groupNow(group)
}

// hopState is where a chain hop stands. Extra security dials through the server: until that one
// answers, the hop's own results mean nothing.
func hopState(status adapter.Status, delay int32, extra bool, serverDelay int32) string {
	switch {
	case extra && !pingAlive(serverDelay):
		return "waiting"
	case status == adapter.StatusFailed:
		return "failed"
	case status == adapter.StatusReady && pingAlive(delay):
		return "on"
	}
	return "connecting"
}

// scannerDetail is what a scanner adds to the display type: the endpoint it chose, or how its
// search stands (hiddify-sing-box hiddify/edgescan/status.go).
const scannerDetail = " · 🔍 "

// plainType is the display type without what is added for the proxies page: the scanner's detail,
// and after a colon why a failed proxy failed (adapter.DisplayType).
func plainType(display string) string {
	display, _, _ = strings.Cut(display, scannerDetail)
	display, _, _ = strings.Cut(display, ": ")
	return display
}
