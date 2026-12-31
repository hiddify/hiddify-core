package config

import (
	"encoding/json"
	"strings"

	"github.com/hiddify/hiddify-core/v2/hutils"
	"github.com/sagernet/sing-box/common/tlsspoof"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/hiddify/decoy222"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
)

// SNI spoofing (sing-box tls.spoof, hiddify-app#2773) sends a fake ClientHello with an allowed server
// name before the real one; the server never takes it while a DPI that does not rebuild the TCP stream
// reads the allowed name. The real handshake and its certificate check are unchanged.
//
// The methods wrong-sequence, wrong-checksum, wrong-ack, wrong-md5 and wrong-timestamp make the server
// drop the fake and need raw packets: a raw socket and TCP_REPAIR on Linux, a raw socket on macOS,
// WinDivert on Windows (amd64, 386), all with administrator/root rights. fake-ttl (hiddify-core#257)
// sends the fake with a TTL too small to reach the server and has the kernel retransmit the real bytes
// in its place: no raw socket and no root, but only on Linux and Android. sing-box fails every dial of
// a spoofing outbound that cannot send its fake, so the spoof is only put in the config of a process
// that can send it; elsewhere it is left out with a warning, and the app shows what it needs (see
// CanSpoofTLS).
//
// The method embed (SpoofMethodEmbed, hiddify-app#3212) is not one of sing-box's: it is the final mask
// decoy222 in its embed mode. The allowed name is in a ClientHello inside the real one, and what is
// before it is sent with a TTL of 1, so a DPI reads the allowed name first and the kernel sends the lost
// part again. It needs no rights and no feature of the kernel, so it is the only one that works on iOS.
//
// It is also left out of a proxy that cannot carry it or that sing-box would refuse with it (see
// patchOutboundTLSSpoof and tlsTakesSpoof): the app's spoof is one setting for every proxy of a
// profile, and such a proxy has to keep working without it.

// SpoofMethodEmbed is the tls-tricks.spoof-method that sends the fake inside the real ClientHello.
const SpoofMethodEmbed = "embed"

// IsEmbedSpoof reports whether method, as the settings have it, is SpoofMethodEmbed.
func IsEmbedSpoof(method string) bool {
	return strings.EqualFold(strings.TrimSpace(method), SpoofMethodEmbed)
}

// CanSpoofTLS reports whether this process can send the fake ClientHello of the SNI spoof with method.
var CanSpoofTLS = func(method tlsspoof.Method) bool {
	if !tlsspoof.MethodSupported(method) {
		return false
	}
	return !tlsspoof.MethodNeedsPrivilege(method) || hutils.IsAdmin()
}

// spoofSkips counts the TLS clients a spoof was asked for and left out of.
type spoofSkips struct {
	// rights: the method needs raw packets and this process has no administrator/root rights
	rights int
	// platform: this system cannot send the fake of the method at all
	platform int
	// unfit: the connection cannot carry the fake, or sing-box would refuse the spoof there
	unfit int
}

// patchOutboundTLSSpoof sets the app's SNI spoof on a TLS-over-TCP outbound whose link has none, and
// removes any spoof, the link's own too, where it cannot be sent: sing-box refuses such an outbound
// or fails every dial of it.
func patchOutboundTLSSpoof(base option.Outbound, configOpt HiddifyOptions, canSpoof func(tlsspoof.Method) bool, skips *spoofSkips) {
	if !tlsEngineProtocols[base.Type] {
		return
	}
	wrapper, ok := base.Options.(option.OutboundTLSOptionsWrapper)
	if !ok {
		return
	}
	var server string
	if serverWrapper, hasServer := base.Options.(option.ServerOptionsWrapper); hasServer {
		server = serverWrapper.TakeServerOptions().Server
	}
	transport := outboundTransport(base)
	overTCP := transport == nil || transport.Type != C.V2RayTransportTypeQUIC
	// The fake is a raw TCP segment on the proxy's own connection to its server: sing-box needs a
	// *net.TCPConn under the TLS client and fails the dial without one ("underlying conn is not
	// *net.TCPConn"). There is none behind a detour (a chain hop, WARP: the stream of another proxy),
	// under a TCP final mask (the TLS fragment) or with TCP fast open (no connection before the
	// first write).
	ownConn := true
	if dialerWrapper, hasDialer := base.Options.(option.DialerOptionsWrapper); hasDialer {
		dialer := dialerWrapper.TakeDialerOptions()
		ownConn = dialer.Detour.Tag == "" && !dialer.TCPFastOpen && !dialer.TLSFragment.Enabled &&
			(dialer.FinalMask == nil || len(dialer.FinalMask.TCP) == 0)
	}
	mainTLS := wrapper.TakeOutboundTLSOptions()
	if mainTLS != nil && strings.TrimSpace(mainTLS.Spoof) == "" && IsEmbedSpoof(configOpt.TLSTricks.SpoofMethod) {
		if embedTLSSpoof(base, mainTLS, server, configOpt.TLSTricks, overTCP, ownConn, skips) {
			ownConn = false // the mask is on every connection of the outbound: the XHTTP download's too
		}
		configOpt.TLSTricks.SpoofSNI = "" // the download has the mask or, as the main connection, none
	}
	applyTLSSpoof(base.Type, mainTLS, server, configOpt.TLSTricks, canSpoof, overTCP, ownConn, skips)
	if transport != nil && transport.Type == C.V2RayTransportTypeXHTTP && transport.XHTTPOptions.Download != nil {
		download := transport.XHTTPOptions.Download
		downloadServer := download.Server
		if downloadServer == "" {
			downloadServer = server
		}
		applyTLSSpoof(base.Type, download.TakeOutboundTLSOptions(), downloadServer, configOpt.TLSTricks, canSpoof, overTCP, ownConn && download.Detour == "", skips)
	}
}

// embedTLSSpoof puts the settings' SNI spoof with the method embed on an outbound, as a final mask, and
// reports whether it did.
func embedTLSSpoof(base option.Outbound, tls *option.OutboundTLSOptions, server string, tricks TLSTricks, overTCP bool, ownConn bool, skips *spoofSkips) bool {
	spoof := strings.TrimSpace(tricks.SpoofSNI)
	// as in applyTLSSpoof; REALITY's server name is an allowed one already
	if !tls.Enabled || spoof == "" || !overTCP || (tls.Reality != nil && tls.Reality.Enabled) || alpnMeansQUIC(base.Type, tls) {
		return false
	}
	// always with the TTL: without it a first label that is a number is read as one
	mode := "embed.1." + spoof
	_, validMode := decoy222.Parse(mode)
	dialerWrapper, hasDialer := base.Options.(option.DialerOptionsWrapper)
	if !validMode || !hasDialer || !ownConn || !tlsTakesSpoof(tls, server, spoof) || !tlsTakesEmbed(tls) {
		skips.unfit++
		return false
	}
	settings, _ := json.Marshal(map[string]string{"mode": mode})
	dialer := dialerWrapper.TakeDialerOptions()
	finalMask := option.FinalMaskOptions{}
	if dialer.FinalMask != nil {
		finalMask = *dialer.FinalMask
	}
	finalMask.TCP = []option.FinalMaskItem{{Type: "decoy222", Settings: settings}} // ownConn: there was none
	dialer.FinalMask = &finalMask
	dialerWrapper.ReplaceDialerOptions(dialer)
	return true
}

// tlsTakesEmbed reports whether the TLS client can put the fake in its ClientHello, which only uTLS does
// (chooseTLSEngine gives it to a client that names neither an engine nor a fingerprint), and leaves the
// ClientHello in one piece.
func tlsTakesEmbed(tls *option.OutboundTLSOptions) bool {
	usesUTLS := tls.UTLS.UsesUTLS() || (tls.Engine == "" && !tls.UTLS.IsUnsafe())
	return usesUTLS && tls.Fragment == "" && (tls.TLSFragment == nil || !tls.TLSFragment.Enabled)
}

// applyTLSSpoof changes tls in place (the options are pointers). server is the address the client
// connects to, which is its server name when tls names none.
func applyTLSSpoof(outboundType string, tls *option.OutboundTLSOptions, server string, tricks TLSTricks, canSpoof func(tlsspoof.Method) bool, overTCP bool, ownConn bool, skips *spoofSkips) {
	if tls == nil || !tls.Enabled {
		return
	}
	spoof, method, ttl := strings.TrimSpace(tls.Spoof), tls.SpoofMethod, tls.SpoofTTL
	if spoof == "" {
		spoof, method, ttl = strings.TrimSpace(tricks.SpoofSNI), tricks.SpoofMethod, tricks.SpoofTTL
	}
	// a method or a ttl without a server name is refused by sing-box ("spoof_method requires spoof")
	tls.Spoof, tls.SpoofMethod, tls.SpoofTTL = "", "", 0
	// REALITY refuses spoof, and QUIC (the transport, h3) has no TCP segment to put the fake in.
	if spoof == "" || !overTCP || (tls.Reality != nil && tls.Reality.Enabled) || alpnMeansQUIC(outboundType, tls) {
		return
	}
	method = knownSpoofMethod(method)
	parsed, _ := tlsspoof.ParseMethod(method)
	if !canSpoof(parsed) {
		if tlsspoof.MethodSupported(parsed) {
			skips.rights++
		} else {
			skips.platform++
		}
		return
	}
	if !ownConn || !tlsTakesSpoof(tls, server, spoof) {
		skips.unfit++
		return
	}
	tls.Spoof, tls.SpoofMethod, tls.SpoofTTL = spoof, method, spoofTTL(parsed, ttl)
}

// spoofTTL is ttl when method takes it, 0 (sing-box's default) otherwise: sing-box refuses a ttl
// out of range or with a method other than fake-ttl, and the whole outbound with it.
func spoofTTL(method tlsspoof.Method, ttl int) int {
	if _, err := method.WithTTL(ttl); err != nil {
		return 0
	}
	return ttl
}

// tlsTakesSpoof reports whether sing-box makes this TLS client with spoof: the real ClientHello has
// to name a server (not an IP address, not disable_sni) other than the spoofed one (common/tls
// parseTLSSpoofOptions), and the system's TLS engines refuse spoof. Otherwise the proxy would be an
// invalid outbound instead of a proxy without the spoof.
func tlsTakesSpoof(tls *option.OutboundTLSOptions, server string, spoof string) bool {
	if tls.Engine != "" && tls.Engine != C.TLSEngineGo {
		return false
	}
	serverName := tls.ServerName
	if serverName == "" {
		serverName = server
	}
	return !tls.DisableSNI && serverName != "" && !M.ParseAddr(serverName).IsValid() && !strings.EqualFold(serverName, spoof)
}

// knownSpoofMethod is method when sing-box knows it, and "" (its default, wrong-sequence) otherwise:
// an unknown one, from a link, an imported settings file or a profile's override, is refused with
// the whole outbound.
func knownSpoofMethod(method string) string {
	method = strings.ToLower(strings.TrimSpace(method))
	if _, err := tlsspoof.ParseMethod(method); err != nil {
		return ""
	}
	return method
}

// patchOutboundsTLSSpoof applies patchOutboundTLSSpoof to the outbounds and says once in the log
// when a spoof was left out.
func patchOutboundsTLSSpoof(outbounds []option.Outbound, configOpt HiddifyOptions) {
	// CanSpoofTLS asks the system whether this process is an administrator: once per method
	can := map[tlsspoof.Method]bool{}
	canSpoof := func(method tlsspoof.Method) bool {
		kind := method.Kind()
		result, known := can[kind]
		if !known {
			result = CanSpoofTLS(kind)
			can[kind] = result
		}
		return result
	}
	skips := spoofSkips{}
	for _, outbound := range outbounds {
		patchOutboundTLSSpoof(outbound, configOpt, canSpoof, &skips)
	}
	if skips.rights > 0 {
		log.Warn("SNI spoof is off for ", skips.rights, " proxies: its method needs administrator/root permission on a desktop system (Linux, macOS, Windows); fake-ttl (Linux and Android) and embed need none")
	}
	if skips.platform > 0 {
		log.Warn("SNI spoof is off for ", skips.platform, " proxies: its method cannot be sent on this system (fake-ttl works only on Linux and Android, embed on every system)")
	}
	if skips.unfit > 0 {
		log.Warn("SNI spoof is left out of ", skips.unfit, " proxies: they dial through another proxy, a TLS fragment, a final mask or TCP fast open, use a TLS client the method does not work with, send no server name, or their server name is the spoofed one")
	}
}
