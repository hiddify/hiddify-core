package hcore

import (
	"context"
	"errors"
	"fmt"
	"io/ioutil"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"

	"github.com/sagernet/sing-box/option"
)

func RunStandalone(ctx context.Context, hiddifySettingPath string, configPath string, defaultConfig config.HiddifyOptions) error {
	fmt.Println("Running in standalone mode")
	// before the start: a signal while it runs ended the process with what it had set up in place, in
	// router mode the routing of the whole network
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	return runStandalone(ctx, signals, hiddifySettingPath, configPath, defaultConfig)
}

// runStandalone runs the core until a signal comes, also while it starts.
func runStandalone(ctx context.Context, signals chan os.Signal, hiddifySettingPath string, configPath string, defaultConfig config.HiddifyOptions) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- beginStandalone(ctx, hiddifySettingPath, configPath, defaultConfig) }()
	select {
	case err := <-started:
		if err != nil {
			return err
		}
		fmt.Printf("Waiting for CTRL+C to stop\n")
		<-signals
	case <-signals:
	}
	signal.Stop(signals) // a second one ends a stop that hangs
	fmt.Printf("CTRL+C recived-->stopping\n")
	cancel() // a start or an update under way gives up, and none begins after the stop
	_, err := Stop()
	return err
}

// beginStandalone starts the core with the config at configPath, and its updates.
func beginStandalone(ctx context.Context, hiddifySettingPath string, configPath string, defaultConfig config.HiddifyOptions) error {
	current, err := readAndBuildConfig(ctx, hiddifySettingPath, configPath, &defaultConfig)
	if err != nil {
		fmt.Printf("Error in read and build config %v", err)
		return err
	}
	// the start sees the settings the config was built with: router mode, for one
	static.HiddifyOptions.Store(current.HiddifyHiddifyOptions)

	_, err = startStandalone(ctx, current)
	if err != nil {
		fmt.Printf("Error in start service %v", err)
		return err
	}
	go updateConfigInterval(ctx, current, hiddifySettingPath, configPath)
	return nil
}

type ConfigResult struct {
	Config string
	// Protected: Config was built from an encrypted profile, so it is never saved or logged.
	Protected             bool
	RefreshInterval       int
	HiddifyHiddifyOptions *config.HiddifyOptions
}

func readAndBuildConfig(ctx context.Context, hiddifySettingPath string, configPath string, defaultConfig *config.HiddifyOptions) (ConfigResult, error) {
	var result ConfigResult

	result, err := readConfigContent(ctx, configPath)
	if err != nil {
		return result, err
	}

	hiddifyconfig := config.DefaultHiddifyOptions()

	if defaultConfig != nil {
		hiddifyconfig = defaultConfig
	}

	if hiddifySettingPath != "" {
		hiddifyconfig, err = ReadHiddifyOptionsAt(hiddifySettingPath)
		if err != nil {
			return result, err
		}
		// --router holds with a settings file too (the docker image's ROUTER_MODE, the OpenWrt mode)
		if defaultConfig != nil && defaultConfig.RouterMode {
			hiddifyconfig.RouterMode = true
		}
		// --web-port holds with a settings file too, so several cores run side by side
		if defaultConfig != nil && defaultConfig.ClashApiPort != 0 {
			hiddifyconfig.ClashApiPort = defaultConfig.ClashApiPort
		}
		// and --web-secret, or the web UI asked for another one than the command line gave
		if defaultConfig != nil && defaultConfig.ClashApiSecret != "" {
			hiddifyconfig.ClashApiSecret = defaultConfig.ClashApiSecret
		}
	}

	result.HiddifyHiddifyOptions = hiddifyconfig
	result.Protected = config.Protected(ctx, []byte(result.Config)) || config.ChainProfileProtected(ctx, hiddifyconfig)
	result.Config, err = buildStandaloneConfig(ctx, &config.ReadOptions{Content: result.Config}, result.HiddifyHiddifyOptions)
	if err != nil {
		return result, err
	}

	return result, nil
}

// standaloneDownloadLimit is how long a download of the subscription may take, its body included; a
// variable for the tests.
var standaloneDownloadLimit = 2 * time.Minute

func readConfigContent(ctx context.Context, configPath string) (ConfigResult, error) {
	var content string
	var refreshInterval int

	if strings.HasPrefix(configPath, "http://") || strings.HasPrefix(configPath, "https://") {
		client := &http.Client{Timeout: standaloneDownloadLimit}

		// Create a new request
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, configPath, nil)
		if err != nil {
			fmt.Println("Error creating request:", err)
			return ConfigResult{}, err
		}
		req.Header.Set("User-Agent", "HiddifyNext/4.0.0("+runtime.GOOS+") like ClashMeta v2ray sing-box")
		resp, err := client.Do(req)
		if err != nil {
			fmt.Println("Error making GET request:", err)
			return ConfigResult{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return ConfigResult{}, fmt.Errorf("the subscription server answered %s", resp.Status)
		}

		body, err := ioutil.ReadAll(resp.Body)
		if err != nil {
			return ConfigResult{}, fmt.Errorf("failed to read config body: %w", err)
		}
		content = string(body)
		refreshInterval, _ = extractRefreshInterval(resp.Header, content)
		fmt.Printf("Refresh interval: %d\n", refreshInterval)

	} else {
		data, err := ioutil.ReadFile(configPath)
		if err != nil {
			return ConfigResult{}, fmt.Errorf("failed to read config file: %w", err)
		}
		content = string(data)
	}

	return ConfigResult{
		Config:          content,
		RefreshInterval: refreshInterval,
	}, nil
}

func extractRefreshInterval(header http.Header, bodyStr string) (int, error) {
	refreshIntervalStr := header.Get("profile-update-interval")
	if refreshIntervalStr != "" {
		refreshInterval, err := strconv.Atoi(refreshIntervalStr)
		if err != nil {
			return 0, fmt.Errorf("failed to parse refresh interval from header: %w", err)
		}
		return refreshInterval, nil
	}

	lines := strings.Split(bodyStr, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//profile-update-interval:") || strings.HasPrefix(line, "#profile-update-interval:") {
			parts := strings.SplitN(line, ":", 2)
			str := strings.TrimSpace(parts[1])
			refreshInterval, err := strconv.Atoi(str)
			if err != nil {
				return 0, fmt.Errorf("failed to parse refresh interval from body: %w", err)
			}
			return refreshInterval, nil
		}
	}
	return 0, nil
}

// standaloneClashApiPort is the web UI's port when the settings give none (the docker image exposes it).
const standaloneClashApiPort = 16756

// buildStandaloneConfig builds the config of RunStandalone; the caller has set the core up.
func buildStandaloneConfig(ctx context.Context, ropt *config.ReadOptions, hopts *config.HiddifyOptions) (string, error) {
	// the web UI is always served here, so the builder has to give its secret (the settings', or one
	// made for this process) also with settings that do not name the clash API
	withClashAPI := *hopts
	withClashAPI.EnableClashApi = true
	finalconfig, err := config.ParseBuildConfig(ctx, &withClashAPI, ropt)
	if err != nil {
		return "", fmt.Errorf("failed to parse config content: %w", err)
	}
	// without it anyone on the network could control the core once connections from LAN are allowed
	secret := finalconfig.Experimental.ClashAPI.Secret

	finalconfig.Log.Output = ""
	finalconfig.Experimental = &option.ExperimentalOptions{
		ClashAPI: &option.ClashAPIOptions{
			ExternalUI: "webui",
			Secret:     secret,
		},
	}
	// the port of the settings (--web-port), so several cores can run side by side (hiddify-app#2625)
	port := hopts.ClashApiPort
	if port == 0 {
		port = standaloneClashApiPort
	}
	host := "127.0.0.1"
	if hopts.AllowConnectionFromLAN {
		host = "0.0.0.0"
	}
	finalconfig.Experimental.ClashAPI.ExternalController = net.JoinHostPort(host, strconv.Itoa(int(port)))

	fmt.Printf("Open http://localhost:%d/ui/?secret=%s in your browser\n", port, url.QueryEscape(secret))

	configStr, err := finalconfig.MarshalJSONContext(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to convert config to JSON: %w", err)
	}

	return string(configStr), nil
}

// maxRefreshInterval is the longest wait between two updates, in hours: a year. A provider's larger
// number means never, and overflowed to no wait at all.
const maxRefreshInterval = 365 * 24

// refreshHour is the unit of the interval; a variable for the tests.
var refreshHour = time.Hour

// refreshWait is the wait before the next update: the interval of the last answer, or the one before it
// when that gave none.
func refreshWait(interval int, before time.Duration) time.Duration {
	if interval <= 0 {
		return before
	}
	return time.Duration(min(interval, maxRefreshInterval)) * refreshHour
}

func updateConfigInterval(ctx context.Context, current ConfigResult, hiddifySettingPath string, configPath string) {
	wait := refreshWait(current.RefreshInterval, 0)
	if wait <= 0 {
		return
	}

	down := false
	for {
		wait = refreshWait(current.RefreshInterval, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		new, err := readAndBuildConfig(ctx, hiddifySettingPath, configPath, current.HiddifyHiddifyOptions)
		if err != nil {
			continue
		}
		if new.Config == current.Config && !down {
			current = new
			continue
		}
		if current, down, err = switchStandalone(ctx, current, new); err != nil {
			return
		}
	}
}

// switchStandalone runs the config of new in place of current's, and returns the one to compare the
// next refresh with. A config that does not start leaves current's running again, or a router's
// network would stay without its proxy until somebody restarted the core; it stays current, so the
// next refresh tries the new one again. down: neither started. The error is a stop asked for
// meanwhile: nothing is to be started after it.
func switchStandalone(ctx context.Context, current, new ConfigResult) (_ ConfigResult, down bool, _ error) {
	Stop()
	_, err := startStandalone(ctx, new)
	if err == nil {
		return new, false, nil
	}
	if errors.Is(err, errStopped) || ctx.Err() != nil {
		return current, true, err
	}
	Log(LogLevel_ERROR, LogType_CORE, "the updated config did not start, going back to the one before: ", err.Error())
	if _, err = startStandalone(ctx, current); err == nil {
		return current, false, nil
	}
	if errors.Is(err, errStopped) || ctx.Err() != nil {
		return current, true, err
	}
	Log(LogLevel_ERROR, LogType_CORE, "the config before did not start either: ", err.Error())
	return current, true, nil
}

// startStandalone starts a built config; a variable for the tests.
var startStandalone = func(ctx context.Context, it ConfigResult) (*CoreInfoResponse, error) {
	if it.Protected {
		ctx = withProtectedSource(ctx)
	}
	return StartService(ctx, &StartRequest{
		ConfigContent:          it.Config,
		DelayStart:             false,
		EnableOldCommandServer: false,
		DisableMemoryLimit:     false,
		EnableRawConfig:        true,
	})
}

// ReadHiddifyOptionsAt reads a settings file over the defaults: what it does not name keeps its default,
// as in the settings the app sends.
func ReadHiddifyOptionsAt(path string) (*config.HiddifyOptions, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	options := config.DefaultHiddifyOptions()
	if err := readHiddifySettings(string(content), options); err != nil {
		return nil, err
	}
	return options, nil
}
