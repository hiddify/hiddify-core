package adminbgservice

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hiddify/hiddify-core/v2/hcore/hprocess"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcore"
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
)

type hiddifyAdminBG struct {
	UnimplementedHiddifyAdminBGServer
	mutex sync.Mutex
	box   *daemon.StartedService
	// closed when the box or full core stops, to end its watchdog
	watching chan struct{}
	fullCore bool
	// running is fullCore || box != nil, for Status. Status is the app's liveness probe, and it
	// took mutex, which a start or a hot reload holds for as long as it runs: a reload of more
	// than ten seconds made two probes time out, and the app gave up on a VPN that ran.
	running atomic.Bool
	// engineRunning is fullCore alone, for a Stop that has to know it before it gets mutex
	engineRunning atomic.Bool
	// killSwitch keeps the kill switch's firewall rule (see kill_switch.go); nil in tests
	killSwitch *killSwitchGuard
	// lanSharing keeps the firewall rule of the LAN sharing port (see lan_sharing.go); nil in tests
	lanSharing *lanSharingGuard
	// fullStarts counts the engine starts and restarts called and not yet returned: a Stop that
	// cancels one is the user's stop, though no engine runs yet
	fullStarts atomic.Int32
	// stopByManager has the service manager stop this service (service.Service.Stop); nil when none
	// runs it: a terminal, the AppImage's foreground service, the tests
	stopByManager func() error
}

// applyEngine starts the full engine (adminbg.Apply), reloadEngine hot reloads it (adminbg.Reload)
// and stopEngine stops it (adminbg.StopEngine); variables for the tests.
var (
	applyEngine  = adminbg.Apply
	reloadEngine = adminbg.Reload
	stopEngine   = adminbg.StopEngine
	// resetConnections closes the engine's connections, which are then made again
	resetConnections = hcore.ResetConnections
)

// exitProcess ends the service's process; a variable for the tests.
var exitProcess = os.Exit

const (
	// exitDelay lets the answer to Exit reach its caller first
	exitDelay = time.Second
	// exitStopLimit is how long Exit waits for the service manager: its own wait on Windows
	// (kardianos/service) does not end when the service hangs
	exitStopLimit = 20 * time.Second
)

// recoverOperation turns a panic of a start, restart or reload into its error, logs it with its
// stack, and stops what the operation may have half built: the engine (even one adminbg started
// but this service has not recorded yet), the TUN bridge, the watchdogs. Before, the error had no
// stack and the service went on with s.box, s.fullCore and the engine out of step. The kill
// switch's rule stays, as after any start that failed. mutex is held.
func (s *hiddifyAdminBG) recoverOperation(name string, response **AdminBgResponse, err *error) {
	recovered := recover()
	if recovered == nil {
		return
	}
	log.Printf("admin_bgservice: %s panicked: %v\n%s", name, recovered, debug.Stack())
	if closeErr := s.closeRunning(); closeErr != nil {
		log.Printf("admin_bgservice: closing after the panic: %v", closeErr)
	}
	if stopErr := stopEngine(); stopErr != nil {
		log.Printf("admin_bgservice: stopping the engine after the panic: %v", stopErr)
	}
	*err = fmt.Errorf("%s: %v (a bug, see the service log)", name, recovered)
	*response = s.withKillSwitch(&AdminBgResponse{Message: (*err).Error()})
}

// setRunning records whether an engine runs; mutex is held.
func (s *hiddifyAdminBG) setRunning() {
	s.engineRunning.Store(s.fullCore)
	s.running.Store(s.fullCore || s.box != nil)
}

func (s *hiddifyAdminBG) Start(ctx context.Context, in *AdminBgStartRequest) (response *AdminBgResponse, err error) {
	// taken before the lock: a Stop called from now on makes this start give up, even one that
	// waits for the lock behind another operation
	cancel := adminbg.StartContext()
	if in.GetConfigContent() != "" {
		s.fullStarts.Add(1)
		defer s.fullStarts.Add(-1)
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	defer s.recoverOperation("start tunnel", &response, &err)
	if in.GetConfigContent() != "" {
		if err := s.startFullCore(cancel, in); err != nil {
			return s.withKillSwitch(&AdminBgResponse{Message: err.Error()}), err
		}
		return s.withKillSwitch(&AdminBgResponse{Message: "OK"}), nil
	}
	return s.startBridge(cancel, in)
}

func (s *hiddifyAdminBG) startBridge(cancel context.Context, in *AdminBgStartRequest) (*AdminBgResponse, error) {
	s.closeRunning()
	// the rule is of the full core's TUN and sockets, and nothing would remove it after a bridge
	_ = s.killSwitch.release("a tunnel without the kill switch starts")
	if in.ServerPort == 0 {
		in.ServerPort = 12334
	}
	option := makeTunnelConfig(in)
	box, err := hcore.NewService(libbox.BaseContext(nil), option, cancel.Done())
	if err != nil && config.AutoRedirectFailed(&option, err) {
		// the system lacks nftables, iptables or the nfqueue module: the TUN works without
		// auto_redirect, as it did before
		log.Printf("admin_bgservice: auto-redirect is not available here, starting the TUN without it: %v", err)
		option = makeTunnelConfig(in)
		box, err = hcore.NewService(libbox.BaseContext(nil), option, cancel.Done())
	}
	if err != nil {
		return &AdminBgResponse{Message: err.Error()}, err
	}
	s.box = box
	s.fullCore = false
	s.setRunning()
	s.watching = make(chan struct{})
	go s.watchPort(in.ServerPort, s.watching)
	return &AdminBgResponse{Message: "OK"}, nil
}

// fullCoreOptions writes the request's resources and returns the engine options for it: the same
// for a start and a reload, which differ only in how the engine applies them.
// fullCoreDirectories are the base and working dirs of the engine the service runs.
func fullCoreDirectories() (base string, work string) {
	base = filepath.Join(serviceDataDirectory(), coreDirectoryName)
	return base, filepath.Join(base, "work")
}

func fullCoreOptions(in *AdminBgStartRequest) (*adminbg.Options, error) {
	base, work := fullCoreDirectories()
	temp := filepath.Join(base, "temp")
	if err := prepareCoreDirectory(base); err != nil {
		return nil, err
	}
	for _, directory := range []string{work, temp, filepath.Join(work, "data")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, err
		}
	}
	if err := writeResources(filepath.Join(work, "resources"), in.GetResources()); err != nil {
		return nil, err
	}
	secret, err := LoadControlSecret()
	if err != nil {
		return nil, err
	}
	settings := in.GetSettingsJson()
	if settings == "" {
		settings = "{}"
	}
	return &adminbg.Options{
		BasePath:           base,
		WorkingPath:        work,
		TempPath:           temp,
		ConfigContent:      in.GetConfigContent(),
		ConfigName:         in.GetConfigName(),
		SettingsJSON:       settings,
		Secret:             secret,
		DisableMemoryLimit: in.GetDisableMemoryLimit(),
		ProxyOnly:          in.GetProxyOnly(),
		NativeTun:          true,
	}, nil
}

func (s *hiddifyAdminBG) startFullCore(cancel context.Context, in *AdminBgStartRequest) error {
	s.closeRunning()
	// an app that quit just after it asked: nothing would stop this engine but watchOwner, which keeps the
	// kill switch's firewall, and the computer would be offline with no app
	if owner := in.GetOwnerPid(); owner > 0 && !hprocess.Alive(owner) {
		return fmt.Errorf("the app that asked for the VPN is gone")
	}
	options, err := fullCoreOptions(in)
	if err != nil {
		return err
	}
	// before the engine opens its first connection, and kept if it fails to start
	s.killSwitch.apply(options.SettingsJSON)
	if err := applyEngine(cancel, options, nil); err != nil {
		return err
	}
	s.fullCore = true
	s.setRunning()
	s.lanSharing.apply(options.SettingsJSON)
	s.watching = make(chan struct{})
	go s.watchOwner(in.GetOwnerPid(), s.watching)
	return nil
}

// Restart stops the running engine and starts it again with the request, in one call: a change a
// reload cannot apply (the TUN changed, for one). The app keeps its connection to the service, and
// the engine stops again once the app is gone, as after a start.
func (s *hiddifyAdminBG) Restart(ctx context.Context, in *AdminBgStartRequest) (response *AdminBgResponse, err error) {
	cancel := adminbg.StartContext()
	s.fullStarts.Add(1)
	defer s.fullStarts.Add(-1)
	s.mutex.Lock()
	defer s.mutex.Unlock()
	defer s.recoverOperation("restart tunnel", &response, &err)
	if in.GetConfigContent() == "" {
		err := fmt.Errorf("missing tunnel configuration")
		return &AdminBgResponse{Message: err.Error()}, err
	}
	// startFullCore stops what runs first
	if err := s.startFullCore(cancel, in); err != nil {
		return &AdminBgResponse{Message: err.Error()}, err
	}
	return &AdminBgResponse{Message: "OK"}, nil
}

// Reload applies a changed configuration (a profile update, a changed option) to the running
// engine, keeping the TUN and the connections: the same request as Start. When the change cannot
// be hot reloaded the engine keeps running unchanged and the app starts it again.
func (s *hiddifyAdminBG) Reload(ctx context.Context, in *AdminBgStartRequest) (response *AdminBgResponse, err error) {
	cancel := adminbg.StartContext()
	s.mutex.Lock()
	defer s.mutex.Unlock()
	defer s.recoverOperation("reload tunnel", &response, &err)
	if !s.fullCore || in.GetConfigContent() == "" {
		err := fmt.Errorf("no running engine to reload")
		return &AdminBgResponse{Message: err.Error()}, err
	}
	options, err := fullCoreOptions(in)
	if err == nil {
		err = s.reloadWith(cancel, options, runtime.GOOS)
	}
	if err == nil {
		s.lanSharing.apply(options.SettingsJSON)
	}
	if err != nil {
		return &AdminBgResponse{Message: err.Error()}, err
	}
	return &AdminBgResponse{Message: "OK"}, nil
}

// reloadWith has the running engine take options, and the kill switch, which may be turned on or off with them.
func (s *hiddifyAdminBG) reloadWith(cancel context.Context, options *adminbg.Options, system string) error {
	set := s.killSwitch.apply(options.SettingsJSON)
	err := reloadEngine(cancel, options, nil)
	if set && system == "darwin" {
		// pf lets a connection pass only from its first packet on: those the engine has to its servers
		// would hang until they time out
		resetConnections()
	}
	return err
}

var resourceNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func writeResources(directory string, resources map[string][]byte) error {
	if err := os.RemoveAll(directory); err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	var total int
	for name, bytes := range resources {
		if !resourceNamePattern.MatchString(name) {
			return fmt.Errorf("invalid saved VPN resource name")
		}
		total += len(bytes)
		if total > 32*1024*1024 {
			return fmt.Errorf("saved VPN resources exceed the 32 MB limit")
		}
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, bytes, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// watchPort stops the TUN bridge once the app's proxy stops answering.
func (s *hiddifyAdminBG) watchPort(port int32, done <-chan struct{}) {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	failures := 0
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
		}
		conn, err := net.DialTimeout("tcp", address, time.Second)
		if err != nil {
			if failures++; failures < 3 {
				continue
			}
			s.mutex.Lock()
			select {
			case <-done:
			default:
				s.closeRunning()
			}
			s.mutex.Unlock()
			return
		}
		conn.Close()
		failures = 0
	}
}

// watchOwner stops the VPN engine once the connecting app is gone, but leaves the service
// process listening. Exiting the process would require another administrator prompt to start
// it again; an idle authenticated listener is enough to avoid a background VPN.
func (s *hiddifyAdminBG) watchOwner(pid int32, done <-chan struct{}) {
	if !hprocess.WaitOwnerGone(pid, done) {
		return
	}
	s.mutex.Lock()
	select {
	case <-done:
	default:
		s.closeRunning()
	}
	s.mutex.Unlock()
}

func (s *hiddifyAdminBG) closeRunning() error {
	if s.watching != nil {
		close(s.watching)
		s.watching = nil
	}
	if s.fullCore {
		// Clear fullCore only after StopEngine finishes. Clearing first made Status
		// report "stopped" while the TUN was still tearing down, so a reconnect could
		// race and leave a dead interface (Connected UI, IP unchanged).
		started := time.Now()
		// first: an engine slow to close must not keep the firewall open
		s.lanSharing.remove()
		err := stopEngine()
		log.Printf("admin_bgservice: StopEngine took %s (err=%v)", time.Since(started), err)
		s.fullCore = false
		s.setRunning()
		return err
	}
	if s.box == nil {
		return nil
	}
	err := s.box.CloseService()
	s.box.Close()
	s.box = nil
	s.setRunning()
	return err
}

func makeTunnelConfig(in *AdminBgStartRequest) option.Options {
	ips := []netip.Prefix{netip.MustParsePrefix("172.20.0.1/30")}
	if in.Ipv6 {
		ips = append(ips, netip.MustParsePrefix("fdfe:dcba:9876::1/126"))
	}
	return option.Options{
		Log: &option.LogOptions{Level: "warn"},
		Inbounds: []option.Inbound{
			{
				Type: C.TypeTun,
				Tag:  "tun-in",
				Options: &option.TunInboundOptions{
					StrictRoute:   in.StrictRoute,
					AutoRoute:     true,
					Address:       ips,
					InterfaceName: tunInterfaceName(),
					Stack:         config.TunStack(in.Stack),
					// the service runs as root on Linux: nftables routing with nfqueue pre-matching,
					// unless this system cannot (see config.AutoRedirectAvailable)
					AutoRedirect: config.AutoRedirectAvailable(),
				},
			},
		},
		Outbounds: []option.Outbound{
			{
				Type: C.TypeSOCKS,
				Tag:  "socks-out",
				Options: &option.SOCKSOutboundOptions{
					ServerOptions: option.ServerOptions{
						Server:     "127.0.0.1",
						ServerPort: uint16(in.ServerPort),
					},
					Username: in.ServerUsername,
					Password: in.ServerPassword,
					Version:  "5",
				},
			},
			{
				Type:    C.TypeDirect,
				Tag:     "direct-out",
				Options: &option.DirectOutboundOptions{},
			},
		},
		Route: &option.RouteOptions{
			AutoDetectInterface: true,
			DefaultInterface:    routedVPNInterface(),
			Final:               option.OutboundReference{Tag: "socks-out"},
			Rules: []option.Rule{
				{
					Type: C.RuleTypeDefault,
					DefaultOptions: option.DefaultRule{
						RawDefaultRule: option.RawDefaultRule{
							ProcessName: []string{
								"Hiddify.exe",
								"Hiddify",
								"HiddifyCli",
								"HiddifyCli.exe", // Windows, older cores
								"HiddifyCore.exe",
							},
						},
						RuleAction: option.RuleAction{
							Action: C.RuleActionTypeRoute,
							RouteOptions: option.RouteActionOptions{
								Outbound: option.OutboundReference{Tag: "direct-out"},
							},
						},
					},
				},
			},
		},
	}
}

// Stop is the user's stop: the kill switch's firewall goes with the engine (see kill_switch.go).
// Without an engine there is nothing the user stopped: the app cleans up after a start that failed,
// and the rule stays. A start under way gives up first (adminbg.CancelStart): it holds mutex for as
// long as it runs, and a start that hung held this stop, and the kill switch's rule, for good.
// That start was the user's stop as well.
//
// The rule goes also when no engine runs: the app may have stopped it by itself just before (to connect
// again, or because the core failed), and the user who stops then would stay offline.
//
// With keep_kill_switch it is the app that stops, not the user: the rule stays, and a release the
// user's own stop has already set goes on.
//
// Whether it is the user's stop is read, and the rule's end is set, before the lock and the close:
// closing an engine has no time limit, and one that hung kept the computer offline for good.
func (s *hiddifyAdminBG) Stop(ctx context.Context, in *AdminBgStopRequest) (*AdminBgResponse, error) {
	byUser := !in.GetKeepKillSwitch()
	adminbg.CancelStart()
	if byUser {
		s.killSwitch.userStopping()
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.box == nil && !s.fullCore {
		if byUser {
			s.killSwitch.userStopped()
		}
		return s.withKillSwitch(&AdminBgResponse{Message: "Not Started"}), nil
	}
	err := s.closeRunning()
	if byUser {
		s.killSwitch.userStopped()
	}
	if err != nil {
		return s.withKillSwitch(&AdminBgResponse{Message: err.Error()}), err
	}
	return s.withKillSwitch(&AdminBgResponse{Message: "OK"}), nil
}

// stopService stops the engine when the service itself is stopped (launchctl bootout, systemctl
// stop, the service manager, an update, the computer shutting down), and removes the kill
// switch's firewall: once the service is gone, nothing in Hiddify could remove the rule, and the
// computer would stay offline with no Hiddify running (hiddify-app #2945). A crash does not come
// here: the rule stays, and the service set up again keeps it (see kill_switch.go).
//
// The rule goes first: whoever stops the service kills it when it takes too long (launchd, systemd,
// Windows, the AppImage's core-service), and an engine slow to close left the rule in place with no
// service. The engine's own TUN still takes the traffic until it is closed.
func (s *hiddifyAdminBG) stopService() error {
	adminbg.CancelStart()
	s.killSwitch.shutDown("the VPN service was stopped")
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.closeRunning()
}

// ReleaseKillSwitch removes the kill switch's firewall now. A running engine keeps running.
func (s *hiddifyAdminBG) ReleaseKillSwitch(ctx context.Context, _ *hcommon.Empty) (*AdminBgResponse, error) {
	if err := s.killSwitch.release("asked for"); err != nil {
		return s.withKillSwitch(&AdminBgResponse{Message: err.Error()}), err
	}
	return s.withKillSwitch(&AdminBgResponse{Message: "OK"}), nil
}

// Status answers at once, without waiting for a start, a stop or a reload under way (see running).
func (s *hiddifyAdminBG) Status(ctx context.Context, _ *hcommon.Empty) (*AdminBgResponse, error) {
	if s.running.Load() {
		response := &AdminBgResponse{Message: "started"}
		// the app's own core points the user's system proxy at the engine (see hcore.DelegatedSystemProxy)
		if target := hcore.DelegatedSystemProxy(); target != nil {
			response.SystemProxy = target.Address
			response.SystemProxySocks = target.SupportSOCKS
		}
		return s.withKillSwitch(response), nil
	}
	return s.withKillSwitch(&AdminBgResponse{Message: "stopped"}), nil
}

// Exit stops the engine and the service: a script, or `admin_bgservice exit`. The service is gone
// after it, so the kill switch's firewall goes too (see stopService). The app does not call it
// when it quits.
//
// The service manager stops the service, after the answer: a process that only ends is a crash to
// it, and it starts the service again two seconds later.
func (s *hiddifyAdminBG) Exit(ctx context.Context, _ *hcommon.Empty) (*AdminBgResponse, error) {
	_ = s.stopService()
	go func() {
		<-time.After(exitDelay)
		if s.stopByManager != nil {
			stopped := make(chan error, 1)
			go func() { stopped <- s.stopByManager() }()
			select {
			case err := <-stopped:
				if err == nil {
					return // the process ends as the manager's stop does
				}
				log.Printf("admin_bgservice: exit: the service manager could not stop the service: %v", err)
			case <-time.After(exitStopLimit):
				log.Printf("admin_bgservice: exit: the service manager did not stop the service in %s", exitStopLimit)
			}
		}
		exitProcess(0)
	}()
	return &AdminBgResponse{Message: "OK"}, nil
}

func routedVPNInterface() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	output, err := exec.Command("/sbin/route", "-n", "get", "-inet", "1.1.1.1").Output()
	if err != nil {
		return ""
	}
	return vpnInterface(string(output))
}

func vpnInterface(routeOutput string) string {
	for _, line := range strings.Split(routeOutput, "\n") {
		if name, found := strings.CutPrefix(strings.TrimSpace(line), "interface:"); found {
			if name = strings.TrimSpace(name); strings.HasPrefix(name, "utun") {
				return name
			}
			return ""
		}
	}
	return ""
}

func tunInterfaceName() string {
	if runtime.GOOS == "darwin" {
		return ""
	}
	return "HiddifyAdminBg"
}
