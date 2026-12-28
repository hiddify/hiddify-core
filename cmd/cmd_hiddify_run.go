package cmd

import (
	"fmt"
	"os"

	hcore "github.com/hiddify/hiddify-core/v2/hcore"
	"github.com/sagernet/sing-box/experimental/libbox"

	"github.com/spf13/cobra"
)

var hcommandRun = &cobra.Command{
	Use:   "run",
	Short: "run",
	Args:  cobra.OnlyValidArgs,
	Run:   runCommand,
}

// runListen is where the gRPC API of `run` listens. Several cores run side by side on one machine
// with an address each, or with port 0, which takes a free port (hiddify-app#2625).
var runListen string

func init() {
	addHConfigFlags(hcommandRun)
	hcommandRun.Flags().StringVar(&runListen, "listen", "127.0.0.1:17078", "gRPC listen address (port 0: a free port)")

	mainCommand.AddCommand(hcommandRun)
}

func runCommand(cmd *cobra.Command, args []string) {
	mode := hcore.SetupMode_GRPC_NORMAL_INSECURE
	hcore.SkipRunRecords()
	err := hcore.Setup(
		&hcore.SetupRequest{
			BasePath:          "./tmp",
			WorkingDir:        "./",
			TempDir:           "./tmp",
			FlutterStatusPort: 0,
			Debug:             false,
			Mode:              mode,
			Listen:            runListen,
		}, nil,
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to set up the core: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("gRPC API on %s\n", hcore.GrpcListenAddress(mode))
	// the web UI (clash API) stays on its usual port unless --web-port (or the settings file) moves it
	if !cmd.Flags().Changed("web-port") {
		defaultConfigs.ClashApiPort = 0
	}
	ctx := libbox.BaseContext(nil)
	if err := hcore.RunStandalone(ctx, hiddifySettingPath, configPath, defaultConfigs); err != nil {
		os.Exit(1)
	}
}
