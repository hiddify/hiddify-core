package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/log"
	"github.com/spf13/cobra"
)

var (
	commandExportOutputPath string
	commandExportXray       bool
)

var commandExport = &cobra.Command{
	Use:   "export <config>",
	Short: "Write the proxies of a config as share links, or as an Xray config",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if err := export(args[0]); err != nil {
			log.Fatal(err)
		}
	},
}

func init() {
	commandExport.Flags().StringVarP(&commandExportOutputPath, "output", "o", "", "write result to file path instead of stdout")
	commandExport.Flags().BoolVar(&commandExportXray, "xray", false, "write an Xray config instead of share links")

	mainCommand.AddCommand(commandExport)
}

// export writes the result to stdout or a file, and what it does not have of the config to stderr.
func export(path string) error {
	ctx := libbox.BaseContext(nil)
	input := &config.ReadOptions{Path: path}
	var content []byte
	var skipped ray2sing.SkippedLinks
	tellLost := func(name string, lost []string) {
		if len(lost) > 0 {
			fmt.Fprintf(os.Stderr, "%s: without %s\n", name, strings.Join(lost, ", "))
		}
	}
	if commandExportXray {
		xray, err := config.ExportXray(ctx, input)
		if err != nil {
			return err
		}
		for name, lost := range xray.Lost {
			tellLost(name, lost)
		}
		content, skipped = xray.Config, xray.Skipped
	} else {
		links, err := config.ExportLinks(ctx, input)
		if err != nil {
			return err
		}
		for _, link := range links.Links {
			tellLost(link.Name, link.Lost)
		}
		content, skipped = []byte(links.String()), links.Skipped
	}
	for _, left := range skipped.Links {
		fmt.Fprintf(os.Stderr, "%s: left out, %s\n", left.Name, left.Reason)
	}
	content = append(content, '\n')
	if commandExportOutputPath == "" {
		_, err := os.Stdout.Write(content)
		return err
	}
	outputPath, err := filepath.Abs(filepath.Join(workingDir, commandExportOutputPath))
	if err != nil {
		return err
	}
	return os.WriteFile(outputPath, content, 0o600) // the links carry the passwords
}
