package cmd

import (
	"context"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	runtimeDebug "runtime/debug"
	"sort"
	"strings"
	"syscall"
	"time"

	box "github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/common/json/badjson"
	"github.com/sagernet/sing/service"

	"github.com/spf13/cobra"
)

var (
	globalCtx         context.Context
	configPaths       []string
	configDirectories []string
	// allowPrograms: this config is the own one of whoever runs the server, so its Tor outbound may run tor.
	allowPrograms bool
)
var commandRun = &cobra.Command{
	Use:   "srun",
	Short: "Run singbox service",

	Run: func(cmd *cobra.Command, args []string) {
		err := run()
		if err != nil {
			log.Fatal(err)
		}
	},
}

func init() {
	mainCommand.AddCommand(commandRun)
	commandRun.Flags().StringArrayVarP(&configPaths, "config", "c", nil, "set configuration file path")
	commandRun.Flags().StringArrayVarP(&configDirectories, "config-directory", "C", nil, "set configuration directory path")
	allowProgramsFlag(commandRun)
	commandRun.Flags().StringVar(&runStateFile, "state-file", "", "write to this file (JSON) how often the service started, applied a config on SIGHUP without a restart, and refused one")
}

const allowProgramsName = "allow-programs"

// allowProgramsFlag: without it a config runs no program, also here, because srun can run one that somebody else wrote.
func allowProgramsFlag(command *cobra.Command) {
	command.Flags().BoolVar(&allowPrograms, allowProgramsName, false, "let this config run programs of this device, such as tor for a Tor outbound; only for a config you wrote yourself")
}

var runStateFile string

// runState is for the program that sends SIGHUP: exactly one of the numbers goes up for each signal that was handled.
type runState struct {
	// Starts of the service in this process. One more after a SIGHUP: every connection was cut.
	Starts int `json:"starts"`
	// Reloads that cut nothing except what is gone from the config.
	Reloads int `json:"reloads"`
	// Refused configs. The one before them still runs.
	Refused int `json:"refused"`
	// Error says why the last config was refused, why it needed a restart, or what of it cannot be used while the rest runs.
	Error string `json:"error,omitempty"`
}

var state runState

// save replaces the file in one step, so a reader never sees a half of it.
func (s runState) save() {
	if runStateFile == "" {
		return
	}
	content, err := json.Marshal(s)
	if err == nil {
		err = os.WriteFile(runStateFile+".new", content, 0o640)
	}
	if err == nil {
		err = os.Rename(runStateFile+".new", runStateFile)
	}
	if err != nil {
		log.Error(E.Cause(err, "write the state file"))
	}
}

type OptionsEntry struct {
	content []byte
	path    string
	options option.Options
}

func sreadConfigAt(path string) (*OptionsEntry, error) {
	var (
		configContent []byte
		err           error
	)
	if path == "stdin" {
		configContent, err = io.ReadAll(os.Stdin)
	} else {
		configContent, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, E.Cause(err, "read config at ", path)
	}
	options, err := json.UnmarshalExtendedContext[option.Options](globalCtx, configContent)
	if err != nil {
		return nil, E.Cause(err, "decode config at ", path)
	}
	return &OptionsEntry{
		content: configContent,
		path:    path,
		options: options,
	}, nil
}

func readConfig() ([]*OptionsEntry, error) {
	var optionsList []*OptionsEntry
	for _, path := range configPaths {
		optionsEntry, err := sreadConfigAt(path)
		if err != nil {
			return nil, err
		}
		optionsList = append(optionsList, optionsEntry)
	}
	for _, directory := range configDirectories {
		entries, err := os.ReadDir(directory)
		if err != nil {
			return nil, E.Cause(err, "read config directory at ", directory)
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".json") || entry.IsDir() {
				continue
			}
			optionsEntry, err := sreadConfigAt(filepath.Join(directory, entry.Name()))
			if err != nil {
				return nil, err
			}
			optionsList = append(optionsList, optionsEntry)
		}
	}
	sort.Slice(optionsList, func(i, j int) bool {
		return optionsList[i].path < optionsList[j].path
	})
	return optionsList, nil
}

func readConfigAndMerge() (option.Options, error) {
	optionsList, err := readConfig()
	if err != nil {
		return option.Options{}, err
	}
	if len(optionsList) == 1 {
		return optionsList[0].options, nil
	}
	var mergedMessage json.RawMessage
	for _, options := range optionsList {
		mergedMessage, err = badjson.MergeJSON(globalCtx, options.options.RawMessage, mergedMessage, false)
		if err != nil {
			return option.Options{}, E.Cause(err, "merge config at ", options.path)
		}
	}
	var mergedOptions option.Options
	err = mergedOptions.UnmarshalJSONContext(globalCtx, mergedMessage)
	if err != nil {
		return option.Options{}, E.Cause(err, "unmarshal merged config")
	}
	return mergedOptions, nil
}

// readRunOptions is the config as srun runs it.
func readRunOptions() (option.Options, error) {
	options, err := readConfigAndMerge()
	if err != nil {
		return option.Options{}, err
	}
	if disableColor {
		if options.Log == nil {
			options.Log = &option.LogOptions{}
		}
		options.Log.DisableColor = true
	}
	return options, nil
}

func create() (*box.Box, context.CancelFunc, error) {
	options, err := readRunOptions()
	if err != nil {
		return nil, nil, err
	}
	// Its own services: check makes a second instance while this one starts or runs.
	ctx, cancel := context.WithCancel(service.ExtendContext(globalCtx))
	instance, err := box.New(box.Options{
		Context: ctx,
		Options: options,
	})
	if err != nil {
		cancel()
		return nil, nil, E.Cause(err, "create service")
	}
	return instance, cancel, nil
}

func run() error {
	// Two channels: a reload that waits must not take the place of the signal to stop.
	stopSignals := make(chan os.Signal, 1)
	signal.Notify(stopSignals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stopSignals)
	reloadSignals := make(chan os.Signal, 1)
	signal.Notify(reloadSignals, syscall.SIGHUP)
	defer signal.Stop(reloadSignals)
	for {
		select {
		case <-reloadSignals: // the config is read now anyway
		default:
		}
		instance, cancel, err := create()
		if err != nil {
			return err
		}
		reload, err := serve(instance, cancel, stopSignals, reloadSignals)
		if err != nil || !reload {
			return err
		}
	}
}

// hotReload applies the config to the running instance, so the connections of everything that did not change stay.
// It returns false when this change needs a restart.
func hotReload(instance *box.Box) bool {
	var result box.HotReloadResult
	options, err := readRunOptions()
	if err == nil {
		result, err = instance.HotReloadWithResult(globalCtx, &options)
	}
	if err != nil {
		log.Info("restarting: ", err)
		state.Error = err.Error()
		return false
	}
	state.Reloads++
	state.Error = ""
	if len(result.Invalid) > 0 {
		state.Error = E.Errors(result.Invalid...).Error()
	}
	state.save()
	if state.Error != "" {
		log.Error("config reloaded without a restart, but not all of it can be used: ", state.Error)
		return true
	}
	log.Info("config reloaded without a restart")
	return true
}

// serve starts instance and runs it until it is told to stop or to reload, also while it starts: a start that takes long
// is given up for the new config. One that does not end within C.StopTimeout after that ends the program (closeMonitor).
func serve(instance *box.Box, cancel context.CancelFunc, stopSignals <-chan os.Signal, reloadSignals <-chan os.Signal) (reload bool, err error) {
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- instance.Start() }() // it closes the instance when it fails
	starting := true
	for !reload {
		select {
		case err = <-started:
			starting = false
			if err != nil {
				select {
				case <-reloadSignals: // a newer config may be the one that works
					log.Error(E.Cause(err, "start service"))
					return true, nil
				default:
					return false, E.Cause(err, "start service")
				}
			}
			runtimeDebug.FreeOSMemory()
			state.Starts++
			state.save()
			continue
		case <-reloadSignals:
			err = check(false)
			if err != nil {
				log.Error(E.Cause(err, "reload service"))
				state.Refused++
				state.Error = err.Error()
				state.save()
				continue
			}
			if !starting && hotReload(instance) {
				continue
			}
			reload = true
		case <-stopSignals:
		}
		break
	}
	cancel()
	closeCtx, closed := context.WithCancel(context.Background())
	defer closed()
	go closeMonitor(closeCtx)
	if starting && <-started != nil {
		return reload, nil
	}
	err = instance.Close()
	if err != nil && !reload {
		log.Error(E.Cause(err, "sing-box did not closed properly"))
	}
	return reload, nil
}

func closeMonitor(ctx context.Context) {
	time.Sleep(C.StopTimeout)
	select {
	case <-ctx.Done():
		return
	default:
	}
	log.Fatal("sing-box did not close!")
}
