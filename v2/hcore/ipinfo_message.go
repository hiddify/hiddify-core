package hcore

import (
	"github.com/sagernet/sing-box/hiddify/ipinfo"
	"google.golang.org/protobuf/proto"
)

// ipInfoMessage is the IP info the monitoring keeps, as the app reads it; nil for none.
func ipInfoMessage(info *ipinfo.IpInfo, fromCache bool) *IpInfo {
	return writeIpInfo(new(IpInfo), info, fromCache)
}

// writeIpInfo is ipInfoMessage into message, which it returns; nil without info.
func writeIpInfo(message *IpInfo, info *ipinfo.IpInfo, fromCache bool) *IpInfo {
	if info == nil {
		return nil
	}
	proto.Reset(message)
	message.Ip, message.CountryCode, message.Region, message.City = info.IP, info.CountryCode, info.Region, info.City
	message.Asn, message.Org = int32(info.ASN), info.Org
	message.Latitude, message.Longitude, message.PostalCode = info.Latitude, info.Longitude, info.PostalCode
	message.FromCache = fromCache
	return message
}

// serverIpInfoMessage is ipInfoMessage for the IP info of a proxy's server. The server's IP is the
// server's address: an encrypted profile keeps it unread, so of its servers only where they are,
// the country and the network, is told.
func serverIpInfoMessage(info *ipinfo.IpInfo, fromCache bool, protected bool) *IpInfo {
	return writeServerIpInfo(new(IpInfo), info, fromCache, protected)
}

// writeServerIpInfo is serverIpInfoMessage into message.
func writeServerIpInfo(message *IpInfo, info *ipinfo.IpInfo, fromCache bool, protected bool) *IpInfo {
	message = writeIpInfo(message, info, fromCache)
	if message != nil && protected {
		message.Ip = ""
		message.Region, message.City = "", ""
		message.Latitude, message.Longitude = 0, 0
		message.PostalCode = ""
	}
	return message
}
