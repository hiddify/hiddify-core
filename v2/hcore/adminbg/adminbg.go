// Package adminbg hosts the core for privileged macOS VPN modes: the packet-tunnel
// system extension and the root launchd admin_bgservice. Lifecycle for the extension
// goes through NetworkExtension; for the service, through adminbgservice.StartAdminBgService.
// Both expose the same authenticated loopback APIs for statistics and proxy selection.
package adminbg

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/hcore"
	"github.com/hiddify/hiddify-core/v2/hello"
	"github.com/hiddify/hiddify-core/v2/panel"
	"github.com/sagernet/sing-box/experimental/libbox"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const SecretHeader = "x-hiddify-secret"
const MinSecretLength = 32

type Options struct {
	BasePath           string
	WorkingPath        string
	TempPath           string
	ConfigContent      string
	ConfigName         string
	SettingsJSON       string
	Secret             string
	Port               int32
	DisableMemoryLimit bool
	// ProxyOnly runs the core without its TUN inbound: the extension only points the system proxy
	// at the core's local proxy, for the Mac App Store build, whose sandbox cannot set it itself.
	ProxyOnly bool
	// NativeTun lets the root admin_bgservice open the TUN itself. The Network Extension must pass
	// a platform interface instead, so macOS can install its packet-tunnel settings.
	NativeTun bool
}

// ExtensionControl, when set, adds services to the control server of Start and returns the
// methods it must allow for them. The macOS packet tunnel's binding sets it to the reload of
// adminbgservice, which this package cannot import.
var ExtensionControl func(server grpc.ServiceRegistrar, running Options, platform libbox.PlatformInterface) []string

var lifecycle sync.Mutex
var server *grpc.Server
var engineRunning bool

// stops makes the starts called before a stop give up: a start takes the context current when it
// is called (StartContext), and CancelStart cancels that context and puts a new one in its place,
// as hcore's queue does for its operations. A start holds lifecycle (and the root service's own
// lock) for as long as the engine starts, and a stop needs them: without this a start that hung
// held the stop, the service manager's stop and the kill switch's rule for good.
var stops struct {
	sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
}

// StartContext is done once a stop is called after it: the context a start called now gives up
// with.
func StartContext() context.Context {
	stops.Lock()
	defer stops.Unlock()
	if stops.ctx == nil {
		stops.ctx, stops.cancel = context.WithCancel(context.Background())
	}
	return stops.ctx
}

// CancelStart makes every start and reload called before it give up (see StartContext). A stop
// calls it before it waits for lifecycle.
func CancelStart() {
	stops.Lock()
	defer stops.Unlock()
	if stops.cancel != nil {
		stops.cancel()
	}
	stops.ctx, stops.cancel = context.WithCancel(context.Background())
}

// engineContext is the platform's base context for a start or reload, given up once cancel is
// done; release it when the start returns (the engine's own context outlives it, see hcore).
func engineContext(cancel context.Context, platform libbox.PlatformInterface) (context.Context, func()) {
	ctx, cancelEngine := context.WithCancel(libbox.BaseContext(platform))
	stopAfter := context.AfterFunc(cancel, cancelEngine)
	return ctx, func() {
		stopAfter()
		cancelEngine()
	}
}

func Authenticate(ctx context.Context, secret string) error {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(SecretHeader)
	if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte(secret)) != 1 {
		return status.Error(codes.Unauthenticated, "invalid tunnel credentials")
	}
	return nil
}

// AllowCoreMethod exposes only observability, proxy selection and proxy tests (URL and speed
// tests, which take a proxy tag and a size of at most 50 MB, and the service check, which takes a
// tag and asks fixed sites through that proxy), the deep search of a proxy whose search gave up
// (it takes only a proxy tag), the connection list, closing a connection and the route test (it
// only asks DNS and walks the rules), turning IPv4 forwarding off on the adapter the engine itself
// dials through (no argument, undone at the stop), the answer to a VPN server that waits for one (a
// proxy tag and text for that server only), the tag of a running proxy in a profile sent with the
// call (only a tag comes back), the panel's traffic and addresses and a reset of a user's count
// (no users or passwords), and the diagnostics the app adds to its own report
// (AllowCoreRequest limits those to the inline form). Lifecycle, file paths and system proxy
// settings must never reach the privileged engine over these methods.
func AllowCoreMethod(method string) error {
	switch method {
	case "/hello.Hello/SayHello", hcore.Core_CoreInfoListener_FullMethodName,
		hcore.Core_OutboundsInfo_FullMethodName, hcore.Core_MainOutboundsInfo_FullMethodName,
		hcore.Core_GetSystemInfo_FullMethodName, hcore.Core_GetSystemInfoStream_FullMethodName,
		hcore.Core_LogListener_FullMethodName, hcore.Core_SelectOutbound_FullMethodName,
		hcore.Core_UrlTest_FullMethodName, hcore.Core_UrlTestActive_FullMethodName,
		hcore.Core_UploadTest_FullMethodName, hcore.Core_DownloadTest_FullMethodName,
		hcore.Core_ClearSpeedTests_FullMethodName, hcore.Core_ExportDiagnostics_FullMethodName,
		hcore.Core_CheckServices_FullMethodName, hcore.Core_ClearUsedMarks_FullMethodName,
		hcore.Core_StartDeepSearch_FullMethodName, hcore.Core_ConnectionsListener_FullMethodName,
		hcore.Core_CloseConnection_FullMethodName, hcore.Core_TestRoute_FullMethodName,
		hcore.Core_DisableEgressForwarding_FullMethodName, hcore.Core_AnswerAuthChallenge_FullMethodName,
		hcore.Core_SignInProxy_FullMethodName, hcore.Core_TagInProfile_FullMethodName,
		hcore.Core_PanelStatus_FullMethodName, hcore.Core_PanelResetTraffic_FullMethodName:
		return nil
	}
	return status.Error(codes.PermissionDenied, "method not allowed on the tunnel control service")
}

// AllowCoreRequest checks the arguments of an allowed call. Diagnostics are only returned inline:
// a destination path would let the caller write as the privileged engine anywhere, and extra
// files would let it put its own files there. A route is tested on the running config only: a path
// would let the caller have the privileged engine read any file.
func AllowCoreRequest(method string, req any) error {
	if method == hcore.Core_TestRoute_FullMethodName {
		if route, ok := req.(*hcore.RouteTestRequest); !ok || route.ConfigPath != "" {
			return status.Error(codes.PermissionDenied, "only the running config's routes on the tunnel control service")
		}
		return nil
	}
	if method != hcore.Core_ExportDiagnostics_FullMethodName {
		return nil
	}
	diagnostics, ok := req.(*hcore.ExportDiagnosticsRequest)
	if !ok || !diagnostics.Inline || diagnostics.DestinationPath != "" || len(diagnostics.ExtraFiles) > 0 || len(diagnostics.GenericFiles) > 0 {
		return status.Error(codes.PermissionDenied, "only inline diagnostics, without a path or files, on the tunnel control service")
	}
	return nil
}

func ServerOptions(secret string, allow func(string) error) []grpc.ServerOption {
	if allow == nil {
		allow = AllowCoreMethod
	}
	return []grpc.ServerOption{
		grpc.MaxRecvMsgSize(hcore.MaxMessageSize),
		grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			if err := Authenticate(ctx, secret); err != nil {
				return nil, err
			}
			if err := allow(info.FullMethod); err != nil {
				return nil, err
			}
			if err := AllowCoreRequest(info.FullMethod, req); err != nil {
				return nil, err
			}
			return handler(ctx, req)
		}),
		grpc.StreamInterceptor(func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
			if err := Authenticate(stream.Context(), secret); err != nil {
				return err
			}
			if err := allow(info.FullMethod); err != nil {
				return err
			}
			return handler(srv, stream)
		}),
	}
}

func RegisterControl(server grpc.ServiceRegistrar) {
	hcore.RegisterCoreServer(server, &hcore.CoreService{})
	hello.RegisterHelloServer(server, &hello.HelloService{})
}

func validate(options *Options, platform libbox.PlatformInterface) error {
	if options == nil || len(options.Secret) < MinSecretLength || options.ConfigContent == "" {
		return fmt.Errorf("missing tunnel configuration or credentials")
	}
	if platform == nil && !options.NativeTun {
		return fmt.Errorf("missing tunnel platform interface")
	}
	return nil
}

// Apply starts the engine with hardened VPN settings. It does not open a control server. The start
// gives up once cancel is done (pass StartContext()).
func Apply(cancel context.Context, options *Options, platform libbox.PlatformInterface) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	return applyLocked(cancel, options, platform)
}

func applyLocked(cancel context.Context, options *Options, platform libbox.PlatformInterface) error {
	if err := validate(options, platform); err != nil {
		return err
	}
	if engineRunning {
		return fmt.Errorf("tunnel already running")
	}
	if err := hcore.Setup(&hcore.SetupRequest{
		BasePath: options.BasePath, WorkingDir: options.WorkingPath,
		TempDir: options.TempPath, Mode: hcore.SetupMode_OLD, Debug: false,
	}, platform); err != nil {
		return err
	}
	if err := applySettings(options); err != nil {
		hcore.Stop()
		return err
	}
	// StartService waits for the queue: it returns only when the background core
	// has finished starting (WAITING or STARTED) or failed. Callers such as
	// `HiddifyCli tunnel connect` must not report success before that.
	ctx, release := engineContext(cancel, platform)
	defer release()
	res, err := hcore.StartService(ctx, &hcore.StartRequest{
		ConfigContent: options.ConfigContent, ConfigName: options.ConfigName,
		DisableMemoryLimit: options.DisableMemoryLimit,
	})
	if err != nil {
		hcore.Stop()
		return fmt.Errorf("start background core: %w", err)
	}
	if state := res.GetCoreState(); state != hcore.CoreStates_STARTED && state != hcore.CoreStates_WAITING && state != hcore.CoreStates_NO_AVAILABLE_PROXIES {
		hcore.Stop()
		detail := res.GetMessage()
		if detail == "" {
			detail = res.GetCoreState().String()
		}
		return fmt.Errorf("background core did not start: %s", detail)
	}
	engineRunning = true
	return nil
}

// applySettings applies the app's settings with what a root engine must never run: on Windows
// and Linux it cannot set the user's system proxy (the user's D-Bus/Wayland session and registry
// are out of its reach), so every system proxy in the config, the app's and a profile's own inbound
// beside the TUN, is handed to the app's core, which runs as the user. macOS sets it from root
// (networksetup applies to every user), but its VPN never asks for one. On the local network it
// listens only on the port that asks for a password (hardenLANSharing).
func applySettings(options *Options) error {
	settings, err := hardenedSettings(options)
	if err != nil {
		return err
	}
	_, err = hcore.ChangeHiddifySettings(&hcore.ChangeHiddifySettingsRequest{
		HiddifySettingsJson: settings,
	}, false)
	return err
}

// hardenedSettings are the settings applySettings applies.
func hardenedSettings(options *Options) (string, error) {
	var settings map[string]any
	if err := json.Unmarshal([]byte(options.SettingsJSON), &settings); err != nil {
		return "", err
	}
	if settings == nil { // "null"
		settings = map[string]any{}
	}
	hardened := map[string]any{
		"enable-tun":         !options.ProxyOnly,
		"enable-tun-service": false,
	}
	if hcore.SystemProxyDelegationSupported() {
		hardened["delegate-system-proxy"] = true
	} else {
		hardened["set-system-proxy"] = false
	}
	hardenLANSharing(hardened, SharedPorts(options.SettingsJSON) != Ports{})
	hardenPaths(settings, hardened)
	for name, value := range hardened {
		deleteSetting(settings, name)
		settings[name] = value
	}
	settingsBytes, err := json.Marshal(settings)
	return string(settingsBytes), err
}

// hardenPaths has the engine write and read only in its own folder, whatever the settings say: they come
// from any program of the user's, and root wrote the log to the file they named. The chain hop's profile
// comes as its content; the engine can not know whose the file at a path is. What a profile names itself
// is config.KeepInItsPlace's, but for a full config's own inbounds, DNS and route, which name files too
// and serve a folder's: the app never asks for one, so root runs none.
func hardenPaths(settings, hardened map[string]any) {
	hardened["log-file"] = config.DefaultHiddifyOptions().LogFile
	hardened["enable-full-config"] = false
	for _, hop := range []string{"extra-security", "unblocker"} {
		eachSetting(settings, hop, func(options map[string]any) {
			eachSetting(options, "profile", func(profile map[string]any) { deleteSetting(profile, "path") })
		})
	}
}

// eachSetting calls run with every object that is read as the setting name: encoding/json takes a name in
// any case, and so more than one.
func eachSetting(settings map[string]any, name string, run func(map[string]any)) {
	for key, value := range settings {
		if object, ok := value.(map[string]any); ok && strings.EqualFold(key, name) {
			run(object)
		}
	}
}

// deleteSetting removes the setting name in any case (see eachSetting).
func deleteSetting(settings map[string]any, name string) {
	for key := range settings {
		if strings.EqualFold(key, name) {
			delete(settings, key)
		}
	}
}

// Ports are what the local network reaches of an engine, as the system's firewall takes them: port
// numbers with commas between. Those of Open may be reached from the internet, the others from the local network alone.
type Ports struct {
	TCP, UDP         string
	OpenTCP, OpenUDP string
}

// SharedPorts are the ports a root engine shares the VPN on, none for not sharing: the user turned
// LAN sharing on (a profile cannot, see the app's ProfileParser.allowedOverrideConfigs), and every
// port asks for a password. Without one, any device of the network could use a program that runs as
// root, so it stays closed.
func SharedPorts(settingsJSON string) Ports {
	options := config.DefaultHiddifyOptions()
	if err := json.Unmarshal([]byte(settingsJSON), options); err != nil || !options.AllowConnectionFromLAN {
		return Ports{}
	}
	users := len(options.Panel.Users) > 0
	// the encrypted servers and the share pages may be for the internet; the plain proxy never is
	var local, tcp, udp []string
	add := func(list *[]string, port uint16) {
		if port > 0 {
			*list = append(*list, strconv.Itoa(int(port)))
		}
	}
	if !options.Panel.NoProxy && (options.ProxySecret != "" || users) {
		add(&local, options.LanSharingPort)
	}
	if users {
		page := options.Panel.PagePort
		if page == 0 {
			page = panel.DefaultPagePort
		}
		add(&tcp, page)
		add(&tcp, options.Panel.VLESSPort)
		add(&tcp, options.Panel.ShadowsocksPort)
		add(&udp, options.Panel.ShadowsocksPort)
		add(&udp, options.Panel.Hysteria2Port)
		if options.Panel.IKEv2 {
			add(&udp, 500)
			add(&udp, 4500)
		}
	}
	list := func(ports []string) string { return strings.Join(ports, ",") }
	if options.Panel.Internet {
		return Ports{TCP: list(local), OpenTCP: list(tcp), OpenUDP: list(udp)}
	}
	return Ports{TCP: list(append(local, tcp...)), UDP: list(udp)}
}

// hardenLANSharing leaves the shared ports the only ones the local network reaches: redirect and
// direct take no password, and listen on every address while the VPN is shared. tproxy never opens.
func hardenLANSharing(settings map[string]any, shared bool) {
	settings["allow-connection-from-lan"] = shared
	settings["tproxy-port"] = 0
	if shared {
		settings["redirect-port"] = 0
		settings["direct-port"] = 0
	}
}

// Reload applies a new configuration to the running engine without restarting it: the same request
// and the same hardening as a start, then the core's hot reload, which keeps the TUN and the
// connections. It fails, leaving the engine running unchanged, when the change cannot be hot
// reloaded (the TUN changed, for one); the caller then starts the engine again.
func Reload(cancel context.Context, options *Options, platform libbox.PlatformInterface) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if err := validate(options, platform); err != nil {
		return err
	}
	if !engineRunning {
		return fmt.Errorf("tunnel is not running")
	}
	if err := applySettings(options); err != nil {
		return err
	}
	ctx, release := engineContext(cancel, platform)
	defer release()
	res, err := hcore.HotReload(ctx, &hcore.StartRequest{
		ConfigContent: options.ConfigContent, ConfigName: options.ConfigName,
		DisableMemoryLimit: options.DisableMemoryLimit,
	})
	if err != nil {
		return err
	}
	if res.GetMessageType() != hcore.MessageType_EMPTY {
		detail := res.GetMessage()
		if detail == "" {
			detail = res.GetMessageType().String()
		}
		return fmt.Errorf("hot reload not applied: %s", detail)
	}
	return nil
}

// Start applies the configuration and serves the authenticated control API on options.Port.
// Used by the Network Extension; the root admin_bgservice calls Apply and shares its own server.
func Start(options *Options, platform libbox.PlatformInterface) (err error) {
	cancel := StartContext()
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if options.Port < 1024 || options.Port > 65535 {
		return fmt.Errorf("invalid control port")
	}
	if server != nil {
		return fmt.Errorf("tunnel already running")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(options.Port))))
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			listener.Close()
			if engineRunning {
				hcore.Stop()
				engineRunning = false
			}
		}
	}()
	if err = applyLocked(cancel, options, platform); err != nil {
		return err
	}
	var extension []string
	control := grpc.NewServer(ServerOptions(options.Secret, func(method string) error {
		if slices.Contains(extension, method) {
			return nil
		}
		return AllowCoreMethod(method)
	})...)
	RegisterControl(control)
	if ExtensionControl != nil {
		extension = ExtensionControl(control, *options, platform)
	}
	server = control
	go control.Serve(listener)
	return nil
}

// StopEngine stops the core without closing a control server owned by the caller. It does not
// cancel a start (a restart calls it before its own start): the caller's stop calls CancelStart.
func StopEngine() error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if !engineRunning {
		return nil
	}
	started := time.Now()
	_, err := hcore.Stop()
	engineRunning = false
	fmt.Printf("adminbg: hcore.Stop took %s (err=%v)\n", time.Since(started), err)
	return err
}

// Stop stops the engine and the control server; a start under way gives up first.
func Stop() error {
	CancelStart()
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if server != nil {
		server.Stop()
		server = nil
	}
	if !engineRunning {
		return nil
	}
	_, err := hcore.Stop()
	engineRunning = false
	return err
}

func Pause() { hcore.Pause() }
func Wake()  { hcore.Wake() }
