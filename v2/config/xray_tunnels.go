package config

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/sagernet/sing-box/common/cloudflare"
)

// Xray's WireGuard and MASQUE outbounds, which libxray writes no link for: they were left out. The names of
// GFW-knocker's Xray-core (wnoise and the like, wrotation, sniSpoof, tcpReset) go along (hiddify-core#317).

// xrayTunnelProtocols write a link here.
var xrayTunnelProtocols = map[string]func(outbound map[string]any) string{"wireguard": xrayWireGuardLink, "masque": xrayMasqueLink}

// knockerFields are the settings that both kinds of tunnel take under the same name as their links.
var knockerFields = []string{"wnoise", "wnoisecount", "wnoisedelay", "wpayloadsize", "wrotation"}

// xrayWireGuardLink returns the wireguard:// link of outbound, or "" when it has not one peer with an address: a link
// has no place for more.
func xrayWireGuardLink(outbound map[string]any) string {
	settings, _ := outbound["settings"].(map[string]any)
	peers, _ := settings["peers"].([]any)
	if len(peers) != 1 {
		return ""
	}
	peer, _ := peers[0].(map[string]any)
	key, public := xrayWireGuardKey(settings["secretKey"]), xrayWireGuardKey(peer["publicKey"])
	endpoint, _ := peer["endpoint"].(string)
	if key == "" || public == "" {
		return ""
	}
	addresses := xrayStrings(settings["address"])
	if len(addresses) == 0 {
		addresses = []string{"10.0.0.1/32"} // Xray's own
	}
	values := url.Values{"publickey": {public}, "address": {strings.Join(addresses, ",")}}
	setValue(values, "presharedkey", xrayWireGuardKey(peer["preSharedKey"]))
	setValue(values, "allowedips", strings.Join(xrayStrings(peer["allowedIPs"]), ","))
	setValue(values, "keepalive", xrayText(peer["keepAlive"]))
	setValue(values, "reserved", xrayReserved(settings["reserved"]))
	mtu := xrayText(settings["mtu"])
	if mtu == "" || mtu == "0" {
		mtu = "1420"
	}
	setValue(values, "mtu", mtu)
	return xrayTunnelLink("wireguard", outbound, key, endpoint, values)
}

// xrayMasqueLink returns the masque:// link of outbound, or "" without a key or an address. GFW-knocker's Xray-core has
// everything in settings; XTLS's has the server there and the rest in streamSettings.masqueSettings.
func xrayMasqueLink(outbound map[string]any) string {
	settings, _ := outbound["settings"].(map[string]any)
	if stream, _ := outbound["streamSettings"].(map[string]any); settings["endpoint"] == nil && settings["port"] != nil {
		return xtlsMasqueLink(outbound, settings, stream)
	}
	key, _ := settings["privateKey"].(string)
	if block, _ := pem.Decode([]byte(key)); block != nil {
		key = base64.StdEncoding.EncodeToString(block.Bytes)
	}
	endpoint, _ := settings["endpoint"].(string)
	if key == "" {
		return ""
	}
	transport, _ := settings["transport"].(string)
	if transport = strings.ToLower(transport); transport == "" {
		transport = "h3"
	}
	values := url.Values{"transport": {transport}, "insecure": {"0"}}
	setValue(values, "address", strings.Join(xrayStrings(settings["address"]), ","))
	setValue(values, "mtu", xrayText(settings["mtu"]))
	setValue(values, "keepalive", xrayText(settings["keepAlivePeriod"]))
	setValue(values, "udp_initial_packet_size", xrayText(settings["initialPacketSize"]))
	setValue(values, "pin", strings.Join(xrayStrings(settings["pinnedPeerPublicKeySha256"]), ","))
	stream, _ := outbound["streamSettings"].(map[string]any)
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	setValue(values, "sni", xrayText(tlsSettings["serverName"]))
	if insecure, _ := tlsSettings["allowInsecure"].(bool); insecure {
		values.Set("insecure", "1")
	}
	if ech := xrayText(tlsSettings["echConfigList"]); !strings.Contains(ech, "://") { // else a DNS server to ask
		setValue(values, "ech", ech)
	}
	if transport == "h2" { // over HTTP/3 it has no effect
		setValue(values, "fp", xrayText(tlsSettings["fingerprint"]))
	}
	link := xrayTunnelLink("masque", outbound, key, endpoint, values)
	if transport == "h2" {
		link = withKnockerMasks(link, outbound)
	}
	return link
}

// xtlsMasqueLink returns the link of a MASQUE outbound of XTLS's Xray-core (from v26.12 on): one to Cloudflare's WARP
// has a key, in masqueSettings.warp, and any other a user name and a password.
func xtlsMasqueLink(outbound, settings, stream map[string]any) string {
	masque, _ := stream["masqueSettings"].(map[string]any)
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	server, _ := settings["address"].(string)
	port := xrayText(settings["port"])
	if security, _ := stream["security"].(string); server == "" || port == "" || port == "0" || !strings.EqualFold(security, "tls") {
		return ""
	}
	alpn := xrayStrings(tlsSettings["alpn"])
	http2 := slices.Contains(alpn, "h2") && !slices.Contains(alpn, "h3") // as Xray chooses
	endpoint := net.JoinHostPort(strings.Trim(server, "[]"), port)
	serverName := xrayText(tlsSettings["serverName"])
	var link string
	if warp, isWARP := masque["warp"].(map[string]any); isWARP {
		key, public := xrayDERKey(warp["privateKey"]), xrayDERKey(warp["publicKey"])
		if key == "" {
			return ""
		}
		if serverName == "" && !cloudflare.IsWARPHost(endpoint) {
			serverName = server // without a name the link is taken for Cloudflare's
		}
		values := url.Values{"transport": {"h3"}, "insecure": {"0"}}
		setValue(values, "peer", public)
		setValue(values, "address", strings.Join(xrayStrings(warp["address"]), ","))
		setValue(values, "sni", serverName)
		if http2 {
			values.Set("transport", "h2")
			setValue(values, "fp", xrayText(tlsSettings["fingerprint"]))
		}
		link = xrayTunnelLink("masque", outbound, key, endpoint, values)
	} else {
		values := url.Values{"protocol": {"connect-ip"}, "version": {"3"}}
		setValue(values, "user", xrayText(masque["user"]))
		setValue(values, "pass", xrayText(masque["pass"]))
		setValue(values, "path", xrayText(masque["path"]))
		setValue(values, "host", xrayText(masque["host"]))
		if headers, _ := masque["headers"].(map[string]any); len(headers) > 0 {
			if content, err := json.Marshal(headers); err == nil {
				values.Set("headers", string(content))
			}
		}
		setValue(values, "sni", serverName)
		setValue(values, "pcs", xrayText(tlsSettings["pinnedPeerCertSha256"]))
		if insecure, _ := tlsSettings["allowInsecure"].(bool); insecure {
			values.Set("insecure", "1")
		}
		if http2 {
			values.Set("version", "2")
			setValue(values, "fp", xrayText(tlsSettings["fingerprint"]))
		}
		link = xrayTunnelLink("masque", outbound, "", endpoint, values)
	}
	if http2 {
		link = withKnockerMasks(link, outbound)
	}
	return link
}

// xrayDERKey is a key in base64, from that or from PEM.
func xrayDERKey(value any) string {
	text, _ := value.(string)
	if block, _ := pem.Decode([]byte(text)); block != nil {
		return base64.StdEncoding.EncodeToString(block.Bytes)
	}
	return strings.TrimSpace(text)
}

func xrayTunnelLink(scheme string, outbound map[string]any, key, endpoint string, values url.Values) string {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" || port == "" {
		return ""
	}
	settings, _ := outbound["settings"].(map[string]any)
	for _, field := range knockerFields {
		setValue(values, field, xrayText(settings[field]))
	}
	if masks := xrayFinalMask(outbound); len(masks) > 0 {
		if content, err := json.Marshal(masks); err == nil {
			values.Set("fm", string(content))
		}
	}
	tag, _ := outbound["tag"].(string)
	user := ""
	if key != "" {
		user = url.QueryEscape(key) + "@"
	}
	return scheme + "://" + user + net.JoinHostPort(host, port) + "?" + values.Encode() + "#" + url.PathEscape(tag)
}

func setValue(values url.Values, name, value string) {
	if value != "" {
		values.Set(name, value)
	}
}

// xrayText is a text or a number of the JSON as a text.
func xrayText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case float64:
		return strconv.FormatInt(int64(value), 10)
	case json.Number:
		return value.String()
	}
	return ""
}

// xrayWireGuardKey is a key in the form links have, from any that Xray reads: 64 hex digits, base64 or its URL form.
func xrayWireGuardKey(value any) string {
	text, _ := value.(string)
	if len(text) == 64 {
		if key, err := hex.DecodeString(text); err == nil {
			return base64.StdEncoding.EncodeToString(key)
		}
	}
	text = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimRight(strings.TrimSpace(text), "="))
	if key, err := base64.RawStdEncoding.DecodeString(text); err == nil && len(key) == 32 {
		return base64.StdEncoding.EncodeToString(key)
	}
	return ""
}

// xrayReserved is the three bytes as "1,2,3", from a list of numbers or base64.
func xrayReserved(value any) string {
	var parts []string
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			parts = append(parts, xrayText(item))
		}
	case string:
		bytes, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return value
		}
		for _, item := range bytes {
			parts = append(parts, strconv.Itoa(int(item)))
		}
	}
	return strings.Join(parts, ",")
}
