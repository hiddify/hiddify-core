package adminbgservice

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/sagernet/sing-box/experimental/libbox"
	"google.golang.org/grpc"
)

// tunnelControl is HiddifyAdminBG on the macOS Network Extension's control port: a reload only,
// as NetworkExtension starts and stops the engine.
type tunnelControl struct {
	UnimplementedHiddifyAdminBGServer
	mutex    sync.Mutex
	running  adminbg.Options
	platform libbox.PlatformInterface
}

// RegisterTunnelControl is adminbg.ExtensionControl: it serves the reload of the engine running
// with the options given, and returns the methods the control port must allow for it.
func RegisterTunnelControl(server grpc.ServiceRegistrar, running adminbg.Options, platform libbox.PlatformInterface) []string {
	RegisterHiddifyAdminBGServer(server, &tunnelControl{running: running, platform: platform})
	return []string{HiddifyAdminBG_Reload_FullMethodName}
}

// Reload hot reloads the extension's engine as the root service's Reload does. It fails, leaving
// the engine as it is, when the app has to start the connection again.
func (t *tunnelControl) Reload(ctx context.Context, in *AdminBgStartRequest) (response *AdminBgResponse, err error) {
	cancel := adminbg.StartContext() // before the mutex: a stop called from now on ends this reload
	t.mutex.Lock()
	defer t.mutex.Unlock()
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("reload tunnel: %v", recovered)
			response = &AdminBgResponse{Message: err.Error()}
		}
	}()
	options, err := tunnelReloadOptions(t.running, in)
	if err == nil {
		err = writeResources(filepath.Join(options.WorkingPath, "resources"), in.GetResources())
	}
	if err == nil {
		err = adminbg.Reload(cancel, &options, t.platform)
	}
	if err != nil {
		return &AdminBgResponse{Message: err.Error()}, err
	}
	t.running = options
	return &AdminBgResponse{Message: "OK"}, nil
}

// tunnelReloadOptions is the running engine's options with the request's config and settings.
func tunnelReloadOptions(running adminbg.Options, in *AdminBgStartRequest) (adminbg.Options, error) {
	if in.GetConfigContent() == "" {
		return running, fmt.Errorf("missing tunnel configuration")
	}
	options := running
	options.ConfigContent = in.GetConfigContent()
	options.ConfigName = in.GetConfigName()
	options.SettingsJSON = in.GetSettingsJson()
	options.DisableMemoryLimit = in.GetDisableMemoryLimit()
	// the extension sets the tunnel's proxy settings itself, at its start: a reload can not
	if in.GetProxyOnly() != running.ProxyOnly {
		return running, fmt.Errorf("the proxy-only mode changed")
	}
	if running.ProxyOnly && mixedPort(running.SettingsJSON) != mixedPort(options.SettingsJSON) {
		return running, fmt.Errorf("the system proxy's port changed")
	}
	return options, nil
}

// mixedPort is the local proxy's port of the settings; nil when they name none.
func mixedPort(settingsJSON string) any {
	var settings map[string]any
	if err := json.Unmarshal([]byte(settingsJSON), &settings); err != nil {
		return nil
	}
	return settings["mixed-port"]
}
