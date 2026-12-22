package hcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/common/monitoring"
	"github.com/sagernet/sing/common/control"
)

// With IPv4 forwarding on for the interface the core's connections leave by, Windows sends them
// back into the core's own TUN and no proxy answers (see egressRouting.blocksTunnel). The core
// tells the app so, with NO_AVAILABLE_PROXIES (hiddify-app#3015), and turns the forwarding off only
// when the user asks (DisableEgressForwarding): a mobile hotspot or a shared connection needs it.
// It goes back on once the TUN is closed, where it does no harm.
var egressForwarding struct {
	sync.Mutex
	off []forwardingSwitch
}

// forwardingSwitch is an interface whose IPv4 forwarding the core turned off.
type forwardingSwitch struct {
	LUID uint64 `json:"luid"`
	Name string `json:"name"`
}

const forwardingMarker = "forwarding.on"

// egressThroughTun tells whether the running config's TUN takes the default route.
var egressThroughTun atomic.Bool

// Replaced in tests, which have no such interface.
var (
	blockedEgress  = (*HiddifyInstance).blockedEgress
	readForwarding = ipv4Forwarding
	setForwarding  = setIPv4Forwarding
)

// blockedEgress is the interface whose forwarding keeps the core's own connections in its TUN, or
// nil. It is read each time: a hotspot can turn forwarding on, or off, while the core runs.
func (h *HiddifyInstance) blockedEgress() *control.Interface {
	if !egressThroughTun.Load() {
		return nil
	}
	box := h.Box()
	if box == nil {
		return nil
	}
	monitor := box.Network().InterfaceMonitor()
	if monitor == nil {
		return nil
	}
	iface := monitor.DefaultInterface()
	if iface == nil || !interfaceEgressRouting(iface.Index).blocksTunnel() {
		return nil
	}
	return iface
}

// connectivityReason is why no proxy answers, where the core knows it.
func connectivityReason(h *HiddifyInstance, state CoreStates) (MessageType, string) {
	if state == CoreStates_NO_AVAILABLE_PROXIES {
		if iface := blockedEgress(h); iface != nil {
			return MessageType_EGRESS_FORWARDING_ON, iface.Name
		}
	}
	return MessageType_EMPTY, ""
}

// DisableEgressForwarding takes no interface from the caller: it reaches the privileged engine, and
// may change only the one that engine itself dials through.
func (s *CoreService) DisableEgressForwarding(ctx context.Context, _ *hcommon.Empty) (*hcommon.Response, error) {
	if err := static.disableEgressForwarding(); err != nil {
		Log(LogLevel_WARNING, LogType_CORE, "turning IPv4 forwarding off: ", err.Error())
		return &hcommon.Response{Code: hcommon.ResponseCode_FAILED, Message: err.Error()}, nil
	}
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}

func (h *HiddifyInstance) disableEgressForwarding() error {
	// held with the look at the running service: a stop takes the service out before it restores,
	// so forwarding is never turned off after the restore that would put it back
	egressForwarding.Lock()
	defer egressForwarding.Unlock()
	if h.startedService.Load() == nil {
		return errors.New("the core is not running")
	}
	iface := blockedEgress(h)
	if iface == nil {
		return nil // already off
	}
	luid, err := interfaceLUID(iface.Index)
	if err != nil {
		return err
	}
	if err := turnForwardingOffLocked(forwardingSwitch{LUID: luid, Name: iface.Name}); err != nil {
		return err
	}
	Log(LogLevel_INFO, LogType_CORE, "turned IPv4 forwarding off on ", iface.Name, " until the VPN stops")
	// every result so far was measured through the loop
	if _, ctx := h.running(); ctx != nil {
		monitoring.Get(ctx).NetworkChanged()
	}
	return nil
}

// turnForwardingOffLocked writes the marker before the change, so a core killed right after it is
// undone too.
func turnForwardingOffLocked(it forwardingSwitch) error {
	if len(egressForwarding.off) == 0 {
		// what an earlier restore could not turn back on: tried again at this core's stop
		egressForwarding.off, _ = readForwardingMarker(leftoverPath(sWorkingPath, forwardingMarker))
	}
	before := egressForwarding.off
	kept := false
	for _, old := range before {
		kept = kept || old.LUID == it.LUID
	}
	if !kept {
		egressForwarding.off = append(before[:len(before):len(before)], it)
		writeForwardingMarker(egressForwarding.off)
	}
	err := setForwarding(it.LUID, false)
	if err == nil {
		var on bool
		if on, err = readForwarding(it.LUID); err == nil && on {
			err = errors.New("the system kept it on")
		}
	}
	if err != nil {
		if !kept {
			egressForwarding.off = before
			writeForwardingMarker(before)
		}
		return fmt.Errorf("%s: %w", it.Name, err)
	}
	return nil
}

// restoreEgressForwarding turns back on what DisableEgressForwarding turned off, once the TUN is
// closed. What could not be restored stays in the marker, for the next core's cleanup.
func restoreEgressForwarding() {
	egressForwarding.Lock()
	defer egressForwarding.Unlock()
	if len(egressForwarding.off) == 0 {
		return
	}
	failed := restoreForwarding(egressForwarding.off, func(level LogLevel, message string) {
		Log(level, LogType_CORE, message)
	})
	egressForwarding.off = failed // the next stop tries again, and the marker of the next switch keeps them
	writeForwardingMarker(failed)
}

func restoreForwarding(switches []forwardingSwitch, logf func(level LogLevel, message string)) (failed []forwardingSwitch) {
	for _, it := range switches {
		on, err := readForwarding(it.LUID)
		if err == nil && on {
			continue // turned on again meanwhile
		}
		if err == nil {
			err = setForwarding(it.LUID, true)
		}
		if err != nil {
			logf(LogLevel_WARNING, "turning IPv4 forwarding back on for "+it.Name+": "+err.Error())
			failed = append(failed, it)
			continue
		}
		logf(LogLevel_INFO, "turned IPv4 forwarding back on for "+it.Name)
	}
	return failed
}

func writeForwardingMarker(switches []forwardingSwitch) {
	writeForwardingMarkerTo(leftoverPath(sWorkingPath, forwardingMarker), switches)
}

func writeForwardingMarkerTo(path string, switches []forwardingSwitch) {
	var content []byte
	if len(switches) > 0 {
		content, _ = json.Marshal(switches)
	}
	writeMarker(path, content)
}

// readForwardingMarker is what the marker at path names; nothing when there is none.
func readForwardingMarker(path string) ([]forwardingSwitch, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	var switches []forwardingSwitch
	err = json.Unmarshal(content, &switches)
	return switches, err
}

// cleanupForwarding turns back on the forwarding a killed core left off (see CleanupLeftovers).
// What it could not (the adapter is unplugged, or not up yet at boot) stays in the marker.
func cleanupForwarding(workingDir string, logf func(level LogLevel, message string)) {
	path := leftoverPath(workingDir, forwardingMarker)
	if path == "" {
		return
	}
	switches, err := readForwardingMarker(path)
	if err != nil {
		logf(LogLevel_WARNING, "reading the forwarding a stopped core turned off: "+err.Error())
	}
	writeForwardingMarkerTo(path, restoreForwarding(switches, logf))
}
