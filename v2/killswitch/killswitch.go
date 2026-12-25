// Package killswitch keeps the kill switch's system firewall rule: while it is in place nothing
// leaves the computer but what goes through the TUN, the core's own connections (to the proxy
// servers), loopback, DHCP and IPv6 neighbour discovery, and the local network when allowed.
//
// The rule is kernel state that outlives the process that set it: persistent WFP objects on
// Windows, an nftables table on Linux, a pf anchor on macOS. A crash of the privileged service,
// whose process the core runs in, so leaves the computer without network instead of without VPN.
// Only Release removes it. A small state file next to the service's data says that the rule may
// be in place, so a service that starts again (after a crash, or a reboot, which clears the rule
// on Linux and macOS) puts it back instead of dropping it.
package killswitch

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
)

// StateFileName is the state file, in the directory given to New.
const StateFileName = "killswitch.json"

// ErrUnsupported is the error on a system with no firewall here.
var ErrUnsupported = errors.New("the kill switch firewall is not supported on this system")

// Options are what the rule lets out besides loopback, DHCP and neighbour discovery.
type Options struct {
	// AllowLAN lets the local networks out: private and link-local addresses, multicast and
	// broadcast (printers, a NAS, the router).
	AllowLAN bool `json:"allow_lan"`
	// TunAddresses are the TUN's own addresses: what an app sends through the tunnel leaves from
	// them (Windows, macOS). The TUN's interface changes with every start, its addresses do not.
	TunAddresses []netip.Prefix `json:"tun_addresses,omitempty"`
	// TunInterface is the TUN's name, whose packets pass (Linux). The routing that auto_redirect
	// makes keeps an app's own source address on the packets it sends into the TUN.
	TunInterface string `json:"tun_interface,omitempty"`
	// Marks are the routing marks of the core's sockets, which pass (Linux).
	Marks []uint32 `json:"marks,omitempty"`
	// TunnelMark is the mark auto_redirect puts on the packets it sends into the TUN (Linux): they
	// pass, and only through the TUN. It needs TunInterface.
	TunnelMark uint32 `json:"tunnel_mark,omitempty"`
	// Executable is the program whose connections pass, the core's (Windows): empty for this
	// process's own.
	Executable string `json:"executable,omitempty"`
}

// State is the state file: what the rule was last set with, and what must follow.
type State struct {
	// Engaged says that the rule may be in place: it is written before the rule is set, and
	// removed only once the rule is gone.
	Engaged bool    `json:"engaged"`
	Options Options `json:"options"`
	// ReleasePending says that the user stopped the VPN and the rule goes unless a start follows
	// soon; a service that starts again with it set releases the rule.
	ReleasePending bool `json:"release_pending,omitempty"`
	// PfToken is the reference this rule holds on pf being enabled (macOS): pf was off before, and
	// Release gives it back, which turns pf off again unless something else enabled it meanwhile.
	PfToken string `json:"pf_token,omitempty"`
}

// backend is the firewall of one system.
type backend interface {
	// engage sets the rule, replacing one set before; it may record in state what release needs.
	engage(options Options, state *State) error
	// release removes the rule, and nothing else, whether or not it is in place.
	release(state *State) error
	// active says whether the rule is in place in the system.
	active() (bool, error)
}

// Firewall is the rule on this system, with its state file.
type Firewall struct {
	access  sync.Mutex
	path    string
	backend backend
}

// New is the firewall of this system, keeping its state file in directory.
func New(directory string) *Firewall {
	return &Firewall{path: filepath.Join(directory, StateFileName), backend: platformBackend()}
}

// Engage sets the rule with options, or sets it again with new ones. The state file says that it
// is engaged before the rule is set, so a crash in between still finds it.
func (f *Firewall) Engage(options Options) error {
	f.access.Lock()
	defer f.access.Unlock()
	state, _ := f.load()
	state.Engaged = true
	state.Options = options
	state.ReleasePending = false
	if err := f.save(state); err != nil {
		return fmt.Errorf("save the kill switch state: %w", err)
	}
	err := f.backend.engage(options, &state)
	// a pf token taken before a failure is still released by Release
	if saveErr := f.save(state); err == nil && saveErr != nil {
		err = fmt.Errorf("save the kill switch state: %w", saveErr)
	}
	return err
}

// Release removes the rule and the state file. The state file stays when the rule could not be
// removed, so it is tried again.
func (f *Firewall) Release() error {
	f.access.Lock()
	defer f.access.Unlock()
	state, _ := f.load()
	if err := f.backend.release(&state); err != nil {
		_ = f.save(state)
		return err
	}
	if err := os.Remove(f.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Active says whether the rule is in place in the system, whatever the state file says.
func (f *Firewall) Active() (bool, error) {
	return f.backend.active()
}

// Saved is the state file, and whether there is one.
func (f *Firewall) Saved() (State, bool) {
	f.access.Lock()
	defer f.access.Unlock()
	return f.load()
}

// SetReleasePending records that the rule goes soon (see State.ReleasePending). Nothing is written
// when the rule is not engaged.
func (f *Firewall) SetReleasePending(pending bool) error {
	f.access.Lock()
	defer f.access.Unlock()
	state, found := f.load()
	if !found || !state.Engaged || state.ReleasePending == pending {
		return nil
	}
	state.ReleasePending = pending
	return f.save(state)
}

func (f *Firewall) load() (State, bool) {
	var state State
	content, err := os.ReadFile(f.path)
	if err != nil {
		return state, false
	}
	if err := json.Unmarshal(content, &state); err != nil {
		// a damaged file still says that a rule may be in place: Release removes it, and a
		// restart without options cannot set it again
		return State{Engaged: true}, true
	}
	return state, true
}

// save writes the state file whole, or not at all: a half-written file must not lose the token.
func (f *Firewall) save(state State) error {
	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	temporary := f.path + ".tmp"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, f.path)
}
