package killswitch

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

var testOptions = Options{
	AllowLAN: true,
	TunAddresses: []netip.Prefix{
		netip.MustParsePrefix("172.19.0.1/28"),
		netip.MustParsePrefix("fdfe:dcba:9876::1/126"),
	},
	TunInterface: "hiddify-tun",
	Marks:        []uint32{0x4869, 0x2024},
	TunnelMark:   0x2023,
}

func TestPfRules(t *testing.T) {
	rules := pfRules(testOptions)
	// only what others may open to this machine passes without state: a connection of root that was open before
	// the rule must not, and the server's answers need the state to come in past rules of the user's own
	want := []string{
		"pass out quick on lo0 all # loopback",
		"pass out quick on lo0 all no state # loopback, connections opened from there or before",
		"pass out quick inet from 172.19.0.0/28 to any # tunnel",
		"pass out quick inet6 from fdfe:dcba:9876::/126 to any # tunnel",
		"pass out quick proto { tcp udp } all user root # core",
		"pass out quick inet proto udp from any port 68 to any port 67 # dhcp",
		"pass out quick inet6 proto udp from any port 546 to any port 547 # dhcpv6",
		"pass out quick inet6 proto icmp6 from any to any icmp6-type { 133 134 135 136 137 } # neighbour discovery",
		"pass out quick inet from any to { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 224.0.0.0/4, 255.255.255.255/32 } # local network",
		"pass out quick inet from any to { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 224.0.0.0/4, 255.255.255.255/32 } no state # local network, connections opened from there or before",
		"pass out quick inet6 from any to { fe80::/10, fc00::/7, ff00::/8 } # local network",
		"pass out quick inet6 from any to { fe80::/10, fc00::/7, ff00::/8 } no state # local network, connections opened from there or before",
	}
	lines := strings.Split(strings.TrimSpace(rules), "\n")
	if lines[0][0] != '#' || lines[len(lines)-1] != "block drop out quick all" {
		t.Fatalf("rules must start with a comment and end with the block:\n%s", rules)
	}
	if got := lines[1 : len(lines)-1]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("pf rules:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// without the local network, nothing to it passes
	if strings.Contains(pfRules(Options{TunAddresses: testOptions.TunAddresses}), "10.0.0.0/8") {
		t.Fatal("the local network passes while not allowed")
	}
}

func TestPfParsing(t *testing.T) {
	if token := pfToken("No ALTQ support in kernel\nALTQ related functions disabled\npf enabled\nToken : 12345678901\n"); token != "12345678901" {
		t.Fatalf("token %q", token)
	}
	if pfToken("pfctl: pf already enabled\n") != "" {
		t.Fatal("a token without one")
	}
	if !pfStatusEnabled("Status: Enabled for 0 days 00:01:02           Debug: Urgent\n\nState Table") {
		t.Fatal("enabled pf read as disabled")
	}
	if pfStatusEnabled("Status: Disabled                              Debug: Urgent\n") {
		t.Fatal("disabled pf read as enabled")
	}
}

func TestNftRuleset(t *testing.T) {
	var output, forward, postrouting []string
	for _, rule := range nftRules(testOptions) {
		switch rule.chain {
		case "output":
			output = append(output, rule.String())
		case "forward":
			forward = append(forward, rule.String())
		case "postrouting":
			postrouting = append(postrouting, rule.String())
		}
	}
	wantOutput := []string{
		`oifname "lo" accept`,
		// what auto_redirect sent to its port or marked, whose first route was by another interface
		`meta nfproto ipv4 ip daddr 127.0.0.0/8 accept`,
		`meta nfproto ipv6 ip6 daddr ::1/128 accept`,
		`oifname "hiddify-tun" accept`,
		`meta mark 0x2023 accept`,
		`meta mark 0x4869 accept`,
		`meta mark 0x2024 accept`,
		`meta nfproto ipv4 meta l4proto udp th sport 68 th dport 67 accept`,
		`meta nfproto ipv6 meta l4proto udp th sport 546 th dport 547 accept`,
		`meta nfproto ipv6 meta l4proto ipv6-icmp icmpv6 type 133 accept`,
		`meta nfproto ipv6 meta l4proto ipv6-icmp icmpv6 type 134 accept`,
		`meta nfproto ipv6 meta l4proto ipv6-icmp icmpv6 type 135 accept`,
		`meta nfproto ipv6 meta l4proto ipv6-icmp icmpv6 type 136 accept`,
		`meta nfproto ipv6 meta l4proto ipv6-icmp icmpv6 type 137 accept`,
		`meta nfproto ipv4 ip daddr 10.0.0.0/8 accept`,
		`meta nfproto ipv4 ip daddr 172.16.0.0/12 accept`,
		`meta nfproto ipv4 ip daddr 192.168.0.0/16 accept`,
		`meta nfproto ipv4 ip daddr 169.254.0.0/16 accept`,
		`meta nfproto ipv4 ip daddr 224.0.0.0/4 accept`,
		`meta nfproto ipv4 ip daddr 255.255.255.255/32 accept`,
		`meta nfproto ipv6 ip6 daddr fe80::/10 accept`,
		`meta nfproto ipv6 ip6 daddr fc00::/7 accept`,
		`meta nfproto ipv6 ip6 daddr ff00::/8 accept`,
	}
	if strings.Join(output, "\n") != strings.Join(wantOutput, "\n") {
		t.Fatalf("output chain:\n%s\nwant:\n%s", strings.Join(output, "\n"), strings.Join(wantOutput, "\n"))
	}
	if len(forward) != 2+len(lanPrefixes) || forward[0] != `iifname "hiddify-tun" accept` || forward[1] != `oifname "hiddify-tun" accept` {
		t.Fatalf("forward chain:\n%s", strings.Join(forward, "\n"))
	}
	// what auto_redirect marked for the TUN leaves by no other interface, once the TUN is gone
	if len(postrouting) != 1 || postrouting[0] != `oifname != "hiddify-tun" oifname != "lo" meta mark 0x2023 drop` {
		t.Fatalf("postrouting chain:\n%s", strings.Join(postrouting, "\n"))
	}
	ruleset := nftRuleset(Options{})
	if !strings.Contains(ruleset, "type filter hook output priority filter; policy drop;") ||
		!strings.Contains(ruleset, "type filter hook forward priority filter; policy drop;") ||
		!strings.Contains(ruleset, "type filter hook postrouting priority filter; policy accept;") {
		t.Fatalf("chains do not drop:\n%s", ruleset)
	}
	// no LAN, no TUN name: only loopback, DHCP and neighbour discovery pass, nothing is forwarded
	for _, prefix := range loopbackPrefixes {
		ruleset = strings.Replace(ruleset, "daddr "+prefix.String(), "", 1)
	}
	if strings.Contains(ruleset, "daddr") || strings.Contains(ruleset, "iifname") || strings.Contains(ruleset, "mark") {
		t.Fatalf("passes nothing asked for:\n%s", ruleset)
	}
}

func TestWfpFilters(t *testing.T) {
	filters, err := wfpFilters(testOptions)
	if err != nil {
		t.Fatal(err)
	}
	perLayer := map[wfpLayer][]wfpFilter{}
	for _, filter := range filters {
		perLayer[filter.layer] = append(perLayer[filter.layer], filter)
	}
	for _, layer := range wfpLayers {
		list := perLayer[layer]
		last := list[len(list)-1]
		if last.permit || last.weight() != wfpBlockWeight {
			t.Fatalf("%s: the last filter must block at the lowest weight: %s", layer, last)
		}
		var names []string
		for _, filter := range list[:len(list)-1] {
			if !filter.permit || filter.weight() <= wfpBlockWeight {
				t.Fatalf("%s: a pass that does not outweigh the block: %s", layer, filter)
			}
			if filter.layer.family() == 4 {
				for _, prefix := range append(filter.local, filter.remote...) {
					if !prefix.Addr().Is4() {
						t.Fatalf("%s: an IPv6 prefix: %s", layer, filter)
					}
				}
			}
			names = append(names, filter.name)
		}
		want := "loopback tunnel core dhcp local network"
		if layer.family() == 6 {
			want = "loopback tunnel core dhcpv6 neighbour discovery local network"
		}
		if strings.Join(names, " ") != want {
			t.Fatalf("%s: passes %q, want %q", layer, strings.Join(names, " "), want)
		}
	}
	tunnel := perLayer[wfpConnectV4][1]
	if len(tunnel.local) != 1 || tunnel.local[0] != netip.MustParsePrefix("172.19.0.0/28") {
		t.Fatalf("the tunnel passes by %v", tunnel.local)
	}
	if len(filters) > wfpMaxFilters {
		t.Fatalf("%d filters", len(filters))
	}
}

// The WFP structures must have the sizes of fwpmtypes.h on 64-bit Windows (wireguard-windows
// checks the same numbers).
func TestWfpLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit only")
	}
	for name, sizes := range map[string][2]uintptr{
		"FWPM_FILTER0":           {unsafe.Sizeof(fwpmFilter0{}), 200},
		"FWPM_FILTER_CONDITION0": {unsafe.Sizeof(fwpmFilterCondition0{}), 40},
		"FWPM_SUBLAYER0":         {unsafe.Sizeof(fwpmSublayer0{}), 72},
		"FWPM_PROVIDER0":         {unsafe.Sizeof(fwpmProvider0{}), 64},
		"FWP_VALUE0":             {unsafe.Sizeof(fwpValue0{}), 16},
		"FWP_BYTE_BLOB":          {unsafe.Sizeof(fwpByteBlob{}), 16},
		"FWP_V4_ADDR_AND_MASK":   {unsafe.Sizeof(fwpV4AddrAndMask{}), 8},
		"FWP_V6_ADDR_AND_MASK":   {unsafe.Sizeof(fwpV6AddrAndMask{}), 17},
	} {
		if sizes[0] != sizes[1] {
			t.Errorf("%s is %d bytes, want %d", name, sizes[0], sizes[1])
		}
	}
	var filter fwpmFilter0
	for name, offsets := range map[string][2]uintptr{
		"weight":             {unsafe.Offsetof(filter.weight), 96},
		"filterCondition":    {unsafe.Offsetof(filter.filterCondition), 120},
		"action":             {unsafe.Offsetof(filter.action), 128},
		"providerContextKey": {unsafe.Offsetof(filter.providerContextKey), 152},
		"filterID":           {unsafe.Offsetof(filter.filterID), 176},
	} {
		if offsets[0] != offsets[1] {
			t.Errorf("FWPM_FILTER0.%s at %d, want %d", name, offsets[0], offsets[1])
		}
	}
}

// fakeBackend is a firewall in memory; engage checks that the state file came first.
type fakeBackend struct {
	path      string
	in        bool
	options   Options
	failNext  error
	stateSeen bool
}

func (b *fakeBackend) engage(options Options, state *State) error {
	if content, err := os.ReadFile(b.path); err == nil && strings.Contains(string(content), `"engaged": true`) {
		b.stateSeen = true
	}
	if err := b.failNext; err != nil {
		b.failNext = nil
		return err
	}
	b.in, b.options = true, options
	state.PfToken = "42"
	return nil
}

func (b *fakeBackend) release(state *State) error {
	if err := b.failNext; err != nil {
		b.failNext = nil
		return err
	}
	b.in = false
	state.PfToken = ""
	return nil
}

func (b *fakeBackend) active() (bool, error) { return b.in, nil }

func newTestFirewall(t *testing.T) (*Firewall, *fakeBackend) {
	directory := t.TempDir()
	fake := &fakeBackend{path: filepath.Join(directory, StateFileName)}
	return &Firewall{path: fake.path, backend: fake}, fake
}

func TestStateFile(t *testing.T) {
	firewall, fake := newTestFirewall(t)
	if _, found := firewall.Saved(); found {
		t.Fatal("a state file before anything was set")
	}
	if err := firewall.Engage(testOptions); err != nil {
		t.Fatal(err)
	}
	if !fake.stateSeen {
		t.Fatal("the rule was set before the state file said so")
	}
	state, found := firewall.Saved()
	if !found || !state.Engaged || state.PfToken != "42" || !state.Options.AllowLAN || state.Options.TunInterface != "hiddify-tun" {
		t.Fatalf("state %+v", state)
	}
	if err := firewall.SetReleasePending(true); err != nil {
		t.Fatal(err)
	}
	if state, _ := firewall.Saved(); !state.ReleasePending {
		t.Fatal("release pending not saved")
	}
	// engaging again clears a pending release
	if err := firewall.Engage(testOptions); err != nil {
		t.Fatal(err)
	}
	if state, _ := firewall.Saved(); state.ReleasePending {
		t.Fatal("release still pending after an engage")
	}

	// a release that fails keeps the state file, with what the backend still needs
	fake.failNext = errors.New("busy")
	if err := firewall.Release(); err == nil {
		t.Fatal("release did not fail")
	}
	if state, found := firewall.Saved(); !found || state.PfToken != "42" {
		t.Fatalf("state after a failed release %+v %v", state, found)
	}
	if err := firewall.Release(); err != nil {
		t.Fatal(err)
	}
	if _, found := firewall.Saved(); found || fake.in {
		t.Fatal("state file or rule left after the release")
	}
	// releasing again is fine
	if err := firewall.Release(); err != nil {
		t.Fatal(err)
	}
	// no state file: nothing to mark pending
	if err := firewall.SetReleasePending(true); err != nil {
		t.Fatal(err)
	}
	if _, found := firewall.Saved(); found {
		t.Fatal("a pending release wrote a state file")
	}
}

func TestStateFileEngageFails(t *testing.T) {
	firewall, fake := newTestFirewall(t)
	fake.failNext = errors.New("no nftables")
	if err := firewall.Engage(testOptions); err == nil {
		t.Fatal("engage did not fail")
	}
	// a rule half set may be in place: the state file says so
	if state, found := firewall.Saved(); !found || !state.Engaged {
		t.Fatalf("state after a failed engage %+v %v", state, found)
	}
}

func TestStateFileDamaged(t *testing.T) {
	firewall, _ := newTestFirewall(t)
	if err := os.WriteFile(firewall.path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if state, found := firewall.Saved(); !found || !state.Engaged {
		t.Fatalf("a damaged state file must still say that a rule may be in place: %+v", state)
	}
}
