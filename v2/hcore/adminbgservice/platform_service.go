package adminbgservice

import (
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hiddify/hiddify-core/v2/hcore"
	"github.com/hiddify/hiddify-core/v2/hcore/adminbg"
	"github.com/hiddify/hiddify-core/v2/hcore/hprocess"
	"github.com/hiddify/hiddify-core/v2/killswitch"
	"github.com/kardianos/service"
	"google.golang.org/grpc"
)

var logger service.Logger

type hiddifyNext struct {
	adminBg *hiddifyAdminBG
	secret  string
	// certificate is what the API is served with (certificate.go); nil, without TLS, in tests
	certificate *tls.Certificate
	// see hiddifyAdminBG.stopByManager
	stopByManager func() error
	// ended closes when the service stops; it ends watchApp and waitForPort
	ended chan struct{}
	// waitsForPort: a port another program has is waited for instead of failing, by a service that the
	// system would start again only to fail again (see waitForPort)
	waitsForPort bool
}

var port int = 18020

func allowAdminBgMethod(method string) error {
	switch method {
	case HiddifyAdminBG_Start_FullMethodName, HiddifyAdminBG_Reload_FullMethodName, HiddifyAdminBG_Restart_FullMethodName,
		HiddifyAdminBG_Stop_FullMethodName, HiddifyAdminBG_Status_FullMethodName,
		HiddifyAdminBG_Exit_FullMethodName, HiddifyAdminBG_ReleaseKillSwitch_FullMethodName:
		return nil
	}
	return adminbg.AllowCoreMethod(method)
}

// CleanupLeftovers undoes what the service's engine left in the host when it died with the
// service: the routing of its TUN (see hcore.CleanupLeftovers).
func CleanupLeftovers() {
	_, work := fullCoreDirectories()
	hcore.CleanupLeftovers(work, func(_ hcore.LogLevel, message string) { log.Print(message) })
}

// portRetryInterval is how often waitForPort tries; a variable for the tests.
var portRetryInterval = 2 * time.Second

// waitForPort listens on address once the program that has it is gone; nil when the service stops first.
//
// The service has to be there meanwhile: with the kill switch's firewall in place after a crash or a
// reboot, one that ended because of the port left the computer offline, and nothing in the app could
// change that. While it runs, stopping it, or installing it again from the app, removes the firewall.
func waitForPort(address string, ended <-chan struct{}) net.Listener {
	for {
		select {
		case <-ended:
			return nil
		case <-time.After(portRetryInterval):
		}
		if listener, err := net.Listen("tcp", address); err == nil {
			return listener
		}
	}
}

func (m *hiddifyNext) StartAdminBgGrpcServer(listenAddressG string) (*grpc.Server, error) {
	var lis net.Listener
	if !m.waitsForPort {
		// before the kill switch's firewall: a service that can not run must not set it and end
		var err error
		if lis, err = net.Listen("tcp", listenAddressG); err != nil {
			log.Printf("failed to listen: %v", err)
			return nil, err
		}
	}
	// the kill switch's firewall first: a service that died with it, or a reboot, must not leave a
	// moment without it (see kill_switch.go)
	m.adminBg = &hiddifyAdminBG{
		killSwitch:    newKillSwitchGuard(),
		lanSharing:    &lanSharingGuard{firewall: platformLanFirewall()},
		stopByManager: m.stopByManager,
	}
	m.adminBg.killSwitch.restore()
	m.adminBg.lanSharing.restore()
	// an engine killed with the service (a crash, SIGKILL) left its TUN's routing behind: the host
	// has no network until the app connects again, so undo it before waiting for the app
	CleanupLeftovers()
	if lis == nil {
		var err error
		if lis, err = net.Listen("tcp", listenAddressG); err != nil {
			log.Printf("failed to listen, trying again until the port is free: %v", err)
		}
	}
	var serverOptions []grpc.ServerOption
	if m.secret != "" {
		serverOptions = adminbg.ServerOptions(m.secret, allowAdminBgMethod)
	}
	if m.certificate != nil {
		serverOptions = append(serverOptions, grpc.Creds(serverCredentials(*m.certificate)))
	}
	s := grpc.NewServer(serverOptions...)
	RegisterHiddifyAdminBGServer(s, m.adminBg)
	if m.secret != "" {
		adminbg.RegisterControl(s)
	}

	ended := m.ended
	go func() {
		if lis == nil {
			if lis = waitForPort(listenAddressG, ended); lis == nil {
				return
			}
		}
		log.Printf("Server listening on %s", listenAddressG)
		if err := s.Serve(lis); err != nil {
			log.Printf("failed to serve: %v", err)
		}
		log.Printf("Server stopped")
	}()
	return s, nil
}

func (m *hiddifyNext) Start(s service.Service) error {
	if err := WriteRunningBinaryStamp(); err != nil {
		return fmt.Errorf("record tunnel binary stamp: %w", err)
	}
	// A service without its secret (the file deleted) served root's API to every local user. It makes
	// a new one that only administrators can read: the app then installs the service again, which
	// lets its user read it.
	secret, err := EnsureControlSecret("")
	if err != nil {
		return err
	}
	m.secret = secret
	certificate, err := EnsureControlCertificate()
	if err != nil {
		return err
	}
	m.certificate = &certificate
	if s != nil && !service.Interactive() {
		m.stopByManager = s.Stop
	}
	m.ended = make(chan struct{})
	m.waitsForPort = true
	if _, err = m.StartAdminBgGrpcServer(fmt.Sprintf("127.0.0.1:%d", port)); err != nil {
		return err
	}
	// macOS's service has a copy of the app of its own, and is not told of the app's removal
	if m.stopByManager != nil && runtime.GOOS != "darwin" {
		go m.adminBg.watchApp(m.ended, func() { m.removeItself(s.Uninstall, s.Stop) })
	}
	return nil
}

func (m *hiddifyNext) Stop(s service.Service) error {
	if m.adminBg == nil {
		return nil
	}
	if m.ended != nil {
		close(m.ended)
		m.ended = nil
	}
	// the service is stopped (bootout, systemctl stop, an update, shutdown): the kill switch's
	// firewall goes with it, or nothing would remove it
	_ = m.adminBg.stopService()
	return nil
}

func getCurrentExecutableDirectory() string {
	executablePath, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(executablePath)
}

func serviceDataDirectory() string {
	// Windows/Linux: keep cache and the control secret under the OS data dir, never beside the
	// install tree in Program Files (writes there look suspicious and often fail).
	if runtime.GOOS != "darwin" {
		return controlDataDir()
	}
	return dataDirectoryFor(getCurrentExecutableDirectory())
}

func dataDirectoryFor(directory string) string {
	if filepath.Base(directory) == "MacOS" && filepath.Base(filepath.Dir(directory)) == "Contents" &&
		filepath.Ext(filepath.Dir(filepath.Dir(directory))) == ".app" {
		return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(directory))), "data")
	}
	return directory
}

func installOwner() string {
	if owner := os.Getenv("HIDDIFY_ADMIN_BG_OWNER"); owner != "" {
		return owner
	}
	if owner := os.Getenv("HIDDIFY_TUNNEL_OWNER"); owner != "" {
		return owner
	}
	if owner := os.Getenv("USERNAME"); owner != "" {
		return owner
	}
	return os.Getenv("USER")
}

// osServiceName is the OS service id passed to kardianos/service.
// On Linux systemd, that library writes Name+".service" (do not include the suffix here).
func osServiceName() string {
	return "HiddifyAdminBG"
}

func serviceRunArguments() []string {
	if runtime.GOOS == "darwin" {
		return []string{"--tunnel", "run"}
	}
	return []string{"admin_bgservice", "run"}
}

func StartAdminBgService(goArg string) (int, string) {
	dataDirectory := serviceDataDirectory()
	if err := prepareServiceDirectory(dataDirectory, goArg); err != nil {
		return 3, fmt.Sprintf("Error: %v", err)
	}
	if goArg == "install" {
		if _, err := EnsureControlSecret(installOwner()); err != nil {
			return 3, fmt.Sprintf("Error: %v", err)
		}
		if err := rememberApp(); err != nil {
			return 3, fmt.Sprintf("Error: %v", err)
		}
	}
	executable, err := serviceExecutable()
	if err != nil {
		return 3, fmt.Sprintf("Error: %v", err)
	}
	// Windows/Linux: HiddifyCli admin_bgservice run.
	// macOS: the copied .app must get --tunnel so AppDelegate runs parseCli instead of the Flutter UI.
	svcConfig := &service.Config{
		Name:             osServiceName(),
		Executable:       executable,
		DisplayName:      "Hiddify VPN",
		Arguments:        serviceRunArguments(),
		Description:      "Hiddify virtual private network",
		WorkingDirectory: dataDirectory,
		Option: map[string]interface{}{
			"RunAtLoad":     true,
			"SystemdScript": systemdUnit,
			// Windows: a crashed service starts again, as systemd's Restart= and launchd's KeepAlive
			// do. The kill switch needs it: its firewall rule outlives a crash, and only a running
			// service takes the app's request to remove it when the user turns the kill switch off.
			"OnFailure":              "restart",
			"OnFailureDelayDuration": "2s",
			"OnFailureResetPeriod":   60,
		},
	}

	prg := &hiddifyNext{}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		return 1, fmt.Sprintf("Error: %v", err)
	}

	if len(goArg) > 0 && goArg != "run" {
		return control(s, goArg, executable)
	}

	if err := os.Chdir(dataDirectory); err != nil {
		return 3, fmt.Sprintf("Error: %v", err)
	}
	logger, err = s.Logger(nil)
	if err != nil {
		log.Printf("Error: %v", err)
	}
	// the service must not be slowed down as a background job (a launchd job has no ProcessType)
	hprocess.RaisePriority()
	err = s.Run()
	if err != nil {
		logger.Error(err)
		return 3, fmt.Sprintf("Error: %v", err)
	}
	return 0, ""
}

// installWhenRemoved installs the service, retrying while the old one is still being deleted: the
// service manager removes it only once its process has exited and every handle to it is closed.
//
// executable is the copy it is registered with, "" for this program (serviceExecutable).
func installWhenRemoved(s service.Service, executable string) error {
	if executable != "" {
		if err := copyServiceFiles(executable); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		err := s.Install()
		if err == nil || !strings.Contains(err.Error(), "already exists") || time.Now().After(deadline) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func control(s service.Service, goArg string, executable string) (int, string) {
	dolog := false
	var err error
	status, serr := s.Status()
	if dolog {
		fmt.Printf("Current Status: %+v %+v!\n", status, serr)
	}
	switch goArg {
	case "uninstall":
		if status == service.StatusRunning {
			s.Stop()
		}
		// nothing would remove the kill switch's firewall once the service is gone
		if releaseErr := killswitch.New(controlDataDir()).Release(); releaseErr != nil {
			log.Printf("admin_bgservice: kill switch: the firewall could not be removed: %v", releaseErr)
		}
		// nor the LAN sharing rule of a service that crashed
		if removeErr := platformLanFirewall().Remove(); removeErr != nil {
			log.Printf("admin_bgservice: LAN sharing: the system firewall rule could not be removed: %v", removeErr)
		}
		err = s.Uninstall()
		removeServiceFiles()
		_ = os.Remove(appPathFile())
	case "start":
		if status == service.StatusRunning {
			return 0, "Tunnel Service Already Running."
		} else if status == service.StatusUnknown {
			s.Uninstall()
			if err := installWhenRemoved(s, executable); err != nil {
				return 2, fmt.Sprintf("Error: %v", err)
			}
			status, serr = s.Status()
			_ = serr
		}
		if status != service.StatusRunning {
			err = s.Start()
		}
	case "install":
		// A service left by another build (an update, or a portable copy beside an installed one)
		// may still run. Deleting a running service only marks it for deletion, so Install then
		// failed with "already exists" (exit code 2): stop it first and wait until it is gone.
		if status == service.StatusRunning {
			_ = s.Stop()
		}
		_ = s.Uninstall()
		if err = installWhenRemoved(s, executable); err != nil {
			break
		}
		status, serr = s.Status()
		_ = serr
		if status != service.StatusRunning {
			err = s.Start()
		}
	case "stop":
		if status == service.StatusStopped {
			return 0, "Tunnel Service Already Stopped."
		}
		err = s.Stop()
	default:
		err = service.Control(s, goArg)
	}
	if err == nil {
		return 0, fmt.Sprintf("Tunnel Service %sed Successfully.", goArg)
	}
	return 2, fmt.Sprintf("Error: %v", err)
}
