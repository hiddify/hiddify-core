package ffi

import (
	"context"
	"sync"

	"github.com/sagernet/sing-box/experimental/libbox"
)

// PlatformInterface is what the app's VPN service gives the engine. It is libbox.PlatformInterface
// with this package's types, because sing-ffi binds only the types of the package it builds.
// Keep it in step with hiddify-sing-box/experimental/libbox/platform.go.
type PlatformInterface interface {
	LocalDNSTransport() LocalDNSTransport
	UsePlatformAutoDetectInterfaceControl() bool
	AutoDetectInterfaceControl(fd int32) error
	OpenTun(options TunOptions) (int32, error)
	FindConnectionOwner(ipProtocol int32, sourceAddress string, sourcePort int32, destinationAddress string, destinationPort int32) (ConnectionOwner, error)
	StartDefaultInterfaceMonitor(listener InterfaceUpdateListener) error
	CloseDefaultInterfaceMonitor(listener InterfaceUpdateListener) error
	GetInterfaces() ([]NetworkInterface, error)
	UnderNetworkExtension() bool
	UnderAppStore() bool
	IncludeAllNetworks() bool
	ReadWIFIState() WIFIState
	SystemCertificates() []string
	ClearDNSCache()
	SendNotification(notification Notification) error
	CancelNotification(identifier string, typeID int32) error
	StartNeighborMonitor(listener NeighborUpdateListener) error
	CloseNeighborMonitor(listener NeighborUpdateListener) error
	RegisterMyInterface(name string)
	UsePlatformShell() bool
	CheckPlatformShell() error
	OpenShellSession(user PlatformUser, command string, environ []string, term string, rows int32, cols int32) (ShellSession, error)
	LookupUser(username string) (PlatformUser, error)
	LookupSFTPServer() (string, error)
	ReadSystemSSHHostKey() (string, error)
	TailscaleHostname() string
	UsePlatformBridge() bool
	CreateBridge(options BridgeOptions) (BridgeSession, error)
	UsePlatformAutoRedirect() bool
	CreateAutoRedirect(options []byte, handler AutoRedirectHandler) (AutoRedirectSession, error)
}

const (
	InterfaceTypeWIFI     = libbox.InterfaceTypeWIFI
	InterfaceTypeCellular = libbox.InterfaceTypeCellular
	InterfaceTypeEthernet = libbox.InterfaceTypeEthernet
	InterfaceTypeOther    = libbox.InterfaceTypeOther

	DNSModeDisabled = libbox.DNSModeDisabled
	DNSModeNative   = libbox.DNSModeNative
	DNSModeHijack   = libbox.DNSModeHijack
)

type LocalDNSExchangeResult struct {
	Message []byte
	Rcode   int32
	Errno   int32
}

type LocalDNSLookupResult struct {
	Addresses []string
	Rcode     int32
	Errno     int32
}

// LocalDNSTransport resolves through the system resolver of the device.
type LocalDNSTransport interface {
	Raw() bool
	Lookup(ctx context.Context, network string, domain string) (LocalDNSLookupResult, error)
	Exchange(ctx context.Context, message []byte) (LocalDNSExchangeResult, error)
}

type RoutePrefix struct {
	Address string
	Prefix  int32
	Mask    string
}

type TunOptions struct {
	Inet4Address             []RoutePrefix
	Inet6Address             []RoutePrefix
	DNSMode                  string
	DNSServerAddress         []string
	MTU                      int32
	AutoRoute                bool
	StrictRoute              bool
	Inet4RouteAddress        []RoutePrefix
	Inet6RouteAddress        []RoutePrefix
	Inet4RouteExcludeAddress []RoutePrefix
	Inet6RouteExcludeAddress []RoutePrefix
	Inet4RouteRange          []RoutePrefix
	Inet6RouteRange          []RoutePrefix
	IncludePackage           []string
	ExcludePackage           []string
	HTTPProxyEnabled         bool
	HTTPProxyServer          string
	HTTPProxyServerPort      int32
	HTTPProxyBypassDomain    []string
	HTTPProxyMatchDomain     []string
}

type ConnectionOwner struct {
	UserId              int32
	UserName            string
	ProcessPath         string
	ProcessPaths        []string
	AndroidPackageNames []string
}

// InterfaceUpdateListener is given to the app by the engine; the app calls it on network changes.
type InterfaceUpdateListener interface {
	UpdateDefaultInterface(interfaceName string, interfaceIndex int32, isExpensive bool, isConstrained bool)
	UpdateNetworkPath(networkPath string)
}

type NetworkInterface struct {
	Index           int32
	MTU             int32
	Name            string
	Addresses       []string
	Flags           int32
	Type            int32
	DNSServer       []string
	DNSSearchDomain []string
	Gateway         []string
	Metered         bool
}

type WIFIState struct {
	SSID  string
	BSSID string
}

type Notification struct {
	Identifier string
	TypeName   string
	TypeID     int32
	Title      string
	Subtitle   string
	Body       string
	OpenURL    string
}

type NeighborEntry struct {
	Address    string
	MacAddress string
	Hostname   string
}

// NeighborUpdateListener is given to the app by the engine.
type NeighborUpdateListener interface {
	UpdateNeighborTable(entries []NeighborEntry)
}

type PlatformUser struct {
	Username string
	Uid      int32
	Gid      int32
	HomeDir  string
	Shell    string
	Groups   []int32
}

type ShellSession interface {
	MasterFD() int32
	// StderrFD is a borrowed descriptor, or -1 for a PTY session.
	StderrFD() int32
	Resize(rows int32, cols int32) error
	Signal(signal int32) error
	WaitExit() (int32, error)
	Close() error
}

type BridgeOptions struct {
	BridgeName string
	MTU        int32
	Inet4Port  string
	Inet6Port  string
	Interface  string
	RuleIndex  int32
	RouteTable int32
}

type BridgeSession interface {
	FileDescriptor() int32
	Name() string
	Inet6Active() bool
	SetEgress(interfaceName string) error
	Close() error
}

// AutoRedirectHandler is given to the app by the engine.
type AutoRedirectHandler interface {
	JudgeFlowFileDescriptor() (int32, error)
	RedirectListenerFileDescriptor() (int32, error)
	RouteAddressSetFileDescriptor() (int32, error)
	WriteLog(level int32, message string)
}

type AutoRedirectSession interface {
	Close() error
	UpdateRouteAddressSet() error
}

// wrapPlatform adapts the app's platform to libbox. A nil platform stays a nil interface, so the
// core sees "no platform" (a front core) and not a wrapper around nothing.
func wrapPlatform(platform PlatformInterface) libbox.PlatformInterface {
	if platform == nil {
		return nil
	}
	return &platformAdapter{platform: platform}
}

type platformAdapter struct {
	platform PlatformInterface

	// The app closes a neighbor monitor with the listener it got when the monitor started, so
	// every libbox listener keeps one wrapper while its monitor runs.
	access   sync.Mutex
	neighbor map[libbox.NeighborUpdateListener]*neighborListener
}

var _ libbox.PlatformInterface = (*platformAdapter)(nil)

func (p *platformAdapter) LocalDNSTransport() libbox.LocalDNSTransport {
	transport := p.platform.LocalDNSTransport()
	if transport == nil {
		return nil
	}
	return &dnsTransport{transport}
}

func (p *platformAdapter) UsePlatformAutoDetectInterfaceControl() bool {
	return p.platform.UsePlatformAutoDetectInterfaceControl()
}

func (p *platformAdapter) AutoDetectInterfaceControl(fd int32) error {
	return p.platform.AutoDetectInterfaceControl(fd)
}

func (p *platformAdapter) OpenTun(options libbox.TunOptions) (int32, error) {
	return p.platform.OpenTun(TunOptions{
		Inet4Address:             routePrefixes(options.Inet4Address),
		Inet6Address:             routePrefixes(options.Inet6Address),
		DNSMode:                  options.DNSMode,
		DNSServerAddress:         options.DNSServerAddress,
		MTU:                      options.MTU,
		AutoRoute:                options.AutoRoute,
		StrictRoute:              options.StrictRoute,
		Inet4RouteAddress:        routePrefixes(options.Inet4RouteAddress),
		Inet6RouteAddress:        routePrefixes(options.Inet6RouteAddress),
		Inet4RouteExcludeAddress: routePrefixes(options.Inet4RouteExcludeAddress),
		Inet6RouteExcludeAddress: routePrefixes(options.Inet6RouteExcludeAddress),
		Inet4RouteRange:          routePrefixes(options.Inet4RouteRange),
		Inet6RouteRange:          routePrefixes(options.Inet6RouteRange),
		IncludePackage:           options.IncludePackage,
		ExcludePackage:           options.ExcludePackage,
		HTTPProxyEnabled:         options.HTTPProxyEnabled,
		HTTPProxyServer:          options.HTTPProxyServer,
		HTTPProxyServerPort:      options.HTTPProxyServerPort,
		HTTPProxyBypassDomain:    options.HTTPProxyBypassDomain,
		HTTPProxyMatchDomain:     options.HTTPProxyMatchDomain,
	})
}

func routePrefixes(prefixes []libbox.RoutePrefix) []RoutePrefix {
	if prefixes == nil {
		return nil
	}
	result := make([]RoutePrefix, len(prefixes))
	for i, prefix := range prefixes {
		result[i] = RoutePrefix(prefix)
	}
	return result
}

func (p *platformAdapter) FindConnectionOwner(ipProtocol int32, sourceAddress string, sourcePort int32, destinationAddress string, destinationPort int32) (libbox.ConnectionOwner, error) {
	owner, err := p.platform.FindConnectionOwner(ipProtocol, sourceAddress, sourcePort, destinationAddress, destinationPort)
	return libbox.ConnectionOwner(owner), err
}

func (p *platformAdapter) StartDefaultInterfaceMonitor(listener libbox.InterfaceUpdateListener) error {
	return p.platform.StartDefaultInterfaceMonitor(listener)
}

func (p *platformAdapter) CloseDefaultInterfaceMonitor(listener libbox.InterfaceUpdateListener) error {
	return p.platform.CloseDefaultInterfaceMonitor(listener)
}

func (p *platformAdapter) GetInterfaces() ([]libbox.NetworkInterface, error) {
	interfaces, err := p.platform.GetInterfaces()
	if err != nil {
		return nil, err
	}
	result := make([]libbox.NetworkInterface, len(interfaces))
	for i, networkInterface := range interfaces {
		result[i] = libbox.NetworkInterface(networkInterface)
	}
	return result, nil
}

func (p *platformAdapter) UnderNetworkExtension() bool { return p.platform.UnderNetworkExtension() }

func (p *platformAdapter) UnderAppStore() bool { return p.platform.UnderAppStore() }

func (p *platformAdapter) IncludeAllNetworks() bool { return p.platform.IncludeAllNetworks() }

func (p *platformAdapter) ReadWIFIState() libbox.WIFIState {
	return libbox.WIFIState(p.platform.ReadWIFIState())
}

func (p *platformAdapter) SystemCertificates() []string { return p.platform.SystemCertificates() }

func (p *platformAdapter) ClearDNSCache() { p.platform.ClearDNSCache() }

func (p *platformAdapter) SendNotification(notification libbox.Notification) error {
	return p.platform.SendNotification(Notification(notification))
}

func (p *platformAdapter) CancelNotification(identifier string, typeID int32) error {
	return p.platform.CancelNotification(identifier, typeID)
}

func (p *platformAdapter) StartNeighborMonitor(listener libbox.NeighborUpdateListener) error {
	p.access.Lock()
	if p.neighbor == nil {
		p.neighbor = make(map[libbox.NeighborUpdateListener]*neighborListener)
	}
	wrapper, loaded := p.neighbor[listener]
	if !loaded {
		wrapper = &neighborListener{listener}
		p.neighbor[listener] = wrapper
	}
	p.access.Unlock()
	return p.platform.StartNeighborMonitor(wrapper)
}

func (p *platformAdapter) CloseNeighborMonitor(listener libbox.NeighborUpdateListener) error {
	p.access.Lock()
	wrapper, loaded := p.neighbor[listener]
	delete(p.neighbor, listener)
	p.access.Unlock()
	if !loaded {
		wrapper = &neighborListener{listener}
	}
	return p.platform.CloseNeighborMonitor(wrapper)
}

func (p *platformAdapter) RegisterMyInterface(name string) { p.platform.RegisterMyInterface(name) }

func (p *platformAdapter) UsePlatformShell() bool { return p.platform.UsePlatformShell() }

func (p *platformAdapter) CheckPlatformShell() error { return p.platform.CheckPlatformShell() }

func (p *platformAdapter) OpenShellSession(user libbox.PlatformUser, command string, environ []string, term string, rows int32, cols int32) (libbox.ShellSession, error) {
	session, err := p.platform.OpenShellSession(PlatformUser(user), command, environ, term, rows, cols)
	if err != nil || session == nil {
		return nil, err
	}
	return session, nil
}

func (p *platformAdapter) LookupUser(username string) (libbox.PlatformUser, error) {
	user, err := p.platform.LookupUser(username)
	return libbox.PlatformUser(user), err
}

func (p *platformAdapter) LookupSFTPServer() (string, error) { return p.platform.LookupSFTPServer() }

func (p *platformAdapter) ReadSystemSSHHostKey() (string, error) {
	return p.platform.ReadSystemSSHHostKey()
}

func (p *platformAdapter) TailscaleHostname() string { return p.platform.TailscaleHostname() }

func (p *platformAdapter) UsePlatformBridge() bool { return p.platform.UsePlatformBridge() }

func (p *platformAdapter) CreateBridge(options libbox.BridgeOptions) (libbox.BridgeSession, error) {
	session, err := p.platform.CreateBridge(BridgeOptions(options))
	if err != nil || session == nil {
		return nil, err
	}
	return session, nil
}

func (p *platformAdapter) UsePlatformAutoRedirect() bool { return p.platform.UsePlatformAutoRedirect() }

func (p *platformAdapter) CreateAutoRedirect(options []byte, handler libbox.AutoRedirectHandler) (libbox.AutoRedirectSession, error) {
	session, err := p.platform.CreateAutoRedirect(options, handler)
	if err != nil || session == nil {
		return nil, err
	}
	return session, nil
}

type dnsTransport struct {
	transport LocalDNSTransport
}

func (t *dnsTransport) Raw() bool { return t.transport.Raw() }

func (t *dnsTransport) Lookup(ctx context.Context, network string, domain string) (libbox.LocalDNSLookupResult, error) {
	result, err := t.transport.Lookup(ctx, network, domain)
	return libbox.LocalDNSLookupResult(result), err
}

func (t *dnsTransport) Exchange(ctx context.Context, message []byte) (libbox.LocalDNSExchangeResult, error) {
	result, err := t.transport.Exchange(ctx, message)
	return libbox.LocalDNSExchangeResult(result), err
}

type neighborListener struct {
	listener libbox.NeighborUpdateListener
}

func (l *neighborListener) UpdateNeighborTable(entries []NeighborEntry) {
	result := make([]libbox.NeighborEntry, len(entries))
	for i, entry := range entries {
		result[i] = libbox.NeighborEntry(entry)
	}
	l.listener.UpdateNeighborTable(result)
}
