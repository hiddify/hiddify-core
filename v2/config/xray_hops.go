package config

import (
	"net/url"
	"strings"
)

// An Xray outbound connects through another one by its proxySettings.tag or its sockopt.dialerProxy. A
// share link has no field for it, so its hops are written behind its link as a chain ("link -> hop"),
// which ray2sing reads.

const (
	xrayHopLeft     = "a proxy it connects through could not be read"
	xrayHopMissing  = "the proxy it connects through was not found"
	xrayHopLoop     = "it connects through itself"
	xrayHopDownload = "its download connects through another proxy"
	xrayHopTooMany  = "it connects through too many proxies"
)

// maxXrayHops bounds the hops of one outbound: each is written behind its link again, so a chain through
// all of a config's outbounds would make the square of their number.
const maxXrayHops = 8

// xrayHops returns the proxies outbound connects through, the nearest first, or why they can not be
// used: without them it would connect another way than the config says, such as straight from the
// user's address. byTag are the outbounds of its config. A freedom outbound on the way (often there
// for its fragments) is no proxy, and is passed.
func xrayHops(byTag map[string]map[string]any, outbound map[string]any) (hops []map[string]any, reason string) {
	hops, reason = xrayFollowHops(byTag, outbound, xrayHopTag(outbound))
	if reason != "" {
		return nil, reason
	}
	// an XHTTP download may name a hop of its own, also that of a hop; the link has one way for both
	for i, dialer := range append([]map[string]any{outbound}, hops...) {
		download, reason := xrayFollowHops(byTag, dialer, xrayDownloadHopTag(dialer))
		if reason != "" {
			return nil, reason
		}
		if len(download) > 0 && (i == len(hops) || download[0]["tag"] != hops[i]["tag"]) {
			return nil, xrayHopDownload
		}
	}
	return hops, ""
}

func xrayFollowHops(byTag map[string]map[string]any, outbound map[string]any, tag string) (hops []map[string]any, reason string) {
	own, _ := outbound["tag"].(string)
	for seen := map[string]bool{own: own != ""}; tag != ""; {
		if seen[tag] {
			return nil, xrayHopLoop
		}
		seen[tag] = true
		hop, found := byTag[tag]
		if !found {
			return nil, xrayHopMissing
		}
		switch protocol, _ := hop["protocol"].(string); {
		case xrayShareProtocols[protocol]:
			if hops = append(hops, hop); len(hops) > maxXrayHops {
				return nil, xrayHopTooMany
			}
		case protocol != "freedom" && protocol != "direct":
			return nil, xrayHopLeft
		}
		tag = xrayHopTag(hop)
	}
	return hops, ""
}

// xrayHopTag returns the tag of the outbound that outbound connects through, or "". Xray looks at
// proxySettings first.
func xrayHopTag(outbound map[string]any) string {
	proxySettings, _ := outbound["proxySettings"].(map[string]any)
	if tag, _ := proxySettings["tag"].(string); tag != "" {
		return tag
	}
	stream, _ := outbound["streamSettings"].(map[string]any)
	return xrayDialerProxy(stream)
}

func xrayDownloadHopTag(outbound map[string]any) string {
	stream, _ := outbound["streamSettings"].(map[string]any)
	for _, key := range []string{"xhttpSettings", "splithttpSettings"} {
		settings, _ := stream[key].(map[string]any)
		extra, _ := settings["extra"].(map[string]any)
		for _, place := range []map[string]any{extra, settings} {
			download, _ := place["downloadSettings"].(map[string]any)
			if tag := xrayDialerProxy(download); tag != "" {
				return tag
			}
		}
	}
	return ""
}

func xrayDialerProxy(stream map[string]any) string {
	sockopt, _ := stream["sockopt"].(map[string]any)
	tag, _ := sockopt["dialerProxy"].(string)
	return tag
}

// xrayChain returns what follows the link of an outbound with these hops: " -> " and the link of each,
// hidden, as the hop is a proxy of its own beside it. byTag are the outbounds of the config.
// ok is false when a hop has no link.
func xrayChain(byTag map[string]map[string]any, hops []map[string]any) (chain string, ok bool) {
	for _, hop := range hops {
		link := withKnockerFakeHost(xrayOutboundShareLink(hop), byTag, hop)
		if link == "" {
			return "", false
		}
		connection, _, _ := strings.Cut(link, "#")
		tag, _ := hop["tag"].(string)
		link = xrayLinkForRay2sing(connection + "#" + (&url.URL{Fragment: tag + " §hide§"}).EscapedFragment())
		if link == "" {
			return "", false
		}
		chain += " -> " + link
	}
	return chain, true
}

func xrayLinkForRay2sing(link string) string {
	if strings.HasPrefix(link, "vmess://") {
		return vmessURIToV2rayN(link)
	}
	return link
}
