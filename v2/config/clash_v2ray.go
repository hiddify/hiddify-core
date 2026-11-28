package config

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/xmdhs/clash2singbox/convert"
	clash2singmodel "github.com/xmdhs/clash2singbox/model"
	"github.com/xmdhs/clash2singbox/model/clash"
	"gopkg.in/yaml.v3"
)

// clashXHTTPFields are the keys of Clash.Meta's "xhttp-opts" that have a field of the same name in
// sing-box's XHTTP transport, with "-" for "_".
var clashXHTTPFields = map[string]bool{
	"path": true, "host": true, "headers": true, "no-grpc-header": true,
	"x-padding-bytes": true, "x-padding-obfs-mode": true, "x-padding-key": true, "x-padding-header": true,
	"x-padding-placement": true, "x-padding-method": true, "uplink-http-method": true,
	"session-placement": true, "session-key": true, "seq-placement": true, "seq-key": true,
	"uplink-data-placement": true, "uplink-data-key": true, "uplink-chunk-size": true,
	"sc-max-each-post-bytes": true, "sc-min-posts-interval-ms": true,
}

// clashXmuxFields are the keys of Clash.Meta's "reuse-settings", sing-box's "xmux".
var clashXmuxFields = map[string]bool{
	"max-concurrency": true, "max-connections": true, "c-max-reuse-times": true,
	"h-max-request-times": true, "h-max-reusable-secs": true, "h-keep-alive-period": true,
}

// clashDownloadProxyFields are the keys of Clash.Meta's "download-settings" that say where and how
// the download connects; each one missing is the proxy's own.
var clashDownloadProxyFields = []string{
	"server", "port", "tls", "alpn", "skip-cert-verify", "servername", "client-fingerprint", "reality-opts",
	"fingerprint", "certificate", "private-key", "ech-opts",
}

// addClashV2RayFields adds what clash2singbox drops from Clash.Meta VLESS and VMess proxies to
// their outbounds in output:
//   - VLESS "encryption" and the XHTTP transport ("network: xhttp" with "xhttp-opts"). Without them
//     such a proxy became plain VLESS over TCP, which its server refuses.
//   - HTTP/1.1 for "network: http". In Clash.Meta, as in Xray's TCP "http" header, it is HTTP/1.1
//     over the TCP or TLS connection; sing-box's HTTP transport speaks HTTP/2 over TLS unless told
//     otherwise, which such a server does not understand.
func addClashV2RayFields(content []byte, clashObj clash.Clash, output []byte) ([]byte, error) {
	var raw struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(content, &raw); err != nil {
		return output, nil
	}
	fields := map[string]map[string]any{}     // outbound tag → its added fields
	transports := map[string]map[string]any{} // outbound tag → fields added to its transport
	for i, proxy := range raw.Proxies {
		if i >= len(clashObj.Proxies) || (proxy["type"] != "vless" && proxy["type"] != "vmess") {
			continue
		}
		name := clashObj.Proxies[i].Name
		switch proxy["network"] {
		case "http":
			transports[name] = map[string]any{"version": 1}
		case "xhttp":
			if proxy["type"] != "vless" {
				fmt.Printf("[ClashParser] %s: xhttp is supported for VLESS only\n", name)
				break
			}
			transport, err := clashXHTTPTransport(name, proxy)
			if err != nil {
				return nil, err
			}
			fields[name] = map[string]any{"transport": transport}
		}
		if encryption, _ := proxy["encryption"].(string); proxy["type"] == "vless" && encryption != "" && encryption != "none" {
			if fields[name] == nil {
				fields[name] = map[string]any{}
			}
			fields[name]["encryption"] = encryption
		}
	}
	if len(fields) == 0 && len(transports) == 0 {
		return output, nil
	}
	var config map[string]any
	if err := json.Unmarshal(output, &config); err != nil {
		return nil, err
	}
	outbounds, _ := config["outbounds"].([]any)
	for _, item := range outbounds {
		outbound, isObject := item.(map[string]any)
		if !isObject {
			continue
		}
		tag, _ := outbound["tag"].(string)
		for key, value := range fields[tag] {
			outbound[key] = value
		}
		if transport, isObject := outbound["transport"].(map[string]any); isObject {
			for key, value := range transports[tag] {
				transport[key] = value
			}
		}
	}
	return json.Marshal(config)
}

// clashXHTTPTransport converts a Clash.Meta VLESS proxy's "xhttp-opts" to a sing-box XHTTP transport.
func clashXHTTPTransport(name string, proxy map[string]any) (map[string]any, error) {
	opts, _ := proxy["xhttp-opts"].(map[string]any)
	transport := clashXHTTPBase(name, opts)
	transport["type"] = "xhttp"
	if mode, _ := opts["mode"].(string); mode != "" {
		transport["mode"] = mode
	}
	settings, ok := opts["download-settings"].(map[string]any)
	if !ok {
		return transport, nil
	}
	// The download is the upload's request, at the address and with the TLS of the proxy, each
	// changed by what download-settings has.
	download := clashXHTTPBase(name, opts)
	for key, value := range clashXHTTPBase(name, settings) {
		download[key] = value
	}
	downloadProxy := map[string]any{}
	for _, key := range []string{"name", "type", "uuid"} {
		downloadProxy[key] = proxy[key]
	}
	for _, key := range clashDownloadProxyFields {
		if value, ok := settings[key]; ok {
			downloadProxy[key] = value
		} else if value, ok := proxy[key]; ok {
			downloadProxy[key] = value
		}
	}
	server, err := clashServerAndTLS(downloadProxy)
	if err != nil {
		return nil, fmt.Errorf("%s: xhttp download-settings: %w", name, err)
	}
	for key, value := range server {
		download[key] = value
	}
	transport["download"] = download
	return transport, nil
}

// clashXHTTPBase converts the request fields of an "xhttp-opts" or "download-settings".
func clashXHTTPBase(name string, opts map[string]any) map[string]any {
	base := map[string]any{}
	for key, value := range opts {
		switch {
		case clashXHTTPFields[key]:
			base[strings.ReplaceAll(key, "-", "_")] = clashXHTTPValue(key, value)
		case key == "reuse-settings":
			settings, _ := value.(map[string]any)
			xmux := map[string]any{}
			for key, value := range settings {
				if clashXmuxFields[key] {
					xmux[strings.ReplaceAll(key, "-", "_")] = clashXHTTPValue(key, value)
				}
			}
			base["xmux"] = xmux
		case key == "mode" || key == "download-settings" || slices.Contains(clashDownloadProxyFields, key):
		default:
			fmt.Printf("[ClashParser] %s: xhttp option %q is not supported\n", name, key)
		}
	}
	return base
}

// clashXHTTPValue converts a value to what sing-box reads: headers as text, and the counts that
// sing-box takes only as numbers ("uplink-chunk-size", "h-keep-alive-period") from text.
func clashXHTTPValue(key string, value any) any {
	switch key {
	case "headers":
		headers := map[string]string{}
		if values, ok := value.(map[string]any); ok {
			for name, value := range values {
				headers[name] = fmt.Sprint(value)
			}
		}
		return headers
	case "uplink-chunk-size", "h-keep-alive-period":
		if text, ok := value.(string); ok {
			if number, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err == nil {
				return number
			}
		}
	}
	return value
}

// clashServerAndTLS converts a Clash proxy with clash2singbox and returns its "server",
// "server_port" and "tls".
func clashServerAndTLS(proxy map[string]any) (map[string]any, error) {
	content, err := yaml.Marshal(map[string]any{"proxies": []any{proxy}})
	if err != nil {
		return nil, err
	}
	clashObj := clash.Clash{}
	if err := yaml.Unmarshal(content, &clashObj); err != nil {
		return nil, err
	}
	converted, _, err := convert.Clash2sing(clashObj, clash2singmodel.SINGLATEST)
	if err != nil {
		return nil, err
	}
	if len(converted) != 1 {
		return nil, fmt.Errorf("no server")
	}
	content, err = json.Marshal(converted[0])
	if err != nil {
		return nil, err
	}
	var outbound map[string]any
	if err := json.Unmarshal(content, &outbound); err != nil {
		return nil, err
	}
	server := map[string]any{}
	for _, key := range []string{"server", "server_port", "tls"} {
		if value, ok := outbound[key]; ok {
			server[key] = value
		}
	}
	return server, nil
}
