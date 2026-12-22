//go:build darwin

package ffi

import (
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/sagernet/sing-box/experimental/libbox"
)

// GetTunnelFileDescriptor finds the utun file descriptor of the packet tunnel.
func GetTunnelFileDescriptor() int32 {
	return libbox.GetTunnelFileDescriptor()
}

// TunnelOptions configures the macOS packet tunnel / system extension engine.
type TunnelOptions struct {
	BasePath           string
	WorkingPath        string
	TempPath           string
	ConfigContent      string
	ConfigName         string
	SettingsJSON       string
	Secret             string
	Port               int32
	DisableMemoryLimit bool
	ProxyOnly          bool
	NativeTun          bool
}

func (o TunnelOptions) toAdmin() *adminbg.Options {
	return &adminbg.Options{
		BasePath:           o.BasePath,
		WorkingPath:        o.WorkingPath,
		TempPath:           o.TempPath,
		ConfigContent:      o.ConfigContent,
		ConfigName:         o.ConfigName,
		SettingsJSON:       o.SettingsJSON,
		Secret:             o.Secret,
		Port:               o.Port,
		DisableMemoryLimit: o.DisableMemoryLimit,
		ProxyOnly:          o.ProxyOnly,
		NativeTun:          o.NativeTun,
	}
}

// TunnelApply sets the tunnel core up without starting the engine.
func TunnelApply(options TunnelOptions, platform PlatformInterface) error {
	return adminbg.Apply(adminbg.StartContext(), options.toAdmin(), wrapPlatform(platform))
}

// TunnelStart sets the tunnel core up and starts the engine.
func TunnelStart(options TunnelOptions, platform PlatformInterface) error {
	return adminbg.Start(options.toAdmin(), wrapPlatform(platform))
}

func TunnelStop() error { return adminbg.Stop() }

func TunnelPause() { adminbg.Pause() }

func TunnelWake() { adminbg.Wake() }

// TunnelFindConnectionOwner finds the process that owns a connection of the tunnel.
func TunnelFindConnectionOwner(ipProtocol int32, sourceAddress string, sourcePort int32) (ConnectionOwner, error) {
	owner, err := adminbg.FindConnectionOwner(ipProtocol, sourceAddress, sourcePort)
	if err != nil || owner == nil {
		return ConnectionOwner{}, err
	}
	return ConnectionOwner(*owner), nil
}
