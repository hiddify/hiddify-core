package panel

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// place is an address the servers are reached at, with the mark their names get there.
type place struct {
	host, mark string
	local      bool
}

// places are where the user finds the servers: where it came from first, and the other side, so
// that one subscription works at home and away.
func (v *visit) places() []place {
	places := []place{{host: v.host, local: isLocalHost(v.host)}}
	if v.page.Internet {
		other := v.page.Address()
		if places[0].local {
			other = v.page.Host
		}
		if other != "" && other != v.host {
			places = append(places, place{host: other, local: isLocalHost(other)})
		}
		for i := range places {
			places[i].mark = map[bool]string{true: " 🏠", false: " 🌐"}[places[i].local]
		}
	}
	return places
}

// config is every server as sing-box JSON, for the Hiddify app: IKEv2 has no link.
func (v *visit) config() []byte {
	p, certs := v.page, &v.page.Certificates
	var outbounds, endpoints []map[string]any
	for _, at := range v.places() {
		server := func(kind, name string, port uint16, options map[string]any) map[string]any {
			options["type"], options["tag"] = kind, name+at.mark
			options["server"], options["server_port"] = at.host, port
			return options
		}
		if p.Hysteria2Port > 0 {
			pin, _ := hex.DecodeString(certs.Hysteria2Pin)
			outbounds = append(outbounds, server("hysteria2", "Hysteria2", p.Hysteria2Port, map[string]any{
				"password": v.user.Password,
				"tls": map[string]any{
					"enabled": true, "server_name": "hiddify.panel", "alpn": []string{"h3"},
					// self-signed: the pin accepts that one certificate
					"insecure": true, "certificate_sha256": []string{base64.StdEncoding.EncodeToString(pin)},
				},
			}))
		}
		if p.VLESSPort > 0 {
			outbounds = append(outbounds, server("vless", "VLESS", p.VLESSPort, map[string]any{
				"uuid": certs.UUID(v.user), "encryption": certs.VLESSEncryption(),
			}))
		}
		if p.ShadowsocksPort > 0 {
			outbounds = append(outbounds, server("shadowsocks", "Shadowsocks", p.ShadowsocksPort, map[string]any{
				"method": ShadowsocksMethod, "password": certs.shadowsocksPassword(v.user),
			}))
		}
		if p.ProxyPort > 0 && at.local {
			outbounds = append(outbounds, server("socks", "SOCKS", p.ProxyPort, map[string]any{
				"version": "5", "username": v.user.Name, "password": certs.SOCKSPassword(v.user),
			}))
		}
		if p.IKEv2 {
			endpoint := server("ikev2-client", "IKEv2", 500, map[string]any{
				"remote_id": at.host, "username": v.user.Name, "password": v.user.Password,
				"certificate": []string{certs.CA}, "on_demand": true,
			})
			endpoints = append(endpoints, endpoint)
		}
	}
	config := map[string]any{"outbounds": outbounds}
	if len(endpoints) > 0 {
		config["endpoints"] = endpoints
	}
	content, _ := json.MarshalIndent(config, "", "  ") // maps of strings and numbers only
	return content
}

func (c *Certificates) shadowsocksPassword(user User) string {
	return c.ShadowsocksKey(User{}) + ":" + c.ShadowsocksKey(user)
}

// links are the servers as share links, for other apps.
func (v *visit) links() []string {
	p, certs := v.page, &v.page.Certificates
	var links []string
	for _, at := range v.places() {
		add := func(scheme string, login *url.Userinfo, port uint16, name string, query ...string) {
			link := url.URL{
				Scheme: scheme, User: login, Host: net.JoinHostPort(at.host, strconv.Itoa(int(port))),
				RawQuery: strings.Join(query, "&"), Fragment: name + at.mark,
			}
			links = append(links, link.String())
		}
		if p.Hysteria2Port > 0 {
			// "insecure" as the certificate is self-signed; the pin accepts that certificate only
			add("hysteria2", url.User(v.user.Password), p.Hysteria2Port, "Hysteria2",
				"insecure=1", "sni=hiddify.panel", "pinSHA256="+certs.Hysteria2Pin)
		}
		if p.VLESSPort > 0 {
			add("vless", url.User(certs.UUID(v.user)), p.VLESSPort, "VLESS",
				"type=tcp", "security=none", "encryption="+url.QueryEscape(certs.VLESSEncryption()))
		}
		if p.ShadowsocksPort > 0 {
			add("ss", url.UserPassword(ShadowsocksMethod, certs.shadowsocksPassword(v.user)), p.ShadowsocksPort, "Shadowsocks")
		}
		if p.ProxyPort > 0 && at.local {
			links = append(links, v.socksLink(at))
		}
	}
	return links
}

func (v *visit) socksLink(at place) string {
	link := url.URL{
		Scheme: "socks5", User: url.UserPassword(v.user.Name, v.page.Certificates.SOCKSPassword(v.user)),
		Host: net.JoinHostPort(at.host, strconv.Itoa(int(v.page.ProxyPort))), Fragment: "SOCKS" + at.mark,
	}
	return link.String()
}
