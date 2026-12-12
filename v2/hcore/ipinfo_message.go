package hcore

import "github.com/sagernet/sing-box/hiddify/ipinfo"

// ipInfoMessage is the IP info the monitoring keeps, as the app reads it; nil for none.
func ipInfoMessage(info *ipinfo.IpInfo, fromCache bool) *IpInfo {
	if info == nil {
		return nil
	}
	return &IpInfo{
		Ip:          info.IP,
		CountryCode: info.CountryCode,
		Region:      info.Region,
		City:        info.City,
		Asn:         int32(info.ASN),
		Org:         info.Org,
		Latitude:    info.Latitude,
		Longitude:   info.Longitude,
		PostalCode:  info.PostalCode,
		FromCache:   fromCache,
	}
}

// serverIpInfoMessage is ipInfoMessage for the IP info of a proxy's server. The server's IP is the
// server's address: an encrypted profile keeps it unread, so of its servers only where they are,
// the country and the network, is told.
func serverIpInfoMessage(info *ipinfo.IpInfo, fromCache bool, protected bool) *IpInfo {
	message := ipInfoMessage(info, fromCache)
	if message != nil && protected {
		message.Ip = ""
		message.Region, message.City = "", ""
		message.Latitude, message.Longitude = 0, 0
		message.PostalCode = ""
	}
	return message
}
