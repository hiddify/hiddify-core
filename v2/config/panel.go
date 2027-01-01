package config

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/auth"
	"github.com/sagernet/sing/common/json/badoption"

	"github.com/hiddify/hiddify-core/v2/panel"
)

// The panel's servers beside the LAN sharing port; the hidden mark keeps the IKEv2 one, an
// endpoint, out of the app's lists.
const (
	InboundPanelHysteria2Tag   = panel.InboundPrefix + "hysteria2"
	InboundPanelVLESSTag       = panel.InboundPrefix + "vless"
	InboundPanelShadowsocksTag = panel.InboundPrefix + "shadowsocks"
	EndpointPanelIKEv2Tag      = panel.InboundPrefix + "ikev2 §hide§"
)

// PanelOptions are the users this device shares its connection with and the servers they use, while
// it is shared (AllowConnectionFromLAN). Each user has a name and a password. They also enter the
// LAN sharing port, beside the one password everyone may share (ProxySecret).
//
// The app keeps the users in the core (panel.Users) and sends them here, so a privileged engine and
// a start without the app have them too.
type PanelOptions struct {
	Users []panel.User `json:"users,omitempty"`
	// NoProxy leaves the LAN sharing port, SOCKS5 and HTTP, closed.
	NoProxy bool `json:"no-proxy,omitempty"`
	// The ports of the encrypted servers; 0 for a server that is off.
	Hysteria2Port   uint16 `json:"hysteria2-port,omitempty"`
	VLESSPort       uint16 `json:"vless-port,omitempty"`
	ShadowsocksPort uint16 `json:"shadowsocks-port,omitempty"`
	// IKEv2 serves the VPN client built into the devices, on UDP 500 and 4500.
	IKEv2 bool `json:"ikev2,omitempty"`
	// PagePort serves each user's share page; 0 for panel.DefaultPagePort.
	PagePort uint16 `json:"page-port,omitempty"`
	// Internet lets the users reach the encrypted servers from the internet as well. The plain proxy
	// never leaves the local network.
	Internet bool `json:"internet,omitempty"`
	// Host is the address or name those users connect to.
	Host string `json:"host,omitempty"`
	// Keys are those of the app's core (panel.Keys), so that the links and passwords people have stay good in every mode.
	Keys string `json:"keys,omitempty"`
	// Certificates is what the core puts in for the servers; without it only the plain proxy opens.
	// Its IKEv2 part is empty where that server's ports need rights the core has not.
	Certificates *panel.Certificates `json:"-"`
}

// PanelActive says whether there are users to serve.
func (h *HiddifyOptions) PanelActive() bool {
	return h.AllowConnectionFromLAN && len(h.Panel.Users) > 0
}

// sharedUsers are the users of the LAN sharing port: the shared password's, and the panel's, each with a password that is
// good for this port only, as it goes over the network in the clear.
func sharedUsers(hopt *HiddifyOptions) []auth.User {
	users := secretUsers(hopt.ProxySecret)
	if certs := hopt.Panel.Certificates; certs != nil {
		for _, user := range hopt.Panel.Users {
			users = append(users, auth.User{Username: user.Name, Password: certs.SOCKSPassword(user)})
		}
	}
	return users
}

// addPanel adds the encrypted servers. A server without users would be open to everybody, so there
// is none then.
func addPanel(options *option.Options, hopt *HiddifyOptions) error {
	if !hopt.PanelActive() {
		return nil
	}
	settings, certs := hopt.Panel, hopt.Panel.Certificates
	if err := panel.Validate(settings.Users); err != nil {
		return err
	}
	if certs == nil {
		return nil
	}
	if err := checkPanelPorts(hopt); err != nil {
		return err
	}
	every := netip.MustParseAddr("0.0.0.0")
	if shouldEnableIPv6() {
		every = netip.MustParseAddr("::")
	}
	listen := func(port uint16) option.ListenOptions {
		addr := badoption.Addr(every)
		return option.ListenOptions{Listen: &addr, ListenPort: port, PrivateSourceOnly: !settings.Internet}
	}
	add := func(kind, tag string, inbound any) {
		options.Inbounds = append(options.Inbounds, option.Inbound{Type: kind, Tag: tag, Options: inbound})
	}
	if settings.Hysteria2Port > 0 {
		var users []option.Hysteria2User
		for _, user := range settings.Users {
			users = append(users, option.Hysteria2User{Name: user.Name, Password: user.Password})
		}
		add(C.TypeHysteria2, InboundPanelHysteria2Tag, &option.Hysteria2InboundOptions{
			ListenOptions: listen(settings.Hysteria2Port),
			Users:         users,
			InboundTLSOptionsContainer: option.InboundTLSOptionsContainer{TLS: &option.InboundTLSOptions{
				Enabled:     true,
				ALPN:        badoption.Listable[string]{"h3"},
				Certificate: badoption.Listable[string]{certs.Hysteria2Cert},
				Key:         badoption.Listable[string]{certs.Hysteria2Key},
			}},
		})
	}
	if settings.VLESSPort > 0 {
		var users []option.VLESSUser
		for _, user := range settings.Users {
			users = append(users, option.VLESSUser{Name: user.Name, UUID: certs.UUID(user)})
		}
		add(C.TypeVLESS, InboundPanelVLESSTag, &option.VLESSInboundOptions{
			ListenOptions: listen(settings.VLESSPort), Users: users, Decryption: certs.VLESSDecryption(),
		})
	}
	if settings.ShadowsocksPort > 0 {
		var users []option.ShadowsocksUser
		for _, user := range settings.Users {
			users = append(users, option.ShadowsocksUser{Name: user.Name, Password: certs.ShadowsocksKey(user)})
		}
		add(C.TypeShadowsocks, InboundPanelShadowsocksTag, &option.ShadowsocksInboundOptions{
			ListenOptions: listen(settings.ShadowsocksPort), Users: users,
			Method: panel.ShadowsocksMethod, Password: certs.ShadowsocksKey(panel.User{}),
		})
	}
	if settings.IKEv2 && certs.IKEv2Cert != "" {
		allowed, err := lanSharingAllowedPrefixes(hopt.LanSharingAllowedIPs)
		if err != nil {
			return err
		}
		ikev2Listen := listen(0)
		if !settings.Internet && len(allowed) > 0 {
			// in the tunnel a client has another address: the rules can not tell where it is (lanSharingGuardRules)
			ikev2Listen.AllowedSourceIPs = (*badoption.Listable[netip.Prefix])(&allowed)
		}
		var users []option.VPNServerUser
		for _, user := range settings.Users {
			users = append(users, option.VPNServerUser{Username: user.Name, Password: user.Password})
		}
		options.Endpoints = append(options.Endpoints, option.Endpoint{
			Type: C.TypeIKEv2Server,
			Tag:  EndpointPanelIKEv2Tag,
			Options: &option.IKEv2ServerEndpointOptions{
				ListenOptions: ikev2Listen,
				Certificate:   badoption.Listable[string]{certs.IKEv2Cert},
				Key:           badoption.Listable[string]{certs.IKEv2Key},
				Users:         users,
				Address:       badoption.Listable[netip.Prefix]{netip.MustParsePrefix("10.79.47.1/24")},
				// port 53 is answered by the core's DNS, whatever the address
				DNS: badoption.Listable[netip.Addr]{netip.MustParseAddr("1.1.1.1")},
			},
		})
	}
	return nil
}

// checkPanelPorts says which port two of this device's servers would share: the start would fail with the words of the
// system, which name neither.
func checkPanelPorts(hopt *HiddifyOptions) error {
	settings := hopt.Panel
	page := settings.PagePort
	if page == 0 {
		page = panel.DefaultPagePort
	}
	taken := map[uint16]string{}
	for _, server := range []struct {
		name string
		port uint16
	}{
		{"this device's proxy", hopt.MixedPort}, {"the connection sharing", hopt.LanSharingPort},
		{"the share pages", page}, {"VLESS", settings.VLESSPort}, {"Shadowsocks", settings.ShadowsocksPort},
	} {
		other, used := taken[server.port]
		if server.port == 0 || used && server.name == "the connection sharing" { // it may be one with the proxy
			continue
		}
		if used {
			return fmt.Errorf("sharing: %s and %s have the same port, %d", other, server.name, server.port)
		}
		taken[server.port] = server.name
	}
	return nil
}

// panelInbounds are the tags of the encrypted servers that are inbounds.
func panelInbounds(options *option.Options) badoption.Listable[string] {
	var tags badoption.Listable[string]
	for _, inbound := range options.Inbounds {
		switch inbound.Tag {
		case InboundPanelHysteria2Tag, InboundPanelVLESSTag, InboundPanelShadowsocksTag:
			tags = append(tags, inbound.Tag)
		}
	}
	return tags
}

// panelGuardRules keep the users out of this device's own local services, and those outside the
// local network out of the network's other devices, or, unless they may come from the internet, out
// altogether: the listeners refuse only their TCP connections.
func panelGuardRules(options *option.Options, hopt *HiddifyOptions) []option.Rule {
	tags := panelInbounds(options)
	var vpn badoption.Listable[string]
	for _, endpoint := range options.Endpoints {
		if endpoint.Tag == EndpointPanelIKEv2Tag {
			vpn = badoption.Listable[string]{endpoint.Tag}
		}
	}
	encrypted := append(append(badoption.Listable[string]{}, tags...), vpn...)
	all := slices.Clone(encrypted)
	// the plain proxy, unless this device uses the same port itself
	if hopt.LanSharingPort != hopt.MixedPort {
		for _, inbound := range options.Inbounds {
			if strings.HasPrefix(inbound.Tag, InboundLanSharingTag) {
				all = append(all, inbound.Tag)
			}
		}
	}
	if len(all) == 0 {
		return nil
	}
	reject := option.RuleAction{
		Action:        C.RuleActionTypeReject,
		RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
	}
	rule := func(conditions option.RawDefaultRule) option.Rule {
		return option.Rule{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: conditions, RuleAction: reject}}
	}
	// outside rejects what comes to the inbounds from a public address and meets the condition
	outside := func(condition option.RawDefaultRule) option.Rule {
		condition.Inbound = tags
		return option.Rule{Type: C.RuleTypeLogical, LogicalOptions: option.LogicalRule{
			RawLogicalRule: option.RawLogicalRule{Mode: C.LogicalTypeAnd, Rules: []option.Rule{
				{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: condition}},
				{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{SourceIPIsPrivate: true, Invert: true}}},
			}},
			RuleAction: reject,
		}}
	}
	loopback := append(loopbackPrefixes(), netip.MustParsePrefix("0.0.0.0/32"), netip.MustParsePrefix("::/128"))
	// a name is looked up first: one that points to this device or the network would pass the rules on
	// addresses, and is dialed only after them. The remote DNS answers, never with a fake address
	rules := []option.Rule{{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{
		RawDefaultRule: option.RawDefaultRule{Inbound: encrypted},
		RuleAction: option.RuleAction{Action: C.RuleActionTypeResolve, ResolveOptions: option.RouteActionResolve{
			Server:   DNSMultiRemoteTag,
			Strategy: clientDNSStrategy(option.DomainStrategy(C.DomainStrategyAsIS), hopt.IPv6Mode),
		}},
	}}}
	if len(encrypted) == 0 {
		rules = nil
	}
	rules = append(rules,
		rule(option.RawDefaultRule{Inbound: all, IPCIDR: prefixList(loopback)}),
		rule(option.RawDefaultRule{Inbound: all, Domain: badoption.Listable[string]{"localhost"}}),
	)
	if len(tags) > 0 {
		rules = append(rules, outside(option.RawDefaultRule{IPIsPrivate: hopt.Panel.Internet}))
	}
	if len(vpn) > 0 && hopt.Panel.Internet {
		// the source of a VPN client is its tunnel address: where it is can not be told
		rules = append(rules, rule(option.RawDefaultRule{Inbound: vpn, IPIsPrivate: true}))
	}
	return rules
}
