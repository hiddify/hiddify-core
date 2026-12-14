package hcore

import (
	"os"
	"regexp"
	"strings"

	"github.com/hiddify/hiddify-core/v2/service_manager"
	daemon "github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/log"
)

var (
	_ log.PlatformWriter        = (*LogInterface)(nil)
	_ daemon.LevelMessageWriter = (*LogInterface)(nil)
)

// var (
// 	// _ platform.Interface = (*DesktopPlatformInterface)(nil)
// 	_ log.PlatformWriter = (*DesktopPlatformInterface)(nil)
// )

type LogInterface struct{}

func (h *LogInterface) ServiceStop() error {
	return service_manager.OnMainServiceClose()
}
func (h *LogInterface) ServiceReload() error {
	return service_manager.OnMainServiceStart()

}
func (h *LogInterface) SystemProxyStatus() (*daemon.SystemProxyStatus, error) {
	return nil, nil
}
func (h *LogInterface) SetSystemProxyEnabled(enabled bool) error {
	return nil
}

func (h *LogInterface) TriggerNativeCrash() error {
	return nil
}

func (h *LogInterface) ConnectSSHAgent() (int32, error) {
	return 0, os.ErrInvalid
}

// WriteDebugMessage is the daemon's way for a handler without WriteMessage; this one has it, so
// the daemon calls WriteMessage instead.
func (h *LogInterface) WriteDebugMessage(message string) {
	h.WriteMessage(log.LevelDebug, message)
}

// WriteMessage takes every line of sing-box, at every level, with its level. publishLog drops
// the lines below the core's level, so the app gets them as it gets the core's own lines.
func (h *LogInterface) WriteMessage(level log.Level, message string) {
	// Must not call Log: it writes to the sing-box logger, whose platform
	// writer calls back here, recursing forever.
	coreLevel := convertLogLevel(level)
	if coreLevel < LogLevel(static.logLevel.Load()) {
		return // every trace line of a busy connection passes here: not worth a copy
	}
	publishLog(coreLevel, LogType_SINGBOX, withoutLevelLabel(withoutColors(message)))
}

func convertLogLevel(level log.Level) LogLevel {
	switch level {
	case log.LevelTrace:
		return LogLevel_TRACE
	case log.LevelDebug:
		return LogLevel_DEBUG
	case log.LevelInfo:
		return LogLevel_INFO
	case log.LevelWarn:
		return LogLevel_WARNING
	case log.LevelError:
		return LogLevel_ERROR
	case log.LevelFatal, log.LevelPanic:
		return LogLevel_FATAL
	}
	return LogLevel_DEBUG
}

// withoutColors removes the terminal colour codes (ESC [ ... m) sing-box puts around the level
// label of a platform line: the app shows plain text, and gets the level on its own.
func withoutColors(message string) string {
	if strings.IndexByte(message, 0x1b) < 0 {
		return message
	}
	var b strings.Builder
	b.Grow(len(message))
	for i := 0; i < len(message); i++ {
		if message[i] == 0x1b && i+1 < len(message) && message[i+1] == '[' {
			j := i + 2
			for j < len(message) && (message[j] == ';' || (message[j] >= '0' && message[j] <= '9')) {
				j++
			}
			if j < len(message) && message[j] == 'm' {
				i = j
				continue
			}
		}
		b.WriteByte(message[i])
	}
	return b.String()
}

// 	router          adapter.Router
// 	SocksPort       uint16
// 	processSearcher process.Searcher
// }

// // DisableColors implements log.PlatformWriter.
// func (h *DesktopPlatformInterface) DisableColors() bool {
// 	return true
// }

// func (h *DesktopPlatformInterface) WriteMessage(level uint8, message string) {
// 	Log(LogLevel(level), LogType_SERVICE, message)
// }

// func (h *DesktopPlatformInterface) Initialize(ctx context.Context, router adapter.Router) error {
// 	h.router = router
// 	searcher, err := process.NewSearcher(process.Config{
// 		PackageManager: router.PackageManager(),
// 	})
// 	h.processSearcher = searcher
// 	return err
// }

// func (h *DesktopPlatformInterface) AutoDetectInterfaceControl() func(network string, address string, conn syscall.RawConn) error {
// 	return nil
// }

// func (h *DesktopPlatformInterface) CreateDefaultInterfaceMonitor(logger logger.Logger) tun.DefaultInterfaceMonitor {
// 	return nil
// }

// func (h *DesktopPlatformInterface) FindProcessInfo(ctx context.Context, network string, source netip.AddrPort, destination netip.AddrPort) (*process.Info, error) {
// 	return h.processSearcher.FindProcessInfo(ctx, network, source, destination)
// }

// func (h *DesktopPlatformInterface) Interfaces() ([]control.Interface, error) { return nil, nil }

// func (h *DesktopPlatformInterface) OpenTun(options *tun.Options, platformOptions option.TunPlatformOptions) (tun.Tun, error) {
// 	if hutils.IsAdmin() {
// 		return tun.New(*options)
// 	}

// 	return nil, E.New("Tun needs admin permission")
// }

// func (h *DesktopPlatformInterface) ReadWIFIState() adapter.WIFIState {
// 	return adapter.WIFIState{}
// }

// func (h *DesktopPlatformInterface) UsePlatformAutoDetectInterfaceControl() bool { return false }

// func (h *DesktopPlatformInterface) WriteLog(message string) {
// 	Log(LogLevel_DEBUG, LogType_CORE, message)
// }

// func (h *DesktopPlatformInterface) UsePlatformDefaultInterfaceMonitor() bool { return false }

// func (h *DesktopPlatformInterface) UsePlatformInterfaceGetter() bool { return false }

// func (h *DesktopPlatformInterface) UnderNetworkExtension() bool { return false }

// func (h *DesktopPlatformInterface) IncludeAllNetworks() bool { return false }

// func (h *DesktopPlatformInterface) ClearDNSCache() {}

// singboxLevelLabel is the label sing-box's formatter puts before a platform line: its level and
// the seconds since start ("WARN[0005] "). The app shows the level apart, so it went twice.
var singboxLevelLabel = regexp.MustCompile(`^(TRACE|DEBUG|INFO|WARN|ERROR|FATAL|PANIC)\[\d+\] `)

// withoutLevelLabel removes [singboxLevelLabel] from the start of [message].
func withoutLevelLabel(message string) string {
	return singboxLevelLabel.ReplaceAllString(message, "")
}
