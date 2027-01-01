package config

import (
	"context"
	"encoding/json"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/sagernet/sing-box/option"
)

// ExportLinks writes the proxies of a profile, in any format that is read, as share links. What a link has no
// place for is told with it (ExportedLink.Lost). An encrypted profile is refused (ErrProtected).
func ExportLinks(ctx context.Context, input *ReadOptions) (*ray2sing.ExportedLinks, error) {
	options, err := readForExport(ctx, input)
	if err != nil {
		return nil, err
	}
	return ray2sing.SingboxLinks(options), nil
}

// ExportedXray is a profile as an Xray config.
type ExportedXray struct {
	Config []byte
	// Lost is what Xray has no place for, by the tag of the outbound.
	Lost map[string][]string
	// Skipped are the proxies that Xray can not run.
	Skipped ray2sing.SkippedLinks
}

// ExportXray writes the proxies of a profile as the outbounds of an Xray config. An encrypted profile is refused
// (ErrProtected).
func ExportXray(ctx context.Context, input *ReadOptions) (*ExportedXray, error) {
	options, err := readForExport(ctx, input)
	if err != nil {
		return nil, err
	}
	config, lost, skipped := ray2sing.XrayConfig(options)
	content, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, err
	}
	return &ExportedXray{Config: content, Lost: lost, Skipped: skipped}, nil
}

func readForExport(ctx context.Context, input *ReadOptions) (options *option.Options, err error) {
	defer DeferPanicToError("export", func(recovered error) { options, err = nil, recovered })
	if err := refuseProtected(ctx, input, nil); err != nil {
		return nil, err
	}
	if input.Options != nil {
		return input.Options, nil
	}
	return ParseConfig(ctx, input, false, nil, false)
}
