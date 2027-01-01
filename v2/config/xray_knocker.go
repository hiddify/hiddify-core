package config

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// GFW-knocker's Xray-core has two settings of its own against SNI filters, which libxray's Xray-core does not
// know and drops: tlsSettings.sniSpoof, with the methods "ghost" and "decoy", and sockopt.tcpReset. They go into
// the link's fm= as the final masks that do the same: ghost, decoy222 and tcp-reset (hiddify-core#316).
// Its freedom outbounds have "fakehost2" for plain HTTP, the mask of the same name (hiddify-core#318).

var fmQuery = regexp.MustCompile(`([?&]fm=)([^&#]*)`)

// withKnockerMasks adds the masks of the outbound's sniSpoof and tcpReset to its link, after its other masks.
func withKnockerMasks(link string, outbound map[string]any) string {
	stream, _ := outbound["streamSettings"].(map[string]any)
	var masks []any
	if mask := knockerResetMask(stream); mask != nil {
		masks = append(masks, mask)
	}
	if mask := knockerSpoofMask(stream); mask != nil {
		masks = append(masks, mask)
	}
	return withTCPMasks(link, masks...)
}

// withTCPMasks adds tcp masks to the fm= of link, after the ones it has.
func withTCPMasks(link string, masks ...any) string {
	if link == "" || len(masks) == 0 {
		return link
	}
	finalMask := map[string]any{}
	match := fmQuery.FindStringSubmatchIndex(link)
	if match != nil {
		content, err := url.QueryUnescape(link[match[4]:match[5]])
		if err != nil || json.Unmarshal([]byte(content), &finalMask) != nil {
			return link // ray2sing tells what is wrong with it
		}
	}
	tcp, _ := finalMask["tcp"].([]any)
	finalMask["tcp"] = append(tcp, masks...)
	content, err := json.Marshal(finalMask)
	if err != nil {
		return link
	}
	if match != nil {
		return link[:match[4]] + url.QueryEscape(string(content)) + link[match[5]:]
	}
	return withQuery(link, "fm", string(content))
}

// withKnockerFakeHost adds the mask fakehost2 to the link of an outbound without TLS that dials through a freedom
// outbound whose fragment has "packets": "fakehost2": a filter then reads host1_domain as the Host of its HTTP
// requests (hiddify-core#318). The freedom outbound has no link, and its fragment was dropped. byTag are the
// outbounds of the config.
func withKnockerFakeHost(link string, byTag map[string]map[string]any, outbound map[string]any) string {
	stream, _ := outbound["streamSettings"].(map[string]any)
	if security, _ := stream["security"].(string); security != "" && !strings.EqualFold(security, "none") {
		return link // it changes nothing inside TLS
	}
	if protocol, _ := outbound["protocol"].(string); xrayTunnelProtocols[protocol] != nil {
		return link // nor in WireGuard and MASQUE
	}
	dialer := byTag[xrayHopTag(outbound)]
	if protocol, _ := dialer["protocol"].(string); protocol != "freedom" && protocol != "direct" {
		return link
	}
	settings, _ := dialer["settings"].(map[string]any)
	fragment, _ := settings["fragment"].(map[string]any)
	if packets, _ := fragment["packets"].(string); !strings.EqualFold(packets, "fakehost2") {
		return link
	}
	mask := map[string]any{} // what it lacks or has wrong is told by the mask
	for _, field := range []string{"host1_domain", "firstRequest"} {
		if value, has := fragment[field]; has {
			mask[field] = value
		}
	}
	return withTCPMasks(link, knockerMask("fakehost2", mask))
}

func knockerMask(maskType string, settings map[string]any) any {
	return map[string]any{"type": maskType, "settings": settings}
}

// knockerResetMask is the tcp-reset mask of sockopt.tcpReset, whose settings are the same, or nil.
func knockerResetMask(stream map[string]any) any {
	sockopt, _ := stream["sockopt"].(map[string]any)
	reset, isSet := sockopt["tcpReset"].(map[string]any)
	if !isSet {
		return nil
	}
	return knockerMask("tcp-reset", reset)
}

// knockerSpoofMask is the mask of tlsSettings.sniSpoof, or nil. As in that Xray-core, it is for TLS over TCP.
func knockerSpoofMask(stream map[string]any) any {
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	spoof, isSet := tlsSettings["sniSpoof"].(map[string]any)
	security, _ := stream["security"].(string)
	if !isSet || !strings.EqualFold(security, "tls") {
		return nil
	}
	if alpn := xrayStrings(tlsSettings["alpn"]); len(alpn) == 1 && strings.TrimSpace(alpn[0]) == "h3" {
		return nil
	}
	method, _ := spoof["method"].(string)
	if !strings.EqualFold(method, "decoy") {
		settings := map[string]any{}
		for _, field := range []string{"sni", "delay", "strict"} {
			if value, has := spoof[field]; has {
				settings[field] = value
			}
		}
		if method != "" && !strings.EqualFold(method, "ghost") {
			settings["method"] = method // a newer one, which the mask refuses: the proxy then tells it
		}
		return knockerMask("ghost", settings)
	}
	// decoy222 has one name, and measures the distance and picks the pause and the fingerprint itself
	name := "" // which the mask refuses
	if names := xrayStrings(spoof["sni"]); len(names) > 0 {
		name = strings.TrimSpace(names[0])
	}
	mode := "hello."
	if strict, _ := spoof["strict"].(bool); strict {
		mode = "strict." + mode
	}
	drop := "auto"
	switch ttl := spoof["ttl"].(type) {
	case float64:
		drop = strconv.Itoa(int(ttl))
	case string:
		if ttl != "" {
			drop = strings.ToLower(ttl)
		}
	}
	return knockerMask("decoy222", map[string]any{"mode": mode + drop + "." + name})
}
