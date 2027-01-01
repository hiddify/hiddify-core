package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/hiddify/finalmask"
	"github.com/sagernet/sing-box/option"
)

type outboundMap map[string]interface{}

func patchOutboundMux(base option.Outbound, configOpt HiddifyOptions, obj outboundMap) outboundMap {
	if configOpt.Mux.Enable {
		multiplex := option.OutboundMultiplexOptions{
			Enabled:    true,
			Padding:    configOpt.Mux.Padding,
			MaxStreams: configOpt.Mux.MaxStreams,
			Protocol:   configOpt.Mux.Protocol,
		}
		obj["multiplex"] = multiplex
		// } else {
		// 	delete(obj, "multiplex")
	}
	return obj
}

func patchOutboundTLSTricks(base option.Outbound, configOpt HiddifyOptions) option.Outbound {
	if base.Type == C.TypeSelector || base.Type == C.TypeURLTest || base.Type == C.TypeBlock {
		return base
	}
	if isOutboundReality(base) {
		return base
	}

	var tls *option.OutboundTLSOptions
	if tlsopt, ok := base.Options.(option.OutboundTLSOptionsWrapper); ok {
		tls = tlsopt.TakeOutboundTLSOptions()
	}

	// H: migrate legacy tls.tls_fragment object onto the dialer (issue #2399)
	if tls != nil && tls.TLSFragment != nil && tls.TLSFragment.Enabled {
		if opts, ok := base.Options.(option.DialerOptionsWrapper); ok {
			dialer := opts.TakeDialerOptions()
			if !dialer.TLSFragment.Enabled {
				dialer.TCPFastOpen = false
				dialer.TLSFragment = *tls.TLSFragment
				opts.ReplaceDialerOptions(dialer)
			}
		}
		tls.TLSFragment = nil
		if tlsopt, ok := base.Options.(option.OutboundTLSOptionsWrapper); ok {
			tlsopt.ReplaceOutboundTLSOptions(tls)
		}
	}

	// Outbound options are pointers, from the parser's registry and from ray2sing alike. Matching
	// the value types never found a transport, so the fragment and mixed-case SNI settings were
	// skipped for every VLESS, VMess and Trojan outbound.
	var transport *option.V2RayTransportOptions
	switch opts := base.Options.(type) {
	case *option.VLESSOutboundOptions:
		transport = opts.Transport
	case *option.TrojanOutboundOptions:
		transport = opts.Transport
	case *option.VMessOutboundOptions:
		transport = opts.Transport
	}

	if base.Type == C.TypeDirect {
		return patchOutboundFragment(base, configOpt)
	}

	if tls == nil || !tls.Enabled {
		return base
	}

	if transport == nil || transport.Type == "" || transport.Type == C.V2RayTransportTypeRaw {
		// TLS right on the TCP connection. The other types here (Hysteria, TUIC, ...) are QUIC or make
		// their own handshake, and REALITY is left as it is, whatever the protocol.
		if !tlsEngineProtocols[base.Type] || (tls.Reality != nil && tls.Reality.Enabled) {
			return base
		}
	} else {
		switch transport.Type {
		case C.V2RayTransportTypeWebsocket, C.V2RayTransportTypeGRPC, C.V2RayTransportTypeHTTPUpgrade, C.V2RayTransportTypeXHTTP, C.V2RayTransportTypeHTTP:
			// fragment applies to TLS ClientHello on these transports
		default:
			return base
		}
	}

	base = patchOutboundFragment(base, configOpt)

	if tls.TLSTricks == nil {
		tls.TLSTricks = &option.TLSTricksOptions{}
	}
	tls.TLSTricks.MixedCaseSNI = tls.TLSTricks.MixedCaseSNI || configOpt.TLSTricks.MixedSNICase

	if false && configOpt.TLSTricks.EnablePadding {
		tls.TLSTricks.PaddingMode = "random"
		tls.TLSTricks.PaddingSize = configOpt.TLSTricks.PaddingSize
		tls.UTLS = &option.OutboundUTLSOptions{
			Enabled:     true,
			Fingerprint: "custom",
		}
		// fmt.Printf("--------------------%+v----%+v", tlsTricks.PaddingSize, configOpt)

	}

	// if tlsTricks.MixedCaseSNI || tlsTricks.PaddingMode != "" {
	// 	// } else {
	// 	// 	tls["tls_tricks"] = nil
	// }
	// fmt.Printf("-------%+v------------- ", tlsTricks)

	return base
}

func patchOutboundFragment(base option.Outbound, configOpt HiddifyOptions) option.Outbound {
	if configOpt.TLSTricks.EnableFragment {
		if opts, ok := base.Options.(option.DialerOptionsWrapper); ok {
			dialer := opts.TakeDialerOptions()
			if finalmask.HasDecoy222(dialer.FinalMask) || finalmask.HasGhost(dialer.FinalMask) {
				return base // the link hides the name in its ClientHello, which needs it in one piece
			}
			if finalmask.HasSNIFragment(dialer.FinalMask) {
				return base // the link cuts its ClientHello itself, and must get it uncut
			}
			dialer.TCPFastOpen = false
			if !dialer.TLSFragment.Enabled {
				dialer.TLSFragment = configOpt.TLSTricks.TLSFragment()
			}
			opts.ReplaceDialerOptions(dialer)
		}
	}

	return base
}

// TLSFragment is the user's fragment settings as sing-box takes them, enabled.
func (t TLSTricks) TLSFragment() option.TLSFragmentOptions {
	fragment := option.TLSFragmentOptions{Enabled: true, Size: t.FragmentSize, Sleep: t.FragmentSleep}
	if strings.EqualFold(strings.TrimSpace(t.FragmentPackets), "sni") {
		fragment.Method = "sni"
		// sing-box refuses a negative one, and the whole outbound with it; 0 is its default
		fragment.MaxDelay = int32(min(max(t.FragmentMaxDelay, 0), math.MaxInt32))
		return fragment
	}
	if packets := fragmentPacketRange(t.FragmentPackets); packets != "" {
		fragment.Method, fragment.Range = "range", packets
	}
	return fragment
}

// fragmentPacketRange is packets as a range of sing-box's "range" method ("1-3"), and "" for its
// default, the ClientHello alone. "tlshello" is that default, and so is a value that is no range of
// packets counted from 1: it comes from an imported settings file or a profile's override, and
// sing-box refuses the whole outbound with it.
func fragmentPacketRange(packets string) string {
	first, last, isRange := strings.Cut(strings.TrimSpace(packets), "-")
	if !isRange {
		last = first
	}
	from, err := strconv.ParseUint(strings.TrimSpace(first), 10, 31)
	if err != nil || from == 0 {
		return ""
	}
	to, err := strconv.ParseUint(strings.TrimSpace(last), 10, 31)
	if err != nil || to < from {
		return ""
	}
	return fmt.Sprintf("%d-%d", from, to)
}

func isOutboundReality(base option.Outbound) bool {
	// this function checks reality status ONLY FOR VLESS.
	// Some other protocols can also use reality, but it's discouraged as stated in the reality document
	if base.Type != C.TypeVLESS {
		return false
	}
	var tls *option.OutboundTLSOptions
	if tlsopt, ok := base.Options.(option.OutboundTLSOptionsWrapper); ok {
		tls = tlsopt.TakeOutboundTLSOptions()
	}

	if tls == nil || !tls.Enabled {
		return false
	}
	if tls.Reality == nil {
		return false
	}

	return tls.Reality.Enabled
}

func patchEndpoint(base *option.Endpoint, configOpt HiddifyOptions, staticIPs *map[string][]string) (*option.Endpoint, error) {
	formatErr := func(err error) error {
		return fmt.Errorf("error patching outbound[%s][%s]: %w", base.Tag, base.Type, err)
	}
	err := patchWarp(base, &configOpt, true, *staticIPs)
	if err != nil {
		return nil, formatErr(err)
	}
	return base, nil
}
func patchOutbound(base option.Outbound, configOpt HiddifyOptions, staticIPs *map[string][]string) (*option.Outbound, error) {

	if bond, ok := base.Options.(*option.BondOutboundOptions); ok {
		for i := range bond.Outbounds {
			leg, err := patchOutbound(bond.Outbounds[i].Outbound, configOpt, staticIPs)
			if err != nil {
				return nil, err
			}
			bond.Outbounds[i].Outbound = *leg
		}
		return &base, nil
	}
	base = patchOutboundTLSTricks(base, configOpt)
	patchOutboundDiscoveryCountry(base, configOpt)

	// switch base.Type {
	// case C.TypeVMess, C.TypeVLESS, C.TypeTrojan, C.TypeShadowsocks:
	// 	obj = patchOutboundMux(base, configOpt, obj)
	// }
	// base = patchOutboundXray(base, configOpt, *staticIPs)

	return &base, nil
}

// patchOutboundDiscoveryCountry gives a DNS tunnel outbound (dnstt, masterdns, soar) without a
// discovery country the app's region, so its "auto" resolvers start with the bundled resolvers
// of the user's country. A soar outbound without smart_pool gets one, enabled as by default.
func patchOutboundDiscoveryCountry(base option.Outbound, configOpt HiddifyOptions) {
	if configOpt.Region == "" || configOpt.Region == "other" {
		return
	}
	var pool **option.SmartPoolOptions
	enabled := false
	switch opts := base.Options.(type) {
	case *option.SoarOptions:
		pool, enabled = &opts.SmartPool, true
	case *option.MasterDNSOptions:
		pool = &opts.SmartPool
	case *option.DnsttOptions:
		pool = &opts.SmartPool
	default:
		return
	}
	if *pool == nil {
		*pool = &option.SmartPoolOptions{Enabled: enabled}
	}
	if (*pool).Discovery == nil {
		(*pool).Discovery = &option.ResolverDiscoveryOptions{}
	}
	if (*pool).Discovery.Country == "" {
		(*pool).Discovery.Country = configOpt.Region
	}
}

// func patchOutboundXray(base option.Outbound, configOpt HiddifyOptions, staticIpsDns map[string][]string) outboundMap {
// 	if base.Type == C.TypeXray {
// 		if opts, ok := base.Options.(option.XrayOutboundOptions); ok {
// 			if opts.DeprecatedXrayOutboundJson != nil {
// 				opts.XConfig = opts.DeprecatedXrayOutboundJson
// 				opts.DeprecatedXrayOutboundJson = nil
// 			}
// 			if xconfig := *(opts.XConfig); xconfig != nil {
// 				if _, exists := xconfig["outbounds"]; !exists {
// 					xconfig = map[string]any{"outbounds": []any{xconfig}}
// 					opts.XConfig = &xconfig
// 				}

// 				xconfig = map[string]any{"outbounds": []any{xconfig}}
// 			}
// 		}

// 		// Ensure "outbounds" key exists within "xconfig"

// 		if configOpt.TLSTricks.EnableFragment {
// 			// TODO
// 			// if obj["xray_fragment"] == nil || obj["xray_fragment"].(map[string]any)["packets"] == "" {
// 			// 	obj["xray_fragment"] = map[string]any{
// 			// 		"packets":  "tlshello",
// 			// 		"length":   configOpt.TLSTricks.FragmentSize,
// 			// 		"interval": configOpt.TLSTricks.FragmentSleep,
// 			// 	}
// 			// }
// 		}

// 		dnsConfig, ok := xconfig["dns"].(map[string]any)
// 		if !ok {
// 			dnsConfig = map[string]any{}
// 		}
// 		if dnsConfig["tag"] == nil {
// 			dnsConfig["tag"] = "hiddify-dns-out"
// 		}
// 		// Ensure "servers" key exists and is a slice
// 		servers, ok := dnsConfig["servers"].([]any)
// 		if !ok {
// 			servers = []any{}
// 		}

// 		// Ensure "hosts" key exists and is a slice
// 		// hosts, ok := dnsConfig["hosts"].(map[string]any)
// 		// if !ok {
// 		// 	hosts = map[string]any{}
// 		// }
// 		// // for host, ip := range staticIpsDns {
// 		// // hosts[host] = ip
// 		// // }
// 		// dnsConfig["hosts"] = hosts

// 		// // Ensure "servers" key exists and is a slice
// 		// hosts, ok := dnsConfig["hosts"].([]any)
// 		// if !ok {
// 		// 	hosts = []any{}
// 		// }
// 		// for _, host := range base.DNSOptions. {
// 		// 	hosts = append(hosts, host)
// 		// }
// 		addDnsServer := func(dnsAdd string) []any {
// 			if dnsAdd == "local" {
// 				dnsAdd = "localhost"
// 			} else {
// 				dnsAdd = strings.Replace(dnsAdd, "udp://", "", 1)
// 				dnsAdd = strings.Replace(dnsAdd, "://", "+local://", 1)
// 			}
// 			for _, server := range servers {
// 				if server == dnsAdd {
// 					return servers
// 				}
// 			}
// 			return append(servers, dnsAdd)
// 		}
// 		// Append remote DNS address
// 		servers = addDnsServer(configOpt.DNSOptions.RemoteDnsAddress)
// 		servers = addDnsServer(configOpt.DNSOptions.DirectDnsAddress)
// 		servers = addDnsServer("1.1.1.1")

// 		// if outbounds, ok := xconfig["outbounds"].([]any); ok {
// 		// 	hasDns := false
// 		// 	for _, out := range outbounds {
// 		// 		if outbound, ok := out.(map[string]any); ok {
// 		// 			if outbound["tag"] == dnsConfig["tag"] {
// 		// 				hasDns = true
// 		// 			}
// 		// 		}
// 		// 	}
// 		// 	if !hasDns {
// 		// 		outbounds = append(outbounds, map[string]any{
// 		// 			"tag":      dnsConfig["tag"],
// 		// 			"protocol": "dns",
// 		// 		})
// 		// 	}
// 		// 	xconfig["outbounds"] = outbounds
// 		// }

// 		// Ensure "routing" is a map
// 		// routing, ok := xconfig["routing"].(map[string]any)
// 		// if !ok {
// 		// 	routing = map[string]any{}
// 		// }

// 		// // Ensure "rules" is a slice of maps
// 		// rules, ok := routing["rules"].([]map[string]any)
// 		// if !ok {
// 		// 	rules = []map[string]any{}
// 		// }

// 		// // Append the DNS rule
// 		// // rules = append([]map[string]any{{
// 		// // 	"type":        "field",
// 		// // 	"port":        53,
// 		// // 	"outboundTag": dnsConfig["tag"],
// 		// // }}, rules...)

// 		// routing["rules"] = rules
// 		// xconfig["routing"] = routing
// 		// Update "servers" key in "dns"
// 		dnsConfig["servers"] = servers
// 		dnsConfig["disableFallback"] = false
// 		xconfig["dns"] = dnsConfig
// 		obj["xconfig"] = xconfig
// 		obj["xdebug"] = configOpt.LogLevel == "debug" || configOpt.LogLevel == "trace"
// 	}

// 	return obj
// }

// func (o outboundMap) transportType() string {
// 	if transport, ok := o["transport"].(map[string]interface{}); ok {
// 		if transportType, ok := transport["type"].(string); ok {
// 			return transportType
// 		}
// 	}
// 	return ""
// }
