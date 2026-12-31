package hcore

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcore/buildid"
	hutils "github.com/hiddify/hiddify-core/v2/hutils"
	"github.com/sagernet/sing-box/common/tlsspoof"
)

const adminBgServicePort uint16 = 18020

// IsAdmin reports whether this core process runs with administrator/root rights. The app
// is in the same process, so it asks here instead of spawning `id -u` or PowerShell, which
// antivirus heuristics score against a GUI application.
func (s *CoreService) IsAdmin(ctx context.Context, _ *hcommon.Empty) (*IsAdminResponse, error) {
	return &IsAdminResponse{IsAdmin: hutils.IsAdmin()}, nil
}

// NeedAdminBgService decides whether the elevated admin_bgservice is required for this connect.
func (s *CoreService) NeedAdminBgService(ctx context.Context, req *NeedAdminBgServiceRequest) (*NeedAdminBgServiceResponse, error) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return &NeedAdminBgServiceResponse{Decision: AdminBgServiceDecision_ADMIN_BG_SERVICE_NO}, nil
	}

	features := scanAdminNeededFeatures(req.GetHiddifySettingsJson())
	vpn := isVpnServiceMode(req.GetServiceMode(), req.GetHiddifySettingsJson())

	// a program with administrator rights runs the TUN itself, but the kill switch's firewall is the
	// service's: it outlives a crash of the engine, and only the service sets it again and removes it
	if isAdmin() && !(vpn && wantsKillSwitchFirewall(req.GetHiddifySettingsJson())) {
		return &NeedAdminBgServiceResponse{Decision: AdminBgServiceDecision_ADMIN_BG_SERVICE_NO}, nil
	}

	ready := adminBgServiceReady()
	pref := req.GetAdminPreference()

	if vpn {
		if ready {
			return &NeedAdminBgServiceResponse{Decision: AdminBgServiceDecision_ADMIN_BG_SERVICE_ALREADY_CONNECTED}, nil
		}
		return &NeedAdminBgServiceResponse{Decision: AdminBgServiceDecision_ADMIN_BG_SERVICE_NEEDS_ADMIN}, nil
	}

	needsOptional := len(features) > 0 || req.GetPrivilegeErrorRemembered()
	if !needsOptional {
		return &NeedAdminBgServiceResponse{Decision: AdminBgServiceDecision_ADMIN_BG_SERVICE_NO}, nil
	}

	switch pref {
	case AdminPreference_ADMIN_PREFERENCE_PREFER_ADMIN:
		if ready {
			return &NeedAdminBgServiceResponse{
				Decision:           AdminBgServiceDecision_ADMIN_BG_SERVICE_ALREADY_CONNECTED,
				AdminNeededProxies: features,
			}, nil
		}
		return &NeedAdminBgServiceResponse{
			Decision:           AdminBgServiceDecision_ADMIN_BG_SERVICE_NEEDS_ADMIN,
			AdminNeededProxies: features,
		}, nil
	case AdminPreference_ADMIN_PREFERENCE_PREFER_NO_ADMIN:
		return &NeedAdminBgServiceResponse{
			Decision:           AdminBgServiceDecision_ADMIN_BG_SERVICE_NO,
			AdminNeededProxies: features,
		}, nil
	default:
		return &NeedAdminBgServiceResponse{
			Decision:           AdminBgServiceDecision_ADMIN_BG_SERVICE_OPTIONAL_PROXY_NEED_ADMIN,
			AdminNeededProxies: features,
		}, nil
	}
}

// EnsureAdminBgService installs/starts admin_bgservice if needed and connects until STARTED.
// Uses the bundled CLI (cli_path) so this package does not import adminbgservice (import cycle).
func (s *CoreService) EnsureAdminBgService(req *EnsureAdminBgServiceRequest, stream Core_EnsureAdminBgServiceServer) error {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER, "admin_bgservice is only available on Windows and Linux", 0)
	}
	cliPath := strings.TrimSpace(req.GetCliPath())
	if cliPath == "" {
		return sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER, "cli_path is required", 0)
	}
	if req.GetConfigContent() == "" {
		return sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER, "missing configuration", 0)
	}

	if !adminBgServiceReady() {
		_ = sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_WAITING_FOR_ELEVATION, "Administrator permission is required to install the VPN service", adminBgServicePort)
		if err := ensureAdminBgServiceInstalled(cliPath, req.GetOwnerUser()); err != nil {
			msg := err.Error()
			progress := EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER
			if isPermissionDenied(err) {
				progress = EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_PERMISSION_DENIED
			}
			_ = sendEnsureEvent(stream, progress, msg, 0)
			return nil
		}
		if err := waitAdminBgServiceReady(25 * time.Second); err != nil {
			_ = sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER, err.Error(), 0)
			return nil
		}
	}

	_ = sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_SERVICE_STARTING, "Starting the VPN service", adminBgServicePort)

	tmp, err := writeAdminBgConnectRequest(req)
	if err != nil {
		_ = sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER, err.Error(), 0)
		return nil
	}
	defer os.Remove(tmp)

	if err := runCli(cliPath, "admin_bgservice", "connect", tmp); err != nil {
		msg := err.Error()
		progress := EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_OTHER
		if isPermissionDenied(err) {
			progress = EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_FAILED_PERMISSION_DENIED
		}
		_ = sendEnsureEvent(stream, progress, msg, 0)
		return nil
	}

	return sendEnsureEvent(stream, EnsureAdminBgServiceProgress_ENSURE_ADMIN_BG_SERVICE_CONNECTED, "VPN service is ready", adminBgServicePort)
}

func sendEnsureEvent(stream Core_EnsureAdminBgServiceServer, progress EnsureAdminBgServiceProgress, message string, port uint16) error {
	return stream.Send(&EnsureAdminBgServiceEvent{
		Progress:    progress,
		Message:     message,
		ServicePort: uint32(port),
	})
}

// isAdmin is a variable for the tests.
var isAdmin = hutils.IsAdmin

// wantsKillSwitchFirewall reads the settings as the service does (adminbgservice, killSwitchOf).
func wantsKillSwitchFirewall(settingsJSON string) bool {
	options := config.DefaultHiddifyOptions()
	if json.Unmarshal([]byte(settingsJSON), options) != nil {
		return false
	}
	return options.KillSwitch && options.KillSwitchFirewall
}

func isVpnServiceMode(mode string, settingsJSON string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "vpn", "tun", "router":
		// router mode is the TUN too, for the whole network
		return true
	case "proxy", "system-proxy", "system_proxy":
		return false
	}
	root, err := parseSettingsMap(settingsJSON)
	if err != nil {
		return false
	}
	if v, ok := root["router-mode"].(bool); ok && v {
		return true
	}
	if v, ok := root["enable-tun"].(bool); ok {
		return v
	}
	if inbound, ok := root["inbound_options"].(map[string]any); ok {
		if v, ok := inbound["enable_tun"].(bool); ok {
			return v
		}
		if v, ok := inbound["enableTun"].(bool); ok {
			return v
		}
	}
	return false
}

func scanAdminNeededFeatures(settingsJSON string) []*AdminNeededProxy {
	root, err := parseSettingsMap(settingsJSON)
	if err != nil {
		return nil
	}
	var out []*AdminNeededProxy
	if mixedSNIEnabled(root) {
		out = append(out, &AdminNeededProxy{
			Tag:     "tls-tricks",
			Summary: "Mixed SNI case",
			Detail:  "TLS mixed-SNI case needs administrator permission on this platform.",
		})
	}
	// the fake ClientHello is sent with raw packets (config.CanSpoofTLS), except with fake-ttl and embed;
	// without the rights the builder leaves the spoof out
	if spoofSNI(root) != "" && spoofNeedsPrivilege(root) {
		out = append(out, &AdminNeededProxy{
			Tag:     "tls-tricks",
			Summary: "SNI spoof",
			Detail:  "SNI spoof sends raw packets, which needs administrator/root permission.",
		})
	}
	return out
}

func spoofSNI(root map[string]any) string {
	for _, key := range []string{"tls-tricks", "tls_tricks"} {
		if tricks, ok := root[key].(map[string]any); ok {
			for _, field := range []string{"spoof-sni", "spoofSni", "spoof_sni"} {
				if v, ok := tricks[field].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
		}
	}
	return ""
}

// spoofNeedsPrivilege reports whether the SNI spoof method of the settings needs raw packets. An
// unknown method is sent as sing-box's default, wrong-sequence, which does.
func spoofNeedsPrivilege(root map[string]any) bool {
	for _, key := range []string{"tls-tricks", "tls_tricks"} {
		if tricks, ok := root[key].(map[string]any); ok {
			for _, field := range []string{"spoof-method", "spoofMethod", "spoof_method"} {
				if v, ok := tricks[field].(string); ok {
					if config.IsEmbedSpoof(v) {
						return false
					}
					method, err := tlsspoof.ParseMethod(strings.ToLower(strings.TrimSpace(v)))
					return err != nil || tlsspoof.MethodNeedsPrivilege(method)
				}
			}
		}
	}
	return true
}

func mixedSNIEnabled(root map[string]any) bool {
	if tricks, ok := root["tls-tricks"].(map[string]any); ok {
		if v, ok := tricks["mixed-sni-case"].(bool); ok {
			return v
		}
		if v, ok := tricks["mixedSniCase"].(bool); ok {
			return v
		}
	}
	if tricks, ok := root["tls_tricks"].(map[string]any); ok {
		if v, ok := tricks["mixed_sni_case"].(bool); ok {
			return v
		}
	}
	return false
}

func parseSettingsMap(settingsJSON string) (map[string]any, error) {
	if strings.TrimSpace(settingsJSON) == "" {
		return nil, fmt.Errorf("empty settings")
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(settingsJSON), &root); err != nil {
		return nil, err
	}
	return root, nil
}

func adminBgDataDir() string {
	if dir := os.Getenv("HIDDIFY_TUNNEL_DATA"); dir != "" {
		return dir
	}
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("PROGRAMDATA")
		if base == "" {
			base = `C:\ProgramData`
		}
		return filepath.Join(base, "Hiddify", "AdminBgService")
	default:
		return "/var/lib/hiddify-admin-bgservice"
	}
}

func adminBgSecretPath() string {
	return filepath.Join(adminBgDataDir(), "control.secret")
}

func adminBgBuildStampPath() string {
	return filepath.Join(adminBgDataDir(), "build.id")
}

func adminBgServiceReady() bool {
	secret, err := os.ReadFile(adminBgSecretPath())
	if err != nil || len(strings.TrimSpace(string(secret))) < 32 {
		return false
	}
	stamped, err := os.ReadFile(adminBgBuildStampPath())
	if err != nil {
		return false
	}
	want := strings.TrimSpace(string(stamped))
	have := strings.TrimSpace(buildid.Get())
	if want == "" || want == "unset" || have == "" || have == "unset" || want != have {
		return false
	}
	return adminBgServiceAnswers(adminBgServiceAddress) == nil
}

// adminBgServiceAddress is where the VPN service listens; a variable for the tests.
var adminBgServiceAddress = fmt.Sprintf("127.0.0.1:%d", adminBgServicePort)

// errServicePortTaken: the VPN service waits for its port (see adminbgservice), and this says what to do.
var errServicePortTaken = fmt.Errorf("another program uses port %d, which the VPN service needs: close that program and try again", adminBgServicePort)

// adminBgServiceAnswers says whether the VPN service listens at address, and not another program that
// took the port: the service shows the certificate in its folder. Taken for ready, that program had every
// connect fail, and the service was never installed again, which removes a kill switch's firewall it
// left in place.
func adminBgServiceAnswers(address string) error {
	conn, err := net.DialTimeout("tcp", address, 200*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	certificate, err := os.ReadFile(filepath.Join(adminBgDataDir(), "control.crt"))
	if err != nil {
		return nil // the connect says what is wrong with it
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certificate) {
		return nil
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	// the service's gRPC server speaks nothing but h2
	service := tls.Client(conn, &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12, NextProtos: []string{"h2"}})
	if err := service.Handshake(); errors.Is(err, os.ErrDeadlineExceeded) {
		return err // it may be the service, hung
	} else if err != nil {
		return errServicePortTaken
	}
	return nil
}

func waitAdminBgServiceReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if adminBgServiceReady() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if errors.Is(adminBgServiceAnswers(adminBgServiceAddress), errServicePortTaken) {
		return errServicePortTaken
	}
	return fmt.Errorf("the VPN service was installed but did not start with this app build")
}

func ensureAdminBgServiceInstalled(cliPath, ownerUser string) error {
	if adminBgServiceReady() {
		return nil
	}
	if _, err := os.Stat(adminBgSecretPath()); err == nil {
		stamped, _ := os.ReadFile(adminBgBuildStampPath())
		if strings.TrimSpace(string(stamped)) == strings.TrimSpace(buildid.Get()) {
			if err := runCli(cliPath, "admin_bgservice", "start"); err == nil && adminBgServiceReady() {
				return nil
			}
		}
	}
	owner := strings.TrimSpace(ownerUser)
	if owner == "" {
		owner = os.Getenv("USER")
		if owner == "" {
			owner = os.Getenv("USERNAME")
		}
	}
	if owner != "" {
		_ = os.Setenv("HIDDIFY_TUNNEL_OWNER", owner)
	}
	return elevateAdminBgInstall(cliPath, owner)
}

func runCli(cliPath string, args ...string) error {
	cmd := exec.Command(cliPath, args...)
	cmd.Dir = filepath.Dir(cliPath)
	prepareCliCommand(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return explainCliError(cliPath, err)
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func writeAdminBgConnectRequest(req *EnsureAdminBgServiceRequest) (string, error) {
	// Match adminbgservice.ConnectRequest JSON (resources as base64 via encoding/json []byte).
	body := struct {
		ConfigContent      string            `json:"configContent"`
		ConfigName         string            `json:"configName"`
		SettingsJSON       string            `json:"settingsJSON"`
		Resources          map[string][]byte `json:"resources"`
		DisableMemoryLimit bool              `json:"disableMemoryLimit"`
		OwnerPID           int32             `json:"ownerPid"`
		ProxyOnly          bool              `json:"proxyOnly"`
	}{
		ConfigContent:      req.GetConfigContent(),
		ConfigName:         req.GetConfigName(),
		SettingsJSON:       req.GetSettingsJson(),
		Resources:          req.GetResources(),
		DisableMemoryLimit: req.GetDisableMemoryLimit(),
		OwnerPID:           req.GetOwnerPid(),
		ProxyOnly:          req.GetProxyOnly(),
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "hiddify-admin-bgservice-*.json")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// errNoAdminPrompt: nothing on this system can ask for the administrator password (Linux without
// pkexec, a password dialog for sudo, or passwordless sudo). Not a refusal: the user has to install something.
var errNoAdminPrompt = errors.New("VPN mode needs pkexec to ask for the administrator password, and it is not installed: " +
	"install the pkexec package (polkit) and try again, or use system proxy mode")

// errNoAdminAgent: an administrator prompt is installed but cannot be shown (Linux: pkexec without a
// polkit agent, and no desktop for sudo's). Not a refusal: the user has to start the app another way.
var errNoAdminAgent = errors.New("could not ask for the administrator password")

// errAdminPromptRefused: the user dismissed the administrator prompt, or the password was wrong.
var errAdminPromptRefused = errors.New("could not install the VPN service; allow the administrator prompt and try again")

func isPermissionDenied(err error) bool {
	if err == nil || errors.Is(err, errNoAdminPrompt) || errors.Is(err, errNoAdminAgent) {
		return false
	}
	if errors.Is(err, errAdminPromptRefused) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"permission denied",
		"access is denied",
		"operation not permitted",
		"user canceled",
		"user cancelled",
		"canceled by the user",
		"cancelled by the user",
		"polkit",
		"not authorized",
		"elevation",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}
