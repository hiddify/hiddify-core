package cmd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	hcore "github.com/hiddify/hiddify-core/v2/hcore"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

// AppControlFile is what the desktop app writes in its base folder, under grpc/, while it can be
// controlled from the command line: the address of its core and the certificate that core
// presents. The client certificate and key beside it (client.crt, client.key) are the app's own,
// readable only by its user, so only that user can control the app.
const AppControlFile = "app-control.json"

type appControlInfo struct {
	Address           string `json:"address"`
	ServerCertificate string `json:"server_certificate"`
}

var appControlDir string

var commandApp = &cobra.Command{
	Use:   "app <command> [args]",
	Short: "Control the running Hiddify app",
	Long: `Control the running Hiddify app of this user, as its own buttons do.

Commands:
  status                        the connection, the profile, the proxy and the mode
  connect | disconnect | toggle connect or disconnect
  profiles                      the profiles, the active one marked
  profile <name or id>          make a profile the active one
  proxies                       the proxies of the active profile, the selected one marked
  proxy <name>                  select a proxy
  mode <proxy|system-proxy|vpn> change the service mode

The app's folder is found by itself; give it with --app-dir (or HIDDIFY_APP_DIR) for a
portable or custom install.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		message, err := runAppControl(cmd.Context(), args[0], args[1:])
		if message != "" {
			fmt.Fprintln(cmd.OutOrStdout(), message)
		}
		return err
	},
}

func init() {
	commandApp.Flags().StringVar(&appControlDir, "app-dir", os.Getenv("HIDDIFY_APP_DIR"), "the app's base folder (holds grpc/"+AppControlFile+")")
	mainCommand.AddCommand(commandApp)
}

func runAppControl(ctx context.Context, command string, args []string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir, err := findAppDir(appControlDir)
	if err != nil {
		return "", err
	}
	creds, address, err := appControlCredentials(dir)
	if err != nil {
		return "", err
	}
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(creds))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	response, err := hcore.NewCoreClient(conn).AppControl(ctx, &hcore.AppControlRequest{Command: command, Args: args})
	if err != nil {
		if s, ok := status.FromError(err); ok {
			return "", errors.New(s.Message())
		}
		return "", err
	}
	if !response.GetOk() {
		return "", errors.New(response.GetMessage())
	}
	return response.GetMessage(), nil
}

// appControlCredentials are the mTLS credentials of the app's own client, trusting only the
// certificate its core presents, and the core's address.
func appControlCredentials(dir string) (credentials.TransportCredentials, string, error) {
	grpcDir := filepath.Join(dir, "grpc")
	raw, err := os.ReadFile(filepath.Join(grpcDir, AppControlFile))
	if err != nil {
		return nil, "", fmt.Errorf("the app is not running here (%w)", err)
	}
	var info appControlInfo
	if err := json.Unmarshal(raw, &info); err != nil || info.Address == "" || info.ServerCertificate == "" {
		return nil, "", fmt.Errorf("unreadable %s", filepath.Join(grpcDir, AppControlFile))
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(info.ServerCertificate)) {
		return nil, "", fmt.Errorf("no certificate in %s", filepath.Join(grpcDir, AppControlFile))
	}
	client, err := tls.LoadX509KeyPair(filepath.Join(grpcDir, "client.crt"), filepath.Join(grpcDir, "client.key"))
	if err != nil {
		return nil, "", fmt.Errorf("read the app's client certificate: %w", err)
	}
	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{client},
		RootCAs:      pool,
		ServerName:   "127.0.0.1",
		MinVersion:   tls.VersionTLS12,
	}), info.Address, nil
}

// findAppDir is the app's base folder: the one given, or among those the app uses on this
// system, the one whose app wrote its control file last.
func findAppDir(given string) (string, error) {
	if given != "" {
		return given, nil
	}
	var found []string
	for _, pattern := range appDirPatterns() {
		matches, _ := filepath.Glob(filepath.Join(pattern, "grpc", AppControlFile))
		found = append(found, matches...)
	}
	if len(found) == 0 {
		return "", errors.New("the app is not running, or its folder was not found: give it with --app-dir")
	}
	sort.SliceStable(found, func(i, j int) bool { return modTime(found[i]).After(modTime(found[j])) })
	return filepath.Dir(filepath.Dir(found[0])), nil
}

func modTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// appDirPatterns are where the app keeps its base folder (Flutter's application support folder),
// as globs: by OS, and the portable Windows zip, whose data folder is beside its app folder.
func appDirPatterns() []string {
	home, _ := os.UserHomeDir()
	var patterns []string
	switch runtime.GOOS {
	case "linux":
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(home, ".local", "share")
		}
		// the GTK runner sets no application id for path_provider, which then uses the binary name
		patterns = append(patterns, filepath.Join(data, "hiddify"), filepath.Join(data, "app.hiddify.com"))
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			patterns = append(patterns, filepath.Join(appData, "Hiddify", "*"))
		}
	case "darwin":
		patterns = append(patterns,
			filepath.Join(home, "Library", "Application Support", "*"),
			filepath.Join(home, "Library", "Containers", "*", "Data", "Library", "Application Support", "*"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		patterns = append(patterns, filepath.Join(dir, "..", "data"), filepath.Join(dir, "data"))
	}
	return patterns
}
