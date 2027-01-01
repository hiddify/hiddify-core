package hcore

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/wlynxg/anet"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	C "github.com/sagernet/sing-box/constant"
	N "github.com/sagernet/sing/common/network"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hutils"
	"github.com/hiddify/hiddify-core/v2/panel"
)

// ikev2Available says whether this core may open UDP 500: an administrator's, or any on macOS.
// Android and iOS have no such right, and a port it can not open would fail the whole start.
func ikev2Available() bool {
	if C.IsAndroid || C.IsIos {
		return false
	}
	return C.IsDarwin || hutils.IsAdmin()
}

// ownAddresses are this device's IPv4 addresses, tunnels left out: those of its local networks, and
// the public ones, which the internet reaches it by.
func ownAddresses() (local, public []string) {
	interfaces, err := anet.Interfaces() // not net: Android 11+ refuses its netlink socket
	if err != nil {
		return nil, nil
	}
	// the first is the one in the links
	slices.SortStableFunc(interfaces, func(a, b net.Interface) int { return cmp.Compare(farNetwork(a.Name), farNetwork(b.Name)) })
	for _, iface := range interfaces {
		name := strings.ToLower(iface.Name)
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 ||
			strings.Contains(name, "tun") || strings.Contains(name, "tap") || strings.Contains(name, "vpn") {
			continue
		}
		own, err := anet.InterfaceAddrsByInterface(&iface)
		if err != nil {
			continue
		}
		for _, address := range own {
			ipnet, ok := address.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			ip, _ := netip.AddrFromSlice(ipnet.IP.To4())
			switch {
			case ip.IsPrivate():
				local = append(local, ip.String())
			case N.IsPublicAddr(ip) && !carrierNAT.Contains(ip):
				public = append(public, ip.String())
			}
		}
	}
	return local, public
}

// farNetworks are parts of the names of interfaces that lead to no device of the people around: networks of virtual
// machines and containers inside this one, and the mobile operator's.
var farNetworks = []string{"docker", "br-", "veth", "virbr", "vmnet", "vbox", "virtualbox", "hyper-v", "wsl", "podman", "cni", "rmnet", "ccmni", "pdp_ip", "wwan"}

// farNetwork is 1 for an interface of farNetworks, 0 for another.
func farNetwork(name string) int {
	name = strings.ToLower(name)
	if slices.ContainsFunc(farNetworks, func(part string) bool { return strings.Contains(name, part) }) {
		return 1
	}
	return 0
}

// carrierNAT are the addresses a provider shares among its customers: nobody reaches them from outside.
var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// preparePanel gives the panel of the settings what the builder can not make itself, and tells
// the meter who the users are. It returns the settings to build with.
func preparePanel(hopt *config.HiddifyOptions) (*config.HiddifyOptions, error) {
	if hopt == nil || !hopt.PanelActive() {
		panel.Publish(nil)
		return hopt, nil
	}
	settings := hopt.Panel
	local, _ := ownAddresses()
	hosts, public := slices.Clone(local), ""
	if settings.Internet && settings.Host != "" {
		public = settings.Host
		hosts = append(hosts, public)
	}
	ikev2 := settings.IKEv2 && ikev2Available()
	if settings.Keys != "" {
		if err := panel.UseKeys(settings.Keys); err != nil {
			return nil, err
		}
	}
	certs, err := panel.LoadCertificates(hosts, public, ikev2)
	if err != nil {
		return nil, err
	}
	if settings.IKEv2 && !ikev2 {
		Log(LogLevel_WARNING, LogType_CORE, "sharing: IKEv2 is off, as this core can not open UDP port 500 (it needs the VPN mode's or administrator rights)")
	}
	panel.SetUsers(settings.Users)
	panel.SetInternet(settings.Internet)
	page := &panel.Page{
		Port: settings.PagePort, Hysteria2Port: settings.Hysteria2Port, VLESSPort: settings.VLESSPort,
		ShadowsocksPort: settings.ShadowsocksPort, IKEv2: ikev2,
		Users: settings.Users, Host: settings.Host, Internet: settings.Internet, Certificates: certs,
	}
	if !settings.NoProxy {
		page.ProxyPort = hopt.LanSharingPort
	}
	page.Address = func() string {
		if local, _ := ownAddresses(); len(local) > 0 {
			return local[0]
		}
		return ""
	}
	if page.Port == 0 {
		page.Port = panel.DefaultPagePort
	}
	panel.Publish(page)
	prepared := *hopt // the settings in use are not changed (useSettings)
	prepared.Panel.Certificates = &certs
	return &prepared, nil
}

// panelUsers is the answer with the users and, when there are any, the keys their links are made of.
func panelUsers(users []panel.User, err error) (*PanelUserList, error) {
	if err != nil {
		code := codes.InvalidArgument
		if errors.Is(err, panel.ErrNoUser) {
			code = codes.NotFound
		}
		return nil, status.Error(code, err.Error())
	}
	list := &PanelUserList{}
	for _, user := range users {
		list.Users = append(list.Users, &PanelUser{Id: user.ID, Name: user.Name, Password: user.Password})
	}
	if len(users) > 0 {
		// IKEv2 never runs on a phone, and its key takes a moment to make
		if list.Keys, err = panel.Keys(!C.IsAndroid && !C.IsIos); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (s *CoreService) PanelUsers(context.Context, *hcommon.Empty) (*PanelUserList, error) {
	return panelUsers(panel.Users())
}

func (s *CoreService) PanelSaveUser(_ context.Context, in *PanelUser) (*PanelUserList, error) {
	return panelUsers(panel.Save(panel.User{ID: in.Id, Name: in.Name, Password: in.Password}))
}

func (s *CoreService) PanelDeleteUser(_ context.Context, in *PanelUserID) (*PanelUserList, error) {
	return panelUsers(panel.Delete(in.Id))
}

func (s *CoreService) PanelStatus(context.Context, *hcommon.Empty) (*PanelStatusResponse, error) {
	traffic, err := panel.WrittenTraffic()
	if err != nil {
		return nil, err
	}
	store, err := panel.StoreID()
	if err != nil {
		return nil, err
	}
	response := &PanelStatusResponse{Ikev2Available: ikev2Available(), PageKey: panel.PageKeyHash(), Store: store}
	response.Addresses, response.PublicAddresses = ownAddresses()
	reason, port, free := panel.PageFailure()
	response.PageError, response.PagePort, response.FreePagePort = reason, uint32(port), uint32(free)
	links := panel.PageLinks()
	for id := range links {
		if _, counted := traffic[id]; !counted {
			traffic[id] = panel.Traffic{}
		}
	}
	for id, bytes := range traffic {
		response.Traffic = append(response.Traffic, &PanelTraffic{
			Id: id, Upload: bytes.Upload, Download: bytes.Download, Page: links[id].Local, InternetPage: links[id].Internet,
		})
	}
	return response, nil
}

// PanelMergeTraffic is for the app's core, which has the users: in the engine's nobody asks for it (adminbg.AllowCoreMethod).
func (s *CoreService) PanelMergeTraffic(_ context.Context, in *PanelStoreTraffic) (*PanelStoreTraffic, error) {
	counted := make(map[string]panel.Traffic, len(in.Traffic))
	for _, item := range in.Traffic {
		counted[item.Id] = panel.Traffic{Upload: item.Upload, Download: item.Download}
	}
	if err := panel.MergeTraffic(in.Store, counted); err != nil {
		return nil, err
	}
	traffic, err := panel.TrafficByID()
	if err != nil {
		return nil, err
	}
	response := &PanelStoreTraffic{}
	if response.Store, err = panel.StoreID(); err != nil {
		return nil, err
	}
	for id, bytes := range traffic {
		response.Traffic = append(response.Traffic, &PanelTraffic{Id: id, Upload: bytes.Upload, Download: bytes.Download})
	}
	return response, nil
}

func (s *CoreService) PanelResetTraffic(_ context.Context, in *PanelUserID) (*hcommon.Response, error) {
	if err := panel.ResetTraffic(in.Id); err != nil {
		return nil, err
	}
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}

// syncPanelPage serves the share pages of the config a hot reload applied; a start does it itself
// (panel.Meter).
func syncPanelPage() {
	if err := panel.SyncPage(); err != nil {
		Log(LogLevel_WARNING, LogType_CORE, err.Error())
	}
}
