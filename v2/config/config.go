package config

import (
	context "context"

	"github.com/hiddify/hiddify-core/v2/confenc"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

type ReadOptions struct {
	Path    string
	Content string
	Options *option.Options
	// Helpers are the tags of the proxies that run only because another one goes through them
	// (HelperProxies): BuildConfig puts them in no group, so nothing picks or lists them.
	Helpers map[string]bool
}

func ReadSingOptions(ctx context.Context, opt *ReadOptions) (*option.Options, error) {
	if opt.Options != nil {
		return opt.Options, nil
	}
	if err := context.Cause(ctx); err != nil { // reading a long profile takes seconds
		return nil, err
	}
	content, err := ReadContent(ctx, opt)
	if err != nil {
		return nil, err
	}
	// a stored profile may be an encrypted config: opened in memory, never written back
	if confenc.Detect(content) != confenc.None {
		opened, err := confenc.Open(content, "")
		if err != nil {
			return nil, err
		}
		if opened.Protection == confenc.Full { // the inner content may be any format
			return parseConfigContent(ctx, opened.Content, false, nil, false)
		}
		content = opened.Content
	}
	var options option.Options
	err = options.UnmarshalJSONContext(ctx, content)
	return &options, err
}

// BuildConfigJson is BuildConfig as text; an encrypted profile is refused (ErrProtected).
func BuildConfigJson(ctx context.Context, configOpt *HiddifyOptions, input *ReadOptions) ([]byte, error) {
	if err := refuseProtected(ctx, input, configOpt); err != nil {
		return nil, err
	}
	options, err := BuildConfig(ctx, configOpt, input)
	if err != nil {
		return nil, err
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		return nil, err
	}

	return options.MarshalJSONContext(ctx)

}

// ParseBuildConfigBytes is ParseBuildConfig as text; an encrypted profile is refused (ErrProtected).
func ParseBuildConfigBytes(ctx context.Context, hopts *HiddifyOptions, input *ReadOptions) ([]byte, error) {
	if err := refuseProtected(ctx, input, hopts); err != nil {
		return nil, err
	}
	options, err := ParseBuildConfig(ctx, hopts, input)
	if err != nil {
		return nil, err
	}
	return options.MarshalJSONContext(ctx)
}
func ParseBuildConfig(ctx context.Context, hopts *HiddifyOptions, input *ReadOptions) (*option.Options, error) {
	options := input.Options
	if options == nil {
		var err error
		options, err = ParseConfig(ctx, input, false, hopts, false)
		if err != nil {
			return nil, err
		}

	}
	return BuildConfig(ctx, hopts, &ReadOptions{Options: options})
}
