package config

import (
	"encoding/hex"
	"encoding/json"
	"net"
	"strings"

	"github.com/hiddify/ray2sing/ray2sing"
)

// addClashTLSFields adds what clash2singbox drops from the TLS of Clash.Meta proxies to their outbounds in
// output, see setClashTLS.
func addClashTLSFields(proxies []clashProxy, output []byte) ([]byte, error) {
	byName := map[string]map[string]any{}
	for _, item := range proxies {
		byName[item.Name] = item.raw
	}
	var config map[string]any
	if err := json.Unmarshal(output, &config); err != nil {
		return nil, err
	}
	outbounds, _ := config["outbounds"].([]any)
	for _, item := range outbounds {
		if outbound, isObject := item.(map[string]any); isObject {
			if tag, _ := outbound["tag"].(string); byName[tag] != nil {
				setClashTLS(byName[tag], outbound)
			}
		}
	}
	return json.Marshal(config)
}

// setClashTLS sets, in the TLS of outbound, which clash2singbox made of proxy:
//   - "fingerprint", the SHA-256 of the server's certificate. In Clash.Meta it is the whole check, with
//     skip-cert-verify too, and in the engine; without it such a proxy took any server;
//   - "ech-opts";
//   - the server name of VMess and VLESS over WebSocket without one: Clash.Meta takes the Host header, which
//     has the domain when the server is the address of a CDN.
func setClashTLS(proxy, outbound map[string]any) {
	tls, _ := outbound["tls"].(map[string]any)
	if enabled, _ := tls["enabled"].(bool); !enabled {
		return
	}
	fingerprint := strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(clashText(proxy["fingerprint"])))
	if hash, err := hex.DecodeString(fingerprint); err == nil && len(hash) == 32 {
		tls["certificate_sha256"] = [][]byte{hash}
		delete(tls, "certificate") // the engine takes one of the two
	}
	if ech, ok := proxy["ech-opts"].(map[string]any); ok && ech["enable"] == true {
		tls["ech"] = ray2sing.ECHOptions(clashText(ech["config"]), clashText(ech["query-server-name"]))
	}
	if kind := proxy["type"]; (kind == "vmess" || kind == "vless") && proxy["network"] == "ws" &&
		clashText(proxy["servername"]) == "" && clashText(proxy["sni"]) == "" {
		if host := clashWebSocketHost(proxy); host != "" {
			tls["server_name"] = host
		}
	}
}

// clashWebSocketHost is the name in the Host header of a proxy's WebSocket, without a port.
func clashWebSocketHost(proxy map[string]any) string {
	opts, _ := proxy["ws-opts"].(map[string]any)
	for _, value := range []any{opts["headers"], proxy["ws-headers"]} {
		headers, _ := value.(map[string]any)
		for name, value := range headers {
			if strings.EqualFold(name, "host") {
				host := strings.TrimSpace(clashText(value))
				if name, _, err := net.SplitHostPort(host); err == nil {
					host = name
				}
				if host != "" {
					return host
				}
			}
		}
	}
	return ""
}
