package main

import (
	"github.com/sagernet/sing-ffi/internal/apple"

	"github.com/spf13/cobra"
)

var commandPackage = &cobra.Command{
	Use:   "package <directory>",
	Short: "Prepare a Swift package with a remote XCFramework",
	Args:  cobra.ExactArgs(1),
	RunE:  packageSwift,
}

var (
	packageOutput string
	artifactURL   string
)

func init() {
	flags := commandPackage.Flags()
	flags.StringVarP(&packageOutput, "output", "o", "", "new release directory")
	flags.StringVar(&artifactURL, "url", "", "HTTPS URL for the XCFramework ZIP")
	_ = commandPackage.MarkFlagRequired("output")
	_ = commandPackage.MarkFlagRequired("url")
	mainCommand.AddCommand(commandPackage)
}

func packageSwift(cmd *cobra.Command, args []string) error {
	if err := apple.Package(args[0], packageOutput, artifactURL); err != nil {
		return err
	}
	cmd.Println(packageOutput)
	return nil
}
