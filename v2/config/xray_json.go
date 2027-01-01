package config

import (
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/xtls/libxray/share"
)

// An Xray JSON config, or a list of them (an Xray subscription), is read through share links: libxray writes a
// link for each proxy outbound and ray2sing reads it like any other link.

var xrayShareProtocols = map[string]bool{"vless": true, "vmess": true, "trojan": true, "shadowsocks": true, "socks": true, "hysteria": true, "wireguard": true, "masque": true}

// The outbounds a serverless config may have: none of them reaches a server. "direct" and "block" are Xray's
// aliases of freedom and blackhole.
var xrayServerlessProtocols = map[string]bool{"freedom": true, "direct": true, "blackhole": true, "block": true, "dns": true, "loopback": true}
var genericXrayTag = regexp.MustCompile("^proxy(-[0-9]+)?$")

// xrayJSONShareLinks returns the share links of parsed (decoded JSON), tells which of its servers have none,
// and whether it is Xray JSON with a server, readable or not.
func xrayJSONShareLinks(parsed any) (text string, skipped ray2sing.SkippedLinks, isXrayJSON bool) {
	var configs []map[string]any
	switch value := parsed.(type) {
	case map[string]any:
		configs = []map[string]any{value}
	case []any:
		for _, item := range value {
			config, ok := item.(map[string]any)
			if !ok {
				return "", skipped, false
			}
			configs = append(configs, config)
		}
	default:
		return "", skipped, false
	}
	// A subscription often lists an aggregate config ("Automatic", with the tags proxy, proxy-2, ...) next to one
	// config per server, named by its remarks. Each server is shown under the name of its own config: an aggregate
	// entry with a generic tag is dropped when a single-server config names the same connection. Two single-server
	// configs that name one connection differently are deliberate aliases, and both stay.
	type candidate struct {
		link    string
		chain   string // its hops, see xray_hops.go
		title   string
		generic bool
	}
	var candidates []candidate
	named := map[string]bool{} // connections (links without their fragment, with their chain) that a single-server config names
	isXray := false
	left := map[string]bool{} // the servers left out: an aggregate config repeats those of the others
	skip := func(config, outbound map[string]any, reason string) {
		connection := maps.Clone(outbound)
		delete(connection, "tag")
		content, _ := json.Marshal(connection) // decoded JSON or YAML
		if !left[string(content)] {
			left[string(content)] = true
			name, _ := outbound["tag"].(string)
			if remarks, _ := config["remarks"].(string); remarks != "" && (name == "" || genericXrayTag.MatchString(name)) {
				name = remarks
			}
			skipped.Add(0, name, reason)
		}
	}
	for _, config := range configs {
		outbounds, _ := config["outbounds"].([]any)
		var proxies []map[string]any
		byTag := map[string]map[string]any{}
		for _, item := range outbounds {
			outbound, _ := item.(map[string]any)
			if tag, _ := outbound["tag"].(string); tag != "" && byTag[tag] == nil {
				byTag[tag] = outbound
			}
			protocol, _ := outbound["protocol"].(string)
			if protocol == "" || outbound["type"] != nil {
				continue
			}
			isXray = true
			if xrayShareProtocols[protocol] {
				proxies = append(proxies, outbound)
			} else if !xrayServerlessProtocols[protocol] {
				if !protocolName.MatchString(protocol) {
					protocol = "outbound"
				}
				skip(config, outbound, "not supported: "+protocol)
			}
		}
		if len(proxies) == 0 {
			if link := xrayServerlessLink(config); link != "" {
				remarks, _ := config["remarks"].(string)
				item := candidate{link: link, title: strings.TrimSpace(remarks)}
				if item.title != "" {
					connection, _, _ := strings.Cut(link, "#")
					named[connection] = true
				}
				candidates = append(candidates, item)
			}
		}
		// a config with one proxy and the hops of it is of one server
		hopTags := map[any]bool{}
		for _, outbound := range proxies {
			hops, _ := xrayHops(byTag, outbound)
			for _, hop := range hops {
				hopTags[hop["tag"]] = true
			}
		}
		servers := 0
		for _, outbound := range proxies {
			if !hopTags[outbound["tag"]] {
				servers++
			}
		}
		for _, outbound := range proxies {
			protocol, _ := outbound["protocol"].(string)
			hops, reason := xrayHops(byTag, outbound)
			if reason != "" {
				skip(config, outbound, protocol+": "+reason)
				continue
			}
			chain, ok := xrayChain(byTag, hops)
			if !ok {
				skip(config, outbound, protocol+": "+xrayHopLeft)
				continue
			}
			link := withKnockerFakeHost(xrayOutboundShareLink(outbound), byTag, outbound)
			if link == "" {
				skip(config, outbound, protocol+": its settings could not be read") // libxray does not tell why
				continue
			}
			tag, _ := outbound["tag"].(string)
			item := candidate{link: link, chain: chain, generic: genericXrayTag.MatchString(tag)}
			if servers == 1 && !hopTags[outbound["tag"]] && !xrayAggregateConfig(config) {
				remarks, _ := config["remarks"].(string)
				item.title = strings.TrimSpace(remarks)
				if item.title != "" {
					connection, _, _ := strings.Cut(link, "#")
					named[connection+chain] = true
				}
			}
			candidates = append(candidates, item)
		}
	}
	var links []string
	seen := map[string]bool{}
	for _, item := range candidates {
		link := item.link
		connection, _, _ := strings.Cut(link, "#")
		if item.title == "" && item.generic && named[connection+item.chain] {
			continue
		}
		if item.title != "" {
			link = connection + "#" + (&url.URL{Fragment: item.title}).EscapedFragment()
		}
		link = xrayLinkForRay2sing(link)
		if link != "" {
			link += item.chain
		}
		if link != "" && !seen[link] {
			seen[link] = true
			links = append(links, link)
		}
	}
	return strings.Join(links, "\n"), skipped, isXray && (len(links) > 0 || skipped.Count > 0)
}

// xrayServerlessLink reads a serverless Xray config, one with no proxy (patterniha's Serverless-for-Iran, for one):
// its routing sends traffic to direct (freedom) outbounds whose finalmask and dialMode hide the TLS handshake from
// the filter. It returns a direct:// link with the tcp masks and dialMode of the outbound that carries the config's
// TLS traffic and the udp masks of the one that carries its UDP, or "" when they mask nothing (a plain direct
// connection is not a serverless config). Rules for some domains or IPs, DNS and Xray-only dialer options
// (redirect, happyEyeballs) are left out; Hiddify's own routing settings stand in for them. A
// sockopt.fallback (patterniha's Xray-core: try the connection unmasked, then through another outbound when the
// server does not answer) is followed to the masked outbound, which Hiddify always uses.
func xrayServerlessLink(config map[string]any) string {
	direct := map[string]map[string]any{} // by tag; an untagged outbound is reached by no rule
	var first map[string]any              // Xray's default outbound, for traffic no rule matches
	outbounds, _ := config["outbounds"].([]any)
	for i, item := range outbounds {
		outbound, _ := item.(map[string]any)
		protocol, _ := outbound["protocol"].(string)
		if !xrayServerlessProtocols[protocol] {
			return "" // a server (WireGuard, Hysteria2, ...) that libxray writes no link for: not serverless
		}
		if protocol != "freedom" && protocol != "direct" {
			continue
		}
		if i == 0 {
			first = outbound
		}
		if tag, _ := outbound["tag"].(string); tag != "" {
			direct[tag] = outbound
		}
	}
	tcpOutbound := first
	if tag, ok := xrayRoutedTag(config, "tcp", "tls", direct); ok {
		tcpOutbound = direct[tag]
	}
	tcpOutbound = xrayFollowFallback(direct, tcpOutbound)
	udpOutbound := tcpOutbound
	if tag, ok := xrayRoutedTag(config, "udp", "quic", direct); ok {
		udpOutbound = xrayFollowFallback(direct, direct[tag])
	}
	finalMask := map[string]any{}
	if masks := xrayFinalMask(tcpOutbound)["tcp"]; masks != nil {
		finalMask["tcp"] = masks
	}
	if masks := xrayFinalMask(udpOutbound)["udp"]; masks != nil {
		finalMask["udp"] = masks
	}
	link := "direct://"
	if len(finalMask) > 0 {
		content, err := json.Marshal(finalMask)
		if err != nil {
			return ""
		}
		link = withQuery(link, "fm", string(content))
	}
	link = withKnockerMasks(withDialMode(link, tcpOutbound), tcpOutbound)
	if link == "direct://" {
		return ""
	}
	name, _ := tcpOutbound["tag"].(string)
	if name != "" {
		link += "#" + (&url.URL{Fragment: name}).EscapedFragment()
	}
	return link
}

// xrayRoutedTag returns the direct outbound that the first routing rule for any traffic of network takes: a rule
// with no domain, inbound, source or user condition, whose ip (if any) is all addresses, whose port (if any)
// includes 443 and whose protocol (if any) includes protocol. Rules for other outbounds (block, a balancer) are
// skipped, as they carry no traffic to mask.
func xrayRoutedTag(config map[string]any, network string, protocol string, direct map[string]map[string]any) (string, bool) {
	routing, _ := config["routing"].(map[string]any)
	rules, _ := routing["rules"].([]any)
	for _, item := range rules {
		rule, _ := item.(map[string]any)
		tag, _ := rule["outboundTag"].(string)
		if _, ok := direct[tag]; !ok {
			continue
		}
		specific := false
		for _, key := range []string{"domain", "domains", "inboundTag", "source", "sourceIP", "sourcePort", "localIP", "localPort", "user", "attrs", "process", "vlessRoute"} {
			if rule[key] != nil {
				specific = true
			}
		}
		if specific {
			continue
		}
		if value, ok := rule["network"]; ok && !xrayAnyOrHas(xrayStrings(value), network) {
			continue
		}
		if value, ok := rule["protocol"]; ok && !xrayListHas(xrayStrings(value), protocol) {
			continue
		}
		if value, ok := rule["ip"]; ok {
			ips := xrayStrings(value)
			if !xrayListHas(ips, "0.0.0.0/0") && !xrayListHas(ips, "::/0") {
				continue
			}
		}
		if value, ok := rule["port"]; ok && !xrayPortsInclude(value, 443) {
			continue
		}
		return tag, true
	}
	return "", false
}

// xrayFollowFallback returns the direct outbound that outbound's sockopt.fallback dials when the server does not
// answer, followed until an outbound has none; outbound itself when it has none.
func xrayFollowFallback(direct map[string]map[string]any, outbound map[string]any) map[string]any {
	tag, _ := outbound["tag"].(string)
	for seen := map[string]bool{tag: true}; ; {
		stream, _ := outbound["streamSettings"].(map[string]any)
		sockopt, _ := stream["sockopt"].(map[string]any)
		fallback, _ := sockopt["fallback"].(map[string]any)
		next, _ := fallback["noResponseFallbackDialerProxy"].(string)
		target, ok := direct[next]
		if next == "" || !ok || seen[next] {
			return outbound
		}
		seen[next] = true
		outbound = target
	}
}

func xrayFinalMask(outbound map[string]any) map[string]any {
	stream, _ := outbound["streamSettings"].(map[string]any)
	finalMask, _ := stream["finalmask"].(map[string]any)
	return finalMask
}

func xrayStrings(value any) []string {
	switch value := value.(type) {
	case string:
		return strings.Split(value, ",")
	case []any:
		var list []string
		for _, item := range value {
			if text, ok := item.(string); ok {
				list = append(list, text)
			}
		}
		return list
	}
	return nil
}

// xrayAnyOrHas reports whether an Xray list condition (a comma-separated string or a JSON array) is empty, which
// matches anything, or has want.
func xrayAnyOrHas(list []string, want string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) != "" {
			return xrayListHas(list, want)
		}
	}
	return true
}

func xrayListHas(list []string, want string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), want) {
			return true
		}
	}
	return false
}

// xrayPortsInclude reports whether an Xray port condition ("443", "443,8443", "1000-2000", or a number) has port.
func xrayPortsInclude(value any, port int) bool {
	if number, ok := value.(float64); ok {
		return int(number) == port
	}
	text, _ := value.(string)
	for _, part := range strings.Split(text, ",") {
		low, high, isRange := strings.Cut(strings.TrimSpace(part), "-")
		from, err := strconv.Atoi(strings.TrimSpace(low))
		if err != nil {
			continue
		}
		to := from
		if isRange {
			if to, err = strconv.Atoi(strings.TrimSpace(high)); err != nil {
				continue
			}
		}
		if from <= port && port <= to {
			return true
		}
	}
	return false
}

// xrayAggregateConfig reports whether config balances its proxies (an "Automatic" config): its remarks name the
// group, not a server, even when the subscription has a single server.
func xrayAggregateConfig(config map[string]any) bool {
	if config["observatory"] != nil || config["burstObservatory"] != nil {
		return true
	}
	routing, _ := config["routing"].(map[string]any)
	balancers, _ := routing["balancers"].([]any)
	return len(balancers) > 0
}

func xrayOutboundShareLink(outbound map[string]any) string {
	protocol, _ := outbound["protocol"].(string)
	if tunnel := xrayTunnelProtocols[protocol]; tunnel != nil {
		return tunnel(outbound)
	}
	flattened := make(map[string]any, len(outbound))
	for key, value := range outbound {
		flattened[key] = value
	}
	if settings, ok := outbound["settings"].(map[string]any); ok {
		flattened["settings"] = flattenXraySettings(settings)
	}
	var xdrive map[string]any
	stream, ok := outbound["streamSettings"].(map[string]any)
	if ok {
		stream, xdrive = splitXDrive(normalizeXrayStream(stream))
		flattened["streamSettings"] = stream
	}
	var link string
	if protocol == "hysteria" && stream != nil {
		link = xrayHysteriaShareLink(flattened, stream)
	} else {
		link = xrayShareLink(flattened)
	}
	link = withAllowInsecure(withCipherSuites(link, outbound), outbound)
	return withXDrive(withKnockerMasks(withDialMode(link, outbound), outbound), xdrive)
}

// xrayShareLink returns the link libxray writes for outbound, or "".
func xrayShareLink(outbound map[string]any) string {
	content, err := json.Marshal(map[string]any{"outbounds": []any{outbound}})
	if err != nil {
		return ""
	}
	links, err := share.ConvertXrayJsonToShareLinks(content)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(links)
}

// xrayHysteriaShareLink returns the link of a Hysteria2 outbound. A standard link has no field for the QUIC settings
// (the Brutal bandwidth, ...) and only for the plainest masks: libxray drops the first and refuses an outbound with any
// other mask. They go into fm= instead, which ray2sing reads: the QUIC settings alone, or all of the finalmask when
// libxray can not write its masks.
func xrayHysteriaShareLink(outbound map[string]any, stream map[string]any) string {
	finalMask := xrayHysteriaFinalMask(stream)
	convert := func(inLink map[string]any, inFM map[string]any) string {
		copied := make(map[string]any, len(stream))
		for key, value := range stream {
			copied[key] = value
		}
		delete(copied, "finalmask")
		if copied["tlsSettings"] != nil {
			copied["tlsSettings"] = xrayHysteriaTLS(stream)
		}
		if len(inLink) > 0 {
			copied["finalmask"] = inLink
		}
		outbound["streamSettings"] = copied
		link := xrayShareLink(outbound)
		if len(inFM) == 0 {
			return link
		}
		content, err := json.Marshal(inFM)
		if err != nil {
			return ""
		}
		return withQuery(link, "fm", string(content))
	}
	masks, quicParams := map[string]any{}, map[string]any{}
	for key, value := range finalMask {
		if key == "quicParams" {
			quicParams[key] = value
		} else {
			masks[key] = value
		}
	}
	if link := convert(masks, quicParams); link != "" || len(masks) == 0 {
		return link
	}
	return convert(nil, finalMask)
}

// xrayHysteriaUnusedTLS are the TLS settings that a Hysteria2 client has no use for: QUIC is always TLS 1.3, whose
// cipher suites are not chosen, and the rest only tune the handshake or are for servers. libxray refuses a Hysteria2
// outbound with any of them. The ones that decide which certificate is trusted are not here: such an outbound stays
// refused rather than read without them.
var xrayHysteriaUnusedTLS = []string{"minVersion", "maxVersion", "cipherSuites", "curvePreferences", "enableSessionResumption", "rejectUnknownSni", "masterKeyLog"}

// xrayHysteriaTLS returns the TLS settings of a Hysteria2 stream without the unused ones.
func xrayHysteriaTLS(stream map[string]any) map[string]any {
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	fixed := make(map[string]any, len(tlsSettings))
	for field, value := range tlsSettings {
		if certificates, ok := value.([]any); ok && field == "certificates" && len(certificates) == 0 {
			continue
		}
		if !slices.Contains(xrayHysteriaUnusedTLS, field) {
			fixed[field] = value
		}
	}
	return fixed
}

// xrayHysteriaFinalMask returns the finalmask of a Hysteria2 stream, with the settings that older Xray versions kept in
// hysteriaSettings (up, down, congestion, udphop) in its quicParams.
func xrayHysteriaFinalMask(stream map[string]any) map[string]any {
	finalMask, quicParams := map[string]any{}, map[string]any{}
	if current, ok := stream["finalmask"].(map[string]any); ok {
		for key, value := range current {
			finalMask[key] = value
		}
	}
	if current, ok := finalMask["quicParams"].(map[string]any); ok {
		for key, value := range current {
			quicParams[key] = value
		}
	}
	settings, _ := stream["hysteriaSettings"].(map[string]any)
	for older, name := range map[string]string{"up": "brutalUp", "down": "brutalDown", "congestion": "congestion"} {
		if value := settings[older]; value != nil && quicParams[name] == nil {
			quicParams[name] = value
		}
	}
	if hop, ok := settings["udphop"].(map[string]any); ok && hop["port"] != nil && quicParams["udpHop"] == nil {
		quicParams["udpHop"] = map[string]any{"ports": hop["port"], "interval": hop["interval"]}
	}
	delete(finalMask, "quicParams")
	if len(quicParams) > 0 {
		finalMask["quicParams"] = quicParams
	}
	return finalMask
}

// withAllowInsecure adds the outbound's TLS allowInsecure to its link. Xray-core removed the option and libxray has no
// field for it, but configs written for an older core still have it for servers with a self-signed certificate.
func withAllowInsecure(link string, outbound map[string]any) string {
	stream, _ := outbound["streamSettings"].(map[string]any)
	security, _ := stream["security"].(string)
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	if allow, _ := tlsSettings["allowInsecure"].(bool); !allow || !strings.EqualFold(security, "tls") {
		return link
	}
	return withQuery(link, "allowInsecure", "1")
}

// withCipherSuites adds the outbound's TLS cipherSuites to its link, which libxray leaves out (links have no field
// for them); ray2sing reads it back.
func withCipherSuites(link string, outbound map[string]any) string {
	stream, _ := outbound["streamSettings"].(map[string]any)
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	suites, _ := tlsSettings["cipherSuites"].(string)
	return withQuery(link, "cipherSuites", suites)
}

// withDialMode adds the outbound's sockopt dialMode (patterniha's Xray-core: "oob.0,32,65" sends the first writes
// with an extra byte as TCP urgent data) to its link; libxray's Xray-core has no such field and drops it. ray2sing
// reads it back as the oob finalmask.
func withDialMode(link string, outbound map[string]any) string {
	stream, _ := outbound["streamSettings"].(map[string]any)
	sockopt, _ := stream["sockopt"].(map[string]any)
	mode, _ := sockopt["dialMode"].(string)
	return withQuery(link, "dialMode", mode)
}

// withQuery adds key=value to the query of link, before its fragment; an empty value adds nothing.
func withQuery(link string, key string, value string) string {
	if link == "" || value == "" {
		return link
	}
	link, fragment, hasFragment := strings.Cut(link, "#")
	separator := "?"
	if strings.Contains(link, "?") {
		separator = "&"
	}
	link += separator + key + "=" + url.QueryEscape(value)
	if hasFragment {
		link += "#" + fragment
	}
	return link
}

// splitXDrive takes an XDRIVE stream apart, as libxray writes no link for it: the link is written for raw TCP,
// and the xdriveSettings, with the stream's address and port (the fronting address of the storage requests), are
// returned for withXDrive.
func splitXDrive(stream map[string]any) (map[string]any, map[string]any) {
	if network, _ := stream["network"].(string); !strings.EqualFold(network, "xdrive") {
		return stream, nil
	}
	settings := map[string]any{}
	if xdriveSettings, ok := stream["xdriveSettings"].(map[string]any); ok {
		for key, value := range xdriveSettings {
			settings[key] = value
		}
	}
	for _, key := range []string{"address", "port"} {
		if value, ok := stream[key]; ok {
			settings[key] = value
		}
	}
	stream["network"] = "raw"
	for _, key := range []string{"xdriveSettings", "address", "port"} {
		delete(stream, key)
	}
	return stream, settings
}

// withXDrive makes a VLESS link an XDRIVE one: type=xdrive and the settings as JSON in xdrive=, which ray2sing reads.
// Xray allows XDRIVE only for VLESS.
func withXDrive(link string, settings map[string]any) string {
	if settings == nil || !strings.HasPrefix(link, "vless://") {
		return link
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	content, err := json.Marshal(settings)
	if err != nil {
		return ""
	}
	query := u.Query()
	query.Set("type", "xdrive")
	query.Del("headerType")
	query.Set("xdrive", string(content))
	u.RawQuery = query.Encode()
	return u.String()
}

// vmessURIToV2rayN rewrites libxray's vmess://id@host:port?... link as the v2rayN JSON link ray2sing reads.
func vmessURIToV2rayN(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	fields := map[string]string{"v": "2", "add": u.Hostname(), "port": u.Port(), "id": u.User.Username(), "aid": "0", "ps": u.Fragment}
	for key, values := range u.Query() {
		if len(values) > 0 {
			fields[strings.ToLower(key)] = values[0]
		}
	}
	fields["net"], fields["type"] = fields["type"], fields["headertype"]
	fields["tls"], fields["scy"] = fields["security"], fields["encryption"]
	if fields["net"] == "grpc" && fields["path"] == "" {
		fields["path"] = fields["servicename"]
	}
	for _, key := range []string{"headertype", "security", "encryption"} {
		delete(fields, key)
	}
	content, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(content)
}

// normalizeXrayStream moves the older names of a stream to the ones libxray writes links from:
//   - a transport's deprecated Host header (ws, httpupgrade, xhttp) to its "host": a CDN reached by address refuses
//     a request without it;
//   - "tcp" / "tcpSettings" to "raw" / "rawSettings": else the HTTP header of raw TCP is lost;
//   - REALITY's "publicKey" to "password".
//
// It also leaves out the TLS allowInsecure, which Xray-core removed: libxray refuses a Hysteria2 outbound that has it.
// withAllowInsecure puts it in the link.
func normalizeXrayStream(stream map[string]any) map[string]any {
	copied := make(map[string]any, len(stream))
	for key, value := range stream {
		copied[key] = value
	}
	if network, _ := stream["network"].(string); network == "" || network == "tcp" {
		if raw, ok := stream["tcpSettings"]; ok && stream["rawSettings"] == nil {
			copied["network"] = "raw"
			copied["rawSettings"] = raw
			delete(copied, "tcpSettings")
		}
	}
	if reality, ok := stream["realitySettings"].(map[string]any); ok && reality["password"] == nil && reality["publicKey"] != nil {
		fixed := make(map[string]any, len(reality)+1)
		for field, value := range reality {
			fixed[field] = value
		}
		fixed["password"] = reality["publicKey"]
		copied["realitySettings"] = fixed
	}
	if tlsSettings, ok := stream["tlsSettings"].(map[string]any); ok && tlsSettings["allowInsecure"] != nil {
		fixed := make(map[string]any, len(tlsSettings))
		for field, value := range tlsSettings {
			if field != "allowInsecure" {
				fixed[field] = value
			}
		}
		copied["tlsSettings"] = fixed
	}
	for _, key := range []string{"wsSettings", "httpupgradeSettings", "xhttpSettings", "splithttpSettings"} {
		transport, ok := stream[key].(map[string]any)
		if !ok || transport["host"] != nil {
			continue
		}
		headers, _ := transport["headers"].(map[string]any)
		for name, value := range headers {
			if host, ok := value.(string); ok && strings.EqualFold(name, "host") {
				fixed := make(map[string]any, len(transport)+1)
				for field, v := range transport {
					fixed[field] = v
				}
				fixed["host"] = host
				copied[key] = fixed
			}
		}
	}
	return copied
}

// flattenXraySettings moves the first server of the "vnext" / "servers" form (VLESS, VMess / Trojan, Shadowsocks,
// SOCKS) to the flat form, the only one libxray writes links from.
func flattenXraySettings(settings map[string]any) map[string]any {
	flat := make(map[string]any, len(settings))
	for key, value := range settings {
		flat[key] = value
	}
	for _, key := range []string{"vnext", "servers"} {
		list, _ := settings[key].([]any)
		if len(list) == 0 {
			continue
		}
		server, _ := list[0].(map[string]any)
		delete(flat, key)
		for field, value := range server {
			if field != "users" {
				flat[field] = value
			}
		}
		users, _ := server["users"].([]any)
		if len(users) > 0 {
			if user, ok := users[0].(map[string]any); ok {
				for field, value := range user {
					if field == "user" || field == "pass" {
						continue
					}
					flat[field] = value
				}
				if name, ok := user["user"]; ok { // SOCKS
					flat["user"] = name
					flat["pass"] = user["pass"]
				}
			}
		}
	}
	return flat
}
