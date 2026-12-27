// Package ffi is the native API of hiddify-core for Android, iOS and macOS.
//
// It is bound with sing-ffi (ffi.json in this folder). sing-ffi binds one Go package and only
// the types declared in it, so everything the apps call lives here: the core lifecycle (from
// the old gomobile package platform/mobile), the macOS tunnel (darwin.go, over v2/hcore/adminbg),
// the few libbox helpers the apps use, and a copy of libbox's PlatformInterface with its types
// (platform.go), adapted to libbox.
package ffi

import (
	hcore "github.com/hiddify/hiddify-core/v2/hcore"
	"github.com/sagernet/sing-box/experimental/libbox"
)

// SetupOptions configures the core and its gRPC server.
type SetupOptions struct {
	BasePath        string
	WorkingDir      string
	TempDir         string
	Listen          string
	Secret          string
	Debug           bool
	Mode            int32
	FixAndroidStack bool
	// MemoryLimit is the device RAM in bytes (0 = unknown); LowMemory is the OS low-memory flag.
	MemoryLimit int64
	LowMemory   bool
	// AppVersion is the app's build number, AppMarketingVersion its version name.
	AppVersion          string
	AppMarketingVersion string
}

// Setup sets up a core that runs no VPN (the app's front core) and starts its gRPC server.
// sing-ffi passes interfaces as non-null values, so "no platform" is a function of its own.
func Setup(options SetupOptions) error {
	return setup(options, nil)
}

// SetupWithPlatform sets up a core that runs the VPN through platform and starts its gRPC server.
func SetupWithPlatform(options SetupOptions, platform PlatformInterface) error {
	return setup(options, platform)
}

func setup(options SetupOptions, platform PlatformInterface) error {
	hcore.SetDeviceMemory(options.MemoryLimit, options.LowMemory)
	hcore.SetAppVersion(options.AppVersion, options.AppMarketingVersion)
	return hcore.Setup(&hcore.SetupRequest{
		BasePath:        options.BasePath,
		WorkingDir:      options.WorkingDir,
		TempDir:         options.TempDir,
		Listen:          options.Listen,
		Debug:           options.Debug,
		Mode:            hcore.SetupMode(options.Mode),
		Secret:          options.Secret,
		FixAndroidStack: options.FixAndroidStack,
	}, wrapPlatform(platform))
}

// Start starts the core. Empty arguments start the last start request again (always-on VPN,
// Quick Settings tile, iOS on-demand).
func Start(configPath string, configContent string) error {
	_, err := hcore.StartService(libbox.BaseContext(nil), &hcore.StartRequest{
		ConfigPath:    configPath,
		ConfigContent: configContent,
	})
	return err
}

// CoreStoppedListener hears when the core stops by itself (a failed start or a crash).
type CoreStoppedListener interface {
	OnCoreStopped(messageType int32, message string)
}

// SetCoreStoppedListener sets the listener; ClearCoreStoppedListener removes it.
func SetCoreStoppedListener(listener CoreStoppedListener) {
	hcore.SetCoreStoppedHandler(func(messageType hcore.MessageType, message string) {
		listener.OnCoreStopped(int32(messageType), message)
	})
}

func ClearCoreStoppedListener() {
	hcore.SetCoreStoppedHandler(nil)
}

// ConnectionInfo is the running connection, for what shows it without the app (the iOS widget).
type ConnectionInfo struct {
	// State is "waiting" (no ping works yet), "on" or "error" (no proxy answers).
	State string
	// Ping is in ms: 0 not known yet, 65000 or more a timeout.
	Ping    int32
	Proxy   string
	Group   string
	Kind    string
	Country string
	// Insecure: what goes to the server can be read or changed on the way.
	Insecure bool
	// Hop is the chain hop's state: "on", "connecting", "waiting" or "failed"; "" with no chain.
	Hop string
}

// ConnectionListener hears each change of the running connection. It must not call the core: a
// stop waits for it.
type ConnectionListener interface {
	OnConnectionChanged(info ConnectionInfo)
}

// SetConnectionListener sets the listener; ClearConnectionListener removes it.
func SetConnectionListener(listener ConnectionListener) {
	hcore.SetConnectionHandler(func(info hcore.ConnectionInfo) {
		state := "waiting"
		switch info.State {
		case hcore.CoreStates_STARTED:
			state = "on"
		case hcore.CoreStates_NO_AVAILABLE_PROXIES:
			state = "error"
		}
		listener.OnConnectionChanged(ConnectionInfo{
			State:    state,
			Ping:     info.Delay,
			Proxy:    info.Proxy,
			Group:    info.Group,
			Kind:     info.Type,
			Country:  info.Country,
			Insecure: info.Insecure,
			Hop:      info.Hop,
		})
	})
}

func ClearConnectionListener() {
	hcore.SetConnectionHandler(nil)
}

// CancelStart makes a start that is queued or running give up.
func CancelStart() {
	hcore.CancelStart()
}

func Stop() error {
	_, err := hcore.Stop()
	return err
}

// GetServerPublicKey is the PEM certificate of the core's gRPC server.
func GetServerPublicKey() []byte {
	return hcore.GetGrpcServerPublicKey()
}

func AddGrpcClientPublicKey(clientPublicKey []byte) error {
	return hcore.AddGrpcClientPublicKey(clientPublicKey)
}

// Close stops the core and the gRPC server of that setup mode.
func Close(mode int32) {
	hcore.Close(hcore.SetupMode(mode))
}

func Pause() {
	hcore.Pause()
}

func Wake() {
	hcore.Wake()
}

func WakeNow() {
	hcore.WakeNow()
}

// RedirectStderr writes the process's stderr to path (libbox.RedirectStderr).
func RedirectStderr(path string) error {
	return libbox.RedirectStderr(path)
}

// FormatBytes formats a byte count for people (libbox.FormatBytes).
func FormatBytes(length int64) string {
	return libbox.FormatBytes(length)
}

// SetMemoryLimit turns the memory limit of the engine on or off (libbox.SetMemoryLimit).
func SetMemoryLimit(enabled bool) {
	libbox.SetMemoryLimit(enabled)
}

// PrepareCrashSignalHandlers and ReinstallCrashSignalHandlers chain Go's signal handlers with a
// crash reporter's on Apple platforms; they do nothing elsewhere.
func PrepareCrashSignalHandlers() {
	libbox.PrepareCrashSignalHandlers()
}

func ReinstallCrashSignalHandlers() {
	libbox.ReinstallCrashSignalHandlers()
}
