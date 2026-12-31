package config

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"

	"github.com/sagernet/sing-box/experimental/libbox"
)

const keepTopProfile = `{"outbounds":[
	{"type":"socks","tag":"a","server":"127.0.0.1","server_port":1081},
	{"type":"socks","tag":"b","server":"127.0.0.1","server_port":1082,"detour":"c"},
	{"type":"socks","tag":"c","server":"127.0.0.1","server_port":1083,"detour":"d"},
	{"type":"socks","tag":"d","server":"127.0.0.1","server_port":1084},
	{"type":"socks","tag":"e","server":"127.0.0.1","server_port":1085},
	{"type":"socks","tag":"hidden §hide§","server":"127.0.0.1","server_port":1086},
	{"type":"direct","tag":"direct"},
	{"type":"selector","tag":"group","outbounds":["a","b"]}
]}`

func TestUserProxyTagsAreTheSelectableProxies(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopProfile})
	if err != nil {
		t.Fatal(err)
	}
	if tags := UserProxyTags(input); !slices.Equal(tags, []string{"a", "b", "c", "d", "e"}) {
		t.Fatalf("tags = %v", tags)
	}
}

func TestFingerprintsChangeWithTheProxy(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	before, _ := ReadSingOptions(ctx, &ReadOptions{Content: keepTopProfile})
	after, _ := ReadSingOptions(ctx, &ReadOptions{Content: keepTopProfile})
	after.Outbounds[0].Options = before.Outbounds[4].Options // a now points where e does
	fingerprints := func(options *option.Options) map[string]string {
		items, _, err := StableProxyTags(ctx, options, nil)
		if err != nil {
			t.Fatal(err)
		}
		return Fingerprints(items)
	}
	old, new := fingerprints(before), fingerprints(after)
	if old["a"] == new["a"] {
		t.Fatal("a changed, its fingerprint did not")
	}
	if old["d"] != new["d"] || old["d"] == "" {
		t.Fatal("d is the same, its fingerprint must be too")
	}
}

func TestKeepOnlyProxiesKeepsDetoursAndHidden(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	input, _ := ReadSingOptions(ctx, &ReadOptions{Content: keepTopProfile})
	dropped := KeepOnlyProxies(ctx, input, map[string]bool{"b": true})
	if dropped != 2 {
		t.Fatalf("dropped %d, want 2 (a and e)", dropped)
	}
	var tags []string
	for _, out := range input.Outbounds {
		tags = append(tags, out.Tag)
	}
	// b goes through c, c through d; the hidden proxy, direct and the group are not the profile's proxies
	want := []string{"b", "c", "d", "hidden §hide§", "direct", "group"}
	if !slices.Equal(tags, want) {
		t.Fatalf("kept %v, want %v", tags, want)
	}

	opts := chainTestOptions(t, `{"chain-status":"off"}`)
	options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
	if err != nil {
		t.Fatal(err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	if items := selectorItems(options); slices.Contains(items, "a") || !slices.Contains(items, "b") {
		t.Fatalf("select = %v", items)
	}
}

func TestChosenProxiesAreTheProfilesOnly(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	input, _ := ReadSingOptions(ctx, &ReadOptions{Content: keepTopProfile})
	keep := ChosenProxies(input, []string{"b", "e", "gone", "direct", "hidden §hide§"})
	if len(keep) != 2 || !keep["b"] || !keep["e"] {
		t.Fatalf("kept %v, want b and e", keep)
	}
	if len(ChosenProxies(input, []string{"gone"})) != 0 {
		t.Fatal("a choice none of whose proxies is left kept something")
	}
}

func TestKeepTagsReadFromTheSettings(t *testing.T) {
	var options HiddifyOptions
	if err := json.Unmarshal([]byte(`{"keep-tags":["a","b"],"keep-top":5}`), &options); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(options.KeepTags, []string{"a", "b"}) || options.KeepTop != 5 {
		t.Fatalf("read %v, %d", options.KeepTags, options.KeepTop)
	}
}

const keepTopEndpointsProfile = `{"outbounds":[
	{"type":"socks","tag":"a","server":"127.0.0.1","server_port":1081},
	{"type":"socks","tag":"b","server":"127.0.0.1","server_port":1082}
],"endpoints":[
	{"type":"wireguard","tag":"wg","address":["172.16.0.2/32"],"private_key":"YNXtAzepDqRv9H52osJVDQnznT5AL11eGFTK9ZPVtWU=",
		"peers":[{"address":"127.0.0.1","port":51820,"public_key":"Z1XXLsKYkYxuiYjJIkRvtIKFepCYHTgON+GwPq7SOV4=","allowed_ips":["0.0.0.0/0"]}]},
	{"type":"wireguard","tag":"wg-server","listen_port":51821,"address":["172.16.0.3/32"],"private_key":"YNXtAzepDqRv9H52osJVDQnznT5AL11eGFTK9ZPVtWU=",
		"peers":[{"public_key":"Z1XXLsKYkYxuiYjJIkRvtIKFepCYHTgON+GwPq7SOV4=","allowed_ips":["172.16.0.4/32"]}]},
	{"type":"openvpn-client","tag":"ovpn","server":"127.0.0.1","server_port":1194},
	{"type":"warp","tag":"warp"}
]}`

// Keep top manages the client endpoints as it does the outbounds: they are lazy in the config the
// core runs, WARP too. A WireGuard that listens is a server: it runs.
func TestKeepTopMakesClientEndpointsLazy(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopEndpointsProfile})
	if err != nil {
		t.Fatal(err)
	}
	candidates := LazyProxyTags(input)
	if want := []string{"a", "b", "wg", "ovpn", "warp"}; !slices.Equal(candidates, want) {
		t.Fatalf("candidates = %v, want %v", candidates, want)
	}
	opts := chainTestOptions(t, `{"chain-status":"off","keep-top":1}`)
	options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
	if err != nil {
		t.Fatal(err)
	}
	if managed := ApplyKeepTop(options, opts, candidates, nil); managed != 5 {
		t.Fatalf("managed %d, want 5", managed)
	}
	// the ones at rest are looked at again every hour, not only when a kept one dies
	if refresh := options.Experimental.Monitoring.KeepTop.Refresh; refresh != badoption.Duration(time.Hour) {
		t.Errorf("keep_top.refresh = %v, want 1h", refresh)
	}
	lazy := map[string]bool{}
	for _, end := range options.Endpoints {
		lazy[end.Tag] = end.Lazy
	}
	for _, out := range options.Outbounds {
		if out.Lazy {
			lazy[out.Tag] = true
		}
	}
	want := map[string]bool{"a": true, "b": true, "wg": true, "ovpn": true, "warp": true, "wg-server": false}
	for tag, wantLazy := range want {
		if got, found := lazy[tag]; (found || wantLazy) && got != wantLazy {
			t.Errorf("%s lazy = %v, want %v", tag, got, wantLazy)
		}
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
}

// The extra security and unblocker hops are never lazy, also when the candidates name them: a WARP
// hop at rest, or closed when idle, has its registration cut and everything through it fails.
func TestKeepTopNeverMakesChainHopsLazy(t *testing.T) {
	for _, settings := range []string{
		`{"chain-status":"extra_security","extra-security":{"mode":"warp_auto"},"keep-top":1}`,
		`{"chain-status":"unblocker","unblocker":{"mode":"warp_masque"},"keep-top":1}`,
		`{"chain-status":"unblocker","unblocker":{"mode":"selectable"},"keep-top":1}`,
	} {
		ctx := libbox.BaseContext(nil)
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopEndpointsProfile})
		if err != nil {
			t.Fatal(err)
		}
		opts := chainTestOptions(t, settings)
		options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
		if err != nil {
			t.Fatal(err)
		}
		candidates := LazyProxyTags(input)
		var hops []string
		for _, end := range options.Endpoints {
			if isChainHop(end.Tag) {
				hops = append(hops, end.Tag)
			}
		}
		for _, out := range options.Outbounds {
			if isChainHop(out.Tag) {
				hops = append(hops, out.Tag)
			}
		}
		if len(hops) == 0 {
			t.Fatalf("%s: no chain hop in the config", settings)
		}
		if tags := LazyProxyTags(options); slices.ContainsFunc(tags, isChainHop) {
			t.Errorf("%s: LazyProxyTags of the built config has a hop: %v", settings, tags)
		}
		if managed := ApplyKeepTop(options, opts, append(candidates, hops...), nil); managed != len(candidates) {
			t.Errorf("%s: managed %d, want %d", settings, managed, len(candidates))
		}
		for _, end := range options.Endpoints {
			if isChainHop(end.Tag) && end.Lazy {
				t.Errorf("%s: hop %q is lazy", settings, end.Tag)
			}
		}
		for _, out := range options.Outbounds {
			if isChainHop(out.Tag) && out.Lazy {
				t.Errorf("%s: hop %q is lazy", settings, out.Tag)
			}
		}
		if err := libbox.CheckConfigOptions(options); err != nil {
			t.Fatalf("%s: sing-box rejected the config: %v", settings, err)
		}
	}
}

// A profile with no more proxies than keep top keeps has none to rest: nothing in it is lazy, so
// nothing sleeps. With one more than the count, all of them are lazy again.
func TestKeepTopOffWhenTheProfileHasNoMoreProxiesThanItKeeps(t *testing.T) {
	for _, tc := range []struct {
		keepTop, managed int
	}{{5, 0}, {6, 0}, {100, 0}, {4, 5}} {
		ctx := libbox.BaseContext(nil)
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopEndpointsProfile})
		if err != nil {
			t.Fatal(err)
		}
		candidates := LazyProxyTags(input) // 5
		opts := chainTestOptions(t, fmt.Sprintf(`{"chain-status":"off","keep-top":%d}`, tc.keepTop))
		options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
		if err != nil {
			t.Fatal(err)
		}
		if managed := ApplyKeepTop(options, opts, candidates, nil); managed != tc.managed {
			t.Errorf("keep-top %d: managed %d, want %d", tc.keepTop, managed, tc.managed)
		}
		lazy := 0
		for _, end := range options.Endpoints {
			if end.Lazy {
				lazy++
			}
		}
		for _, out := range options.Outbounds {
			if out.Lazy {
				lazy++
			}
		}
		if lazy != tc.managed {
			t.Errorf("keep-top %d: %d lazy, want %d", tc.keepTop, lazy, tc.managed)
		}
		if wantKeepTop := tc.managed > 0; (options.Experimental.Monitoring.KeepTop != nil) != wantKeepTop {
			t.Errorf("keep-top %d: monitoring keep_top set = %v, want %v", tc.keepTop, !wantKeepTop, wantKeepTop)
		}
	}
}

// A Juicity outbound is managed by keep top like TUIC: its start is a QUIC handshake, nothing
// searches first.
func TestKeepTopManagesJuicity(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	input, err := ReadSingOptions(ctx, &ReadOptions{Content: `{"outbounds":[
		{"type":"juicity","tag":"j","server":"127.0.0.1","server_port":443,"uuid":"2bd2d1f1-5fd5-4dfa-9b0a-5a1b3f6f4f5e","password":"p","tls":{"server_name":"example.com"}},
		{"type":"tuic","tag":"t","server":"127.0.0.1","server_port":443,"uuid":"2bd2d1f1-5fd5-4dfa-9b0a-5a1b3f6f4f5e","password":"p","tls":{"enabled":true,"server_name":"example.com"}}
	]}`})
	if err != nil {
		t.Fatal(err)
	}
	if candidates, want := LazyProxyTags(input), []string{"j", "t"}; !slices.Equal(candidates, want) {
		t.Fatalf("candidates = %v, want %v", candidates, want)
	}
}

const keepKindsProfile = `{"outbounds":[
	{"type":"vless","tag":"vless-tcp","server":"127.0.0.1","server_port":1081,"uuid":"11111111-1111-1111-1111-111111111111"},
	{"type":"vless","tag":"vless-xhttp","server":"127.0.0.1","server_port":1082,"uuid":"11111111-1111-1111-1111-111111111111","transport":{"type":"xhttp","path":"/"}},
	{"type":"vless","tag":"vless-grpc","server":"127.0.0.1","server_port":1083,"uuid":"11111111-1111-1111-1111-111111111111","transport":{"type":"grpc","service_name":"x"}},
	{"type":"trojan","tag":"trojan-ws","server":"127.0.0.1","server_port":1084,"password":"x","transport":{"type":"ws","path":"/ws"},"detour":"via"},
	{"type":"socks","tag":"via","server":"127.0.0.1","server_port":1085},
	{"type":"hysteria2","tag":"hy2","server":"127.0.0.1","server_port":1086,"password":"x","tls":{"enabled":true}},
	{"type":"direct","tag":"direct"}
],"endpoints":[{"type":"warp","tag":"warp"}]}`

// keep-top-protocols and keep-top-transports run only the proxies of those kinds, both of them
// when both are set; a proxy that has no transport to choose is of none, and stays only when its
// protocol is chosen; and when no proxy is of them, they all run, not none.
func TestKindProxies(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	kinds := func(settings string) []string {
		t.Helper()
		var hopt HiddifyOptions
		if err := json.Unmarshal([]byte(settings), &hopt); err != nil {
			t.Fatal(err)
		}
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepKindsProfile})
		if err != nil {
			t.Fatal(err)
		}
		keep := KindProxies(input, &hopt)
		if keep == nil {
			return nil
		}
		tags := make([]string, 0, len(keep))
		for tag := range keep {
			tags = append(tags, tag)
		}
		slices.Sort(tags)
		return tags
	}
	for settings, want := range map[string][]string{
		`{}`:                               nil,
		`{"keep-top-protocols":["vless"]}`: {"vless-grpc", "vless-tcp", "vless-xhttp"},
		`{"keep-top-protocols":["Hysteria2","warp"]}`:                                   {"hy2", "warp"},
		`{"keep-top-transports":["tcp"]}`:                                               {"vless-tcp"},
		`{"keep-top-transports":["XHTTP","gRPC"]}`:                                      {"vless-grpc", "vless-xhttp"},
		`{"keep-top-transports":["ws"]}`:                                                {"trojan-ws"},
		`{"keep-top-protocols":["vless"],"keep-top-transports":["ws"]}`:                 nil, // none: all run
		`{"keep-top-protocols":["vless","trojan"],"keep-top-transports":["ws","grpc"]}`: {"trojan-ws", "vless-grpc"},
		`{"keep-top-protocols":["vless","hysteria2"],"keep-top-transports":["grpc"]}`:   {"hy2", "vless-grpc"},
		`{"keep-top-protocols":["vless","Hysteria2"],"keep-top-transports":["ws"]}`:     {"hy2"},
		`{"keep-top-protocols":["warp"],"keep-top-security":["reality"]}`:               {"warp"},
		`{"keep-top-protocols":["tuic"]}`:                                               nil,
		`{"keep-top-protocols":[" ",""]}`:                                               nil,
	} {
		if got := kinds(settings); !slices.Equal(got, want) {
			t.Errorf("%s: kept %v, want %v", settings, got, want)
		}
	}
	// a kept proxy's detour stays, of whatever kind
	var hopt HiddifyOptions
	_ = json.Unmarshal([]byte(`{"keep-top-transports":["ws"]}`), &hopt)
	input, _ := ReadSingOptions(ctx, &ReadOptions{Content: keepKindsProfile})
	KeepOnlyProxies(ctx, input, KindProxies(input, &hopt))
	if tags := UserProxyTags(input); !slices.Equal(tags, []string{"trojan-ws", "via"}) {
		t.Fatalf("left %v", tags)
	}
}

// keep-top-first-found reaches sing-box's keep_top.first_found, and is off unless set.
func TestKeepTopFirstFoundReachesTheConfig(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	for settings, want := range map[string]bool{
		`{"chain-status":"off","keep-top":1,"keep-top-first-found":true}`: true,
		`{"chain-status":"off","keep-top":1}`:                             false,
	} {
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopEndpointsProfile})
		if err != nil {
			t.Fatal(err)
		}
		opts := chainTestOptions(t, settings)
		options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
		if err != nil {
			t.Fatal(err)
		}
		if ApplyKeepTop(options, opts, LazyProxyTags(input), nil) == 0 {
			t.Fatalf("%s: keep top is off", settings)
		}
		if got := options.Experimental.Monitoring.KeepTop.FirstFound; got != want {
			t.Errorf("%s: first_found = %v, want %v", settings, got, want)
		}
	}
}

// keep-top-max limits the working ones: the first so many that answer end the pick. In a profile with no
// more proxies than that, only the ones that do not answer rest (hiddify-app #3169).
func TestKeepTopMaxOfTheWorkingOnes(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	type result struct {
		count, firstFoundCount int
		answering, firstFound  bool
	}
	for _, c := range []struct {
		total    int
		settings string
		want     result
	}{
		{20, `"keep-top":-2,"keep-top-max":8`, result{8, 8, false, true}},
		{8, `"keep-top":-2,"keep-top-max":8`, result{0, 0, true, false}},
		{20, `"keep-top":-2`, result{0, 0, true, false}},
		{20, `"keep-top":-2,"keep-top-max":1`, result{3, 3, false, true}}, // another to fail over to
		{20, `"keep-top":-2,"keep-top-max":1,"default-proxy":"first"`, result{1, 1, false, true}},
		{20, `"keep-top":5,"keep-top-max":8`, result{5, 20, false, false}}, // not of a count
	} {
		var outbounds []string
		for i := range c.total {
			outbounds = append(outbounds, fmt.Sprintf(`{"type":"socks","tag":"p%d","server":"127.0.0.1","server_port":%d}`, i, 1081+i))
		}
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: `{"outbounds":[` + strings.Join(outbounds, ",") + `]}`})
		if err != nil {
			t.Fatal(err)
		}
		opts := chainTestOptions(t, `{"chain-status":"off",`+c.settings+`}`)
		options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
		if err != nil {
			t.Fatal(err)
		}
		if managed := ApplyKeepTop(options, opts, LazyProxyTags(input), nil); managed != c.total {
			t.Fatalf("%s of %d: keep top manages %d", c.settings, c.total, managed)
		}
		keepTop := options.Experimental.Monitoring.KeepTop
		if got := (result{keepTop.Count, keepTop.FirstFoundCount, keepTop.Answering, keepTop.FirstFound}); got != c.want {
			t.Errorf("%s of %d: %+v, want %+v", c.settings, c.total, got, c.want)
		}
	}
}

const keepSecurityProfile = `{"outbounds":[
	{"type":"vless","tag":"reality","server":"127.0.0.1","server_port":1081,"uuid":"11111111-1111-1111-1111-111111111111","tls":{"enabled":true,"server_name":"a.com","reality":{"enabled":true,"public_key":"jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0","short_id":"0123"}}},
	{"type":"vless","tag":"tls","server":"127.0.0.1","server_port":1082,"uuid":"11111111-1111-1111-1111-111111111111","tls":{"enabled":true,"server_name":"a.com"}},
	{"type":"trojan","tag":"plain","server":"127.0.0.1","server_port":1083,"password":"x"},
	{"type":"hysteria2","tag":"hy2","server":"127.0.0.1","server_port":1086,"password":"x","tls":{"enabled":true}}
]}`

// keep-top-security runs only the proxies of that security; one with none of its own to choose
// (Hysteria2) is of none, and stays only when its protocol is chosen; with the protocols, both must match.
func TestKindProxiesBySecurity(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	for settings, want := range map[string][]string{
		`{"keep-top-security":["reality"]}`:                                            {"reality"},
		`{"keep-top-security":["TLS"]}`:                                                {"tls"},
		`{"keep-top-security":["reality","none"]}`:                                     {"plain", "reality"},
		`{"keep-top-security":["reality"],"keep-top-protocols":["trojan"]}`:            nil, // none: all run
		`{"keep-top-security":["reality","none"],"keep-top-protocols":["vless"]}`:      {"reality"},
		`{"keep-top-security":["reality"],"keep-top-protocols":["vless","hysteria2"]}`: {"hy2", "reality"},
	} {
		var hopt HiddifyOptions
		if err := json.Unmarshal([]byte(settings), &hopt); err != nil {
			t.Fatal(err)
		}
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepSecurityProfile})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for tag := range KindProxies(input, &hopt) {
			got = append(got, tag)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: kept %v, want %v", settings, got, want)
		}
	}
}

// keep-top-ports runs only the proxies whose server is on those ports; one with no single port (port
// hopping, WARP) is on none, and stays only when its protocol is chosen.
func TestKindProxiesByPort(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	const profile = `{"outbounds":[
	{"type":"vless","tag":"a443","server":"127.0.0.1","server_port":443,"uuid":"5f1f3a5e-0a3e-4a57-8f2e-0d6b1c1f0a01"},
	{"type":"trojan","tag":"b8443","server":"127.0.0.1","server_port":8443,"password":"x"},
	{"type":"hysteria2","tag":"hy443","server":"127.0.0.1","server_port":443,"password":"x","tls":{"enabled":true}},
	{"type":"hysteria2","tag":"hop","server":"127.0.0.1","server_port":443,"server_ports":["2000:3000"],"password":"x","tls":{"enabled":true}}
],"endpoints":[
	{"type":"warp","tag":"warp"},
	{"type":"wireguard","tag":"wg","address":["10.0.0.2/32"],"private_key":"YNXtAzepDqRv9H52osJVDQnznT5AM11eCC3ESpwSt04=",
	 "peers":[{"address":"127.0.0.1","port":51820,"public_key":"Z1XXLsKYkYxuiYjJIkRvtIKFepCYHTgON+GwPq7SOV4=","allowed_ips":["0.0.0.0/0"]}]}
]}`
	for settings, want := range map[string][]string{
		`{"keep-top-ports":[443]}`:                                    {"a443", "hy443"},
		`{"keep-top-ports":[8443,51820]}`:                             {"b8443", "wg"},
		`{"keep-top-ports":[443],"keep-top-protocols":["hysteria2"]}`: {"hop", "hy443"},
		`{"keep-top-ports":[8443],"keep-top-protocols":["warp"]}`:     {"warp"},
		`{"keep-top-ports":[443],"keep-top-security":["none"]}`:       {"a443"},
		`{"keep-top-ports":[80]}`:                                     nil, // none: all run
	} {
		var hopt HiddifyOptions
		if err := json.Unmarshal([]byte(settings), &hopt); err != nil {
			t.Fatal(err)
		}
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: profile})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for tag := range KindProxies(input, &hopt) {
			got = append(got, tag)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: kept %v, want %v", settings, got, want)
		}
	}
	filter := ChainProfileFilter{KeepTopPorts: []int{443}}
	if over := filter.over(&HiddifyOptions{KeepTopPorts: []int{80}}); !slices.Equal(over.KeepTopPorts, []int{443}) {
		t.Errorf("the hop runs the ports of the main profile: %v", over.KeepTopPorts)
	}
}

// keep-top-max-ping reaches sing-box's keep_top.max_delay, and turns keep top on by itself: with
// keep-top all (-1) it keeps every proxy fast enough, and with a count no larger than the profile
// it still rests the slow ones.
func TestKeepTopMaxPingReachesTheConfig(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	for settings, want := range map[string]time.Duration{
		`{"chain-status":"off","keep-top":-1,"keep-top-max-ping":300}`:  300 * time.Millisecond,
		`{"chain-status":"off","keep-top":50,"keep-top-max-ping":1000}`: time.Second,
		`{"chain-status":"off","keep-top":-1}`:                          -1, // off
	} {
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopEndpointsProfile})
		if err != nil {
			t.Fatal(err)
		}
		opts := chainTestOptions(t, settings)
		options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
		if err != nil {
			t.Fatal(err)
		}
		managed := ApplyKeepTop(options, opts, LazyProxyTags(input), nil)
		if want < 0 {
			if managed != 0 {
				t.Errorf("%s: keep top is on", settings)
			}
			continue
		}
		if managed == 0 {
			t.Fatalf("%s: keep top is off", settings)
		}
		if got := time.Duration(options.Experimental.Monitoring.KeepTop.MaxDelay); got != want {
			t.Errorf("%s: max_delay = %v, want %v", settings, got, want)
		}
	}
}

// keep-top-same-country reaches sing-box's keep_top.same_country, and turns keep top on by itself,
// also with every proxy kept and with a count no larger than the profile (hiddify-app #3092).
func TestKeepTopSameCountryReachesTheConfig(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	for settings, on := range map[string]bool{
		`{"chain-status":"off","keep-top":-1,"keep-top-same-country":true}`: true,
		`{"chain-status":"off","keep-top":50,"keep-top-same-country":true}`: true,
		`{"chain-status":"off","keep-top":-1}`:                              false,
		`{"chain-status":"off","keep-top":50}`:                              false,
	} {
		input, err := ReadSingOptions(ctx, &ReadOptions{Content: keepTopEndpointsProfile})
		if err != nil {
			t.Fatal(err)
		}
		opts := chainTestOptions(t, settings)
		options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input})
		if err != nil {
			t.Fatal(err)
		}
		managed := ApplyKeepTop(options, opts, LazyProxyTags(input), nil)
		if (managed > 0) != on {
			t.Fatalf("%s: keep top manages %d", settings, managed)
		}
		if on && !options.Experimental.Monitoring.KeepTop.SameCountry {
			t.Errorf("%s: same_country is not set", settings)
		}
	}
}

// A proxy the filter leaves out but a kept one goes through runs, and is in no group: the automatic
// groups picked it as if the user had asked for it (hiddify-app #3125). Keep top neither chooses it
// nor counts it.
func TestHelperProxiesAreInNoGroup(t *testing.T) {
	ctx := libbox.BaseContext(nil)
	const profile = `{"outbounds":[
		{"type":"psiphon","tag":"psiphon"},
		{"type":"socks","tag":"socks","server":"127.0.0.1","server_port":1081},
		{"type":"trojan","tag":"t1","server":"127.0.0.1","server_port":1082,"password":"x","detour":"psiphon"},
		{"type":"trojan","tag":"t2","server":"127.0.0.1","server_port":1083,"password":"x","detour":"socks"},
		{"type":"trojan","tag":"t3","server":"127.0.0.1","server_port":1084,"password":"x"}
	]}`
	input, err := ReadSingOptions(ctx, &ReadOptions{Content: profile})
	if err != nil {
		t.Fatal(err)
	}
	opts := chainTestOptions(t, `{"chain-status":"off","keep-top":-1,"keep-top-max-ping":900,"keep-top-protocols":["trojan"]}`)
	keep := KindProxies(input, opts)
	KeepOnlyProxies(ctx, input, keep)
	helpers := HelperProxies(input, keep)
	if len(helpers) != 2 || !helpers["psiphon"] || !helpers["socks"] {
		t.Fatalf("helpers = %v", helpers)
	}
	if left := WithoutHelpers(map[string]bool{"socks": true}, helpers); left != nil {
		t.Fatalf("a helper alone fits a later filter: %v", left)
	}
	candidates := LazyProxyTags(input)
	options, err := BuildConfig(ctx, opts, &ReadOptions{Options: input, Helpers: helpers})
	if err != nil {
		t.Fatal(err)
	}
	if managed := ApplyKeepTop(options, opts, candidates, helpers); managed != 3 {
		t.Fatalf("keep top manages %d, want the 3 trojans", managed)
	}
	if got := options.Experimental.Monitoring.KeepTop.Helpers; !slices.Equal(got, []string{"socks"}) {
		t.Fatalf("keep_top.helpers = %v, want the lazy one", got)
	}
	lazy, groups := map[string]bool{}, 0
	for _, out := range options.Outbounds {
		lazy[out.Tag] = out.Lazy
		if members := groupMembers(out); len(members) > 0 {
			groups++
			if slices.Contains(members, "psiphon") || slices.Contains(members, "socks") {
				t.Errorf("%s has a helper: %v", out.Tag, members)
			}
			if !slices.Contains(members, "t1") || !slices.Contains(members, "t3") {
				t.Errorf("%s = %v", out.Tag, members)
			}
		}
	}
	if groups != 3 {
		t.Errorf("%d groups, want select, lowest and balance", groups)
	}
	if isLazy, runs := lazy["psiphon"]; !runs || isLazy {
		t.Error("psiphon has to run the whole time for t1")
	}
	if !lazy["socks"] || !lazy["t2"] {
		t.Errorf("lazy = %v", lazy)
	}
}
