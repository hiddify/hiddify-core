package config

import (
	"slices"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// Go's own TLS ClientHello is easy to tell from a browser's, so a TLS client that names neither a fingerprint
// (utls) nor an engine gets one of these, as Xray uses Chrome's fingerprint when none is set:
//   - the system's TLS (engine "apple" on macOS and iOS, "windows" on Windows 10 1809 or later), whose
//     ClientHello is the system's own, when the config uses nothing the system TLS lacks: disable_sni,
//     cipher_suites, curve_preferences, a client certificate, ECH, TLS fragment or record fragment, spoof, kTLS,
//     TLS tricks, or the dialer's TLS fragment or finalmask, which all shape the ClientHello themselves;
//   - otherwise uTLS with Chrome's fingerprint.
//
// Apple's TLS runs on the socket itself, so an outbound that dials through a detour (a chain hop, the proxies
// the extra security hop takes from another profile) gets uTLS there: with the system's TLS every dial failed
// with "apple TLS: requires fd-backed TCP connection" (hiddify-app #2978).
//
// VLESS with a Vision flow always gets uTLS: Vision reads the TLS records out of Go's or uTLS's connection
// (sing-vmess/vless/vision.go, tlsRegistry), and the system's TLS connection has none to read, so every dial
// failed with "vision: not a valid supported TLS connection".
//
// Only TLS over a TCP stream is changed (VLESS, VMess, Trojan, AnyTLS, HTTP): QUIC (HTTP/3, the quic transport,
// Hysteria, TUIC) needs Go's TLS. "fingerprint": "unsafe" keeps Go's TLS, as in Xray, and REALITY has its own.

var tlsEngineProtocols = map[string]bool{
	C.TypeVLESS: true, C.TypeVMess: true, C.TypeTrojan: true, C.TypeAnyTLS: true, C.TypeHTTP: true,
}

// chooseTLSEngines applies the rules above to the outbounds, with the engine this system has ("" for none).
func chooseTLSEngines(outbounds []option.Outbound, systemEngine string) {
	for _, outbound := range outbounds {
		if !tlsEngineProtocols[outbound.Type] {
			continue
		}
		wrapper, hasTLS := outbound.Options.(option.OutboundTLSOptionsWrapper)
		if !hasTLS {
			continue
		}
		var dialer option.DialerOptions
		if dialerWrapper, hasDialer := outbound.Options.(option.DialerOptionsWrapper); hasDialer {
			dialer = dialerWrapper.TakeDialerOptions()
		}
		transport := outboundTransport(outbound)
		if transport != nil && transport.Type == C.V2RayTransportTypeQUIC {
			continue
		}
		mainEngine := systemEngine
		if vlessVision(outbound) {
			mainEngine = ""
		}
		chooseTLSEngine(outbound.Type, wrapper.TakeOutboundTLSOptions(), dialer, mainEngine)
		if outbound.Type == C.TypeAnyTLS {
			offerAnyTLSALPN(wrapper.TakeOutboundTLSOptions())
		}
		if transport != nil && transport.Type == C.V2RayTransportTypeXHTTP && transport.XHTTPOptions.Download != nil {
			chooseTLSEngine(outbound.Type, transport.XHTTPOptions.Download.TakeOutboundTLSOptions(), dialer, systemEngine)
		}
	}
}

// vlessVision reports whether outbound is VLESS with a Vision flow (xtls-rprx-vision, xtls-rprx-vision-udp443),
// which needs Go's or uTLS's TLS connection.
func vlessVision(outbound option.Outbound) bool {
	options, ok := outbound.Options.(*option.VLESSOutboundOptions)
	return ok && strings.HasPrefix(options.Flow, "xtls-rprx-vision")
}

// alpnMeansQUIC reports whether the ALPN of an outbound's TLS says that it runs over QUIC. AnyTLS never does,
// whatever its ALPN lists (offerAnyTLSALPN).
func alpnMeansQUIC(outboundType string, tls *option.OutboundTLSOptions) bool {
	return outboundType != C.TypeAnyTLS && slices.Contains(tls.ALPN, "h3")
}

// offerAnyTLSALPN gives AnyTLS without an ALPN of its own every ALPN its server may insist on: the usual h2 and
// http/1.1, and h3, which some servers are given although AnyTLS runs over TCP. An ALPN that the profile sets, h3
// alone too, is used as it is. It is only for uTLS, whose browser ClientHello always carries an ALPN: Go's and the
// system's TLS send none when none is set, which no server refuses. REALITY keeps the browser's own.
func offerAnyTLSALPN(tls *option.OutboundTLSOptions) {
	if tls == nil || !tls.Enabled || len(tls.ALPN) > 0 || !tls.UTLS.UsesUTLS() || (tls.Reality != nil && tls.Reality.Enabled) {
		return
	}
	tls.ALPN = []string{"h2", "http/1.1", "h3"}
}

func chooseTLSEngine(outboundType string, tls *option.OutboundTLSOptions, dialer option.DialerOptions, systemEngine string) {
	if tls == nil || !tls.Enabled || tls.Engine != "" || (tls.UTLS != nil && tls.UTLS.Enabled) ||
		(tls.Reality != nil && tls.Reality.Enabled) || alpnMeansQUIC(outboundType, tls) {
		return
	}
	if systemEngine != "" && systemTLSCan(tls, dialer, systemEngine) {
		tls.Engine = systemEngine
		return
	}
	tls.UTLS = &option.OutboundUTLSOptions{Enabled: true, Fingerprint: "chrome"}
}

// systemTLSCan reports whether the system's TLS can make this connection: sing-box refuses these fields for it
// (ValidateSystemTLSOptions), and the TLS tricks, the TLS fragment and finalmask change Go's or uTLS's
// ClientHello, which the system's TLS does not give out.
func systemTLSCan(tls *option.OutboundTLSOptions, dialer option.DialerOptions, systemEngine string) bool {
	switch {
	case systemEngine == C.TLSEngineApple && dialer.Detour.Tag != "":
		// Apple's TLS runs on the socket itself (apple TLS: requires fd-backed TCP connection): through a
		// detour (a chain hop, the proxies of the extra security profile) there is no socket, and every dial
		// failed (hiddify-app #2978)
		return false
	case tls.DisableSNI, len(tls.CipherSuites) > 0, len(tls.CurvePreferences) > 0,
		len(tls.ClientCertificate) > 0, tls.ClientCertificatePath != "", len(tls.ClientKey) > 0, tls.ClientKeyPath != "",
		tls.Fragment != "", tls.KernelTx, tls.KernelRx, tls.Spoof != "", tls.SpoofMethod != "",
		tls.ECH != nil && tls.ECH.Enabled, tls.TLSFragment != nil && tls.TLSFragment.Enabled:
		return false
	case tls.TLSTricks != nil && (tls.TLSTricks.MixedCaseSNI || tls.TLSTricks.PaddingMode != "" || tls.TLSTricks.PaddingSNI != ""):
		return false
	case dialer.TLSFragment.Enabled, dialer.FinalMask != nil && (len(dialer.FinalMask.TCP) > 0 || len(dialer.FinalMask.UDP) > 0):
		return false
	}
	return true
}

func outboundTransport(outbound option.Outbound) *option.V2RayTransportOptions {
	switch options := outbound.Options.(type) {
	case *option.VLESSOutboundOptions:
		return options.Transport
	case *option.VMessOutboundOptions:
		return options.Transport
	case *option.TrojanOutboundOptions:
		return options.Transport
	}
	return nil
}
