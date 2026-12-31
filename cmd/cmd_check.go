package cmd

import (
	"context"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/protocol/hiddify/hinvalid"
	"github.com/sagernet/sing/service"

	"github.com/spf13/cobra"
)

var commandCheck = &cobra.Command{
	Use:   "scheck",
	Short: "Check a config of srun without running it",
	Run: func(cmd *cobra.Command, args []string) {
		err := check(true)
		if err != nil {
			log.Fatal(err)
		}
	},
	Args: cobra.NoArgs,
}

func init() {
	mainCommand.AddCommand(commandCheck)
	commandCheck.Flags().StringArrayVarP(&configPaths, "config", "c", nil, "set configuration file path")
	commandCheck.Flags().StringArrayVarP(&configDirectories, "config-directory", "C", nil, "set configuration directory path")
}

// check makes an instance of the config without starting it. When strict, a broken outbound or endpoint is an error too. srun
// starts without it, so a reload must not refuse it: no change of the users would ever be applied.
func check(strict bool) error {
	options, err := readConfigAndMerge()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(service.ExtendContext(globalCtx))
	instance, err := box.New(box.Options{
		Context: ctx,
		Options: options,
	})
	if err == nil {
		if strict {
			err = firstInvalid(instance)
		}
		instance.Close()
	}
	cancel()
	return err
}

// firstInvalid finds what the box replaced by a stand-in. That keeps an app going with the other servers of a subscription, but whoever checks a
// config wants to know: a server would start without its WireGuard, and say nothing.
func firstInvalid(instance *box.Box) error {
	all := instance.Outbound().Outbounds()
	for _, endpoint := range instance.Endpoint().Endpoints() {
		all = append(all, endpoint)
	}
	for _, outbound := range all {
		switch invalid := outbound.(type) {
		case *hinvalid.Outbound:
			return invalid.InvalidOptions.Err
		case *hinvalid.Endpoint:
			return invalid.InvalidOptions.Err
		}
	}
	return nil
}
