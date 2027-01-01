package config

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"

	"github.com/hiddify/hiddify-core/v2/panel"
)

// lanFacingInbounds are the tags of the inbounds the local network reaches while the VPN is
// shared: the LAN sharing port, and the transparent ports, which then listen on every address.
// This device's own loopback ports and the TUN are not among them.
func lanFacingInbounds(inbounds []option.Inbound, hopt *HiddifyOptions) []string {
	if !hopt.AllowConnectionFromLAN {
		return nil
	}
	var tags []string
	for _, inbound := range inbounds {
		tag := inbound.Tag
		switch {
		case strings.HasPrefix(tag, InboundLanSharingTag),
			strings.HasPrefix(tag, panel.InboundPrefix) && !hopt.Panel.Internet:
			tags = append(tags, tag)
		case strings.HasPrefix(tag, InboundTProxy), strings.HasPrefix(tag, InboundRedirect), strings.HasPrefix(tag, InboundDirectTag):
			if strings.HasSuffix(tag, "0.0.0.0") || strings.HasSuffix(tag, "::") {
				tags = append(tags, tag)
			}
		}
	}
	return tags
}

// lanSharingAllowedPrefixes parses the addresses that may use the shared ports: an IP is that one
// address, a CIDR its network. This device's own loopback is always allowed.
func lanSharingAllowedPrefixes(entries []string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("lan-sharing-allowed-ips: %q is not an IP address or a CIDR range", entry)
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
	}
	if len(prefixes) == 0 {
		return nil, nil
	}
	return append(prefixes, loopbackPrefixes()...), nil
}

// loopbackPrefixes are this device's own addresses, which never come from the local network. With
// the LAN sharing port equal to the mixed port, this device's own apps and the system proxy reach
// the shared listener from them.
func loopbackPrefixes() []netip.Prefix {
	return []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
}

func prefixList(prefixes []netip.Prefix) badoption.Listable[*badoption.Prefixable] {
	list := make(badoption.Listable[*badoption.Prefixable], 0, len(prefixes))
	for _, prefix := range prefixes {
		p := badoption.Prefixable(prefix)
		list = append(list, &p)
	}
	return list
}

// lanSharingTrustedSSIDs are the Wi-Fi networks LAN sharing works on, with "" (not on Wi-Fi, or the
// system does not tell) when wired networks are trusted too.
func lanSharingTrustedSSIDs(hopt *HiddifyOptions) []string {
	var ssids []string
	for _, ssid := range hopt.LanSharingTrustedWifi {
		if ssid = strings.TrimSpace(ssid); ssid != "" {
			ssids = append(ssids, ssid)
		}
	}
	if len(ssids) == 0 {
		return nil
	}
	if hopt.LanSharingTrustWired {
		ssids = append(ssids, "")
	}
	return ssids
}

// lanSharingGuardRules refuse the connections the user did not want shared (hiddify-app#2856):
// from an address not in lan-sharing-allowed-ips, and, with lan-sharing-trusted-wifi set, every
// one while this device is not on one of those Wi-Fi networks, so sharing left on at home does not
// stay open on a public network. They go before every other rule, so such a connection is
// refused before it is sniffed or resolved. The Wi-Fi rule is checked for each connection against
// the network of the moment, so moving to another network needs no reconnect.
func lanSharingGuardRules(options *option.Options, hopt *HiddifyOptions) ([]option.Rule, error) {
	tags := lanFacingInbounds(options.Inbounds, hopt)
	// the IKEv2 server checks the addresses as it listens: here its clients have their address in the tunnel
	var vpn []string
	for _, endpoint := range options.Endpoints {
		if endpoint.Tag == EndpointPanelIKEv2Tag && !hopt.Panel.Internet {
			vpn = append(vpn, endpoint.Tag)
		}
	}
	if len(tags) == 0 && len(vpn) == 0 {
		return nil, nil
	}
	return sharingGuardRules(tags, vpn, hopt)
}

func sharingGuardRules(tags, vpn []string, hopt *HiddifyOptions) ([]option.Rule, error) {
	allowed, err := lanSharingAllowedPrefixes(hopt.LanSharingAllowedIPs)
	if err != nil {
		return nil, err
	}
	var rules []option.Rule
	// refuse rejects a connection to the shared ports that matches none of conditions
	refuse := func(tags []string, conditions ...option.DefaultRule) {
		and := []option.Rule{
			{Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: option.RawDefaultRule{Inbound: tags}}},
		}
		for _, condition := range conditions {
			condition.Invert = true
			and = append(and, option.Rule{Type: C.RuleTypeDefault, DefaultOptions: condition})
		}
		rules = append(rules, option.Rule{
			Type: C.RuleTypeLogical,
			LogicalOptions: option.LogicalRule{
				RawLogicalRule: option.RawLogicalRule{
					Mode:  C.LogicalTypeAnd,
					Rules: and,
				},
				RuleAction: option.RuleAction{
					Action:        C.RuleActionTypeReject,
					RejectOptions: option.RejectActionOptions{Method: C.RuleActionRejectMethodDefault, NoDrop: true},
				},
			},
		})
	}
	if len(allowed) > 0 && len(tags) > 0 {
		refuse(tags, option.DefaultRule{RawDefaultRule: option.RawDefaultRule{SourceIPCIDR: prefixList(allowed)}})
	}
	if ssids := lanSharingTrustedSSIDs(hopt); len(ssids) > 0 {
		// this device's own connections are never refused for the network it is on
		refuse(
			append(slices.Clone(tags), vpn...),
			option.DefaultRule{RawDefaultRule: option.RawDefaultRule{WIFISSID: ssids}},
			option.DefaultRule{RawDefaultRule: option.RawDefaultRule{SourceIPCIDR: prefixList(loopbackPrefixes())}},
		)
	}
	return rules, nil
}
