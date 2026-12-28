package hcore

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/db"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	hutils "github.com/hiddify/hiddify-core/v2/hutils"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
)

func BuildConfigJson(ctx context.Context, in *StartRequest) (string, error) {
	Log(LogLevel_DEBUG, LogType_CORE, "Stating Service ")
	hopt := static.settings()
	if isProtectedContent(ctx, in) || config.ChainProfileProtected(ctx, hopt) {
		return "", config.ErrProtected
	}

	parsedContent, err := buildConfigWith(ctx, in, hopt)
	if err != nil {
		return "", err
	}
	res, err := parsedContent.MarshalJSONContext(ctx)
	return string(res), err
}

func BuildConfig(ctx context.Context, in *StartRequest) (*option.Options, error) {
	return buildConfigWith(ctx, in, static.settings())
}

func buildConfigWith(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (*option.Options, error) {
	Log(LogLevel_DEBUG, LogType_CORE, "Building Config...")

	readOpt := &config.ReadOptions{Content: in.ConfigContent, Path: in.ConfigPath}
	if !in.EnableRawConfig {
		// hcontent, err := json.MarshalIndent(hopt, "", " ")
		// if err != nil {
		// 	return nil, err
		// }

		// Log(LogLevel_DEBUG, LogType_CORE, "Building config ", string(hcontent))
		// Log(LogLevel_DEBUG, LogType_CORE, "Building config ")
		return config.BuildConfig(ctx, hopt, readOpt)
	}
	options, err := config.ReadSingOptions(ctx, readOpt)
	if err != nil {
		return nil, err
	}
	config.KeepInItsPlace(ctx, options)
	return options, nil
}

// Parse over gRPC: a profile that can not be read is told in the response, FAILED with the reason,
// not as an error of the call. gRPC drops the response of a call that fails, so the app took the
// profile's error for an unexpected failure of the core, and read the profile a second time.
func (s *CoreService) Parse(ctx context.Context, in *ParseRequest) (*ParseResponse, error) {
	response, err := Parse(libbox.FromContext(ctx, nil), in)
	if err != nil && response != nil {
		return response, nil
	}
	return response, err
}

// Parse reads a profile. A panic while reading it is the profile's error: it is returned, so the
// profile is not taken for a valid one, and it does not touch the running core.
func Parse(ctx context.Context, in *ParseRequest) (response *ParseResponse, err error) {
	defer config.DeferPanicToError("parse", func(recovered error) {
		Log(LogLevel_ERROR, LogType_CONFIG, recovered.Error())
		response = &ParseResponse{ResponseCode: hcommon.ResponseCode_FAILED, Message: recovered.Error()}
		err = recovered
	})

	path := in.TempPath
	if path == "" {
		path = in.ConfigPath
	}

	return parseProtected(ctx, in, path)
}

func (s *CoreService) ChangeHiddifySettings(ctx context.Context, in *ChangeHiddifySettingsRequest) (*CoreInfoResponse, error) {
	return ChangeHiddifySettings(in, true)
}

// settingsChange has one change of the settings at a time, so that the ones kept are the ones in use.
// A start does not wait for it.
var settingsChange sync.Mutex

// ChangeHiddifySettings replaces the settings, and keeps them for the next Setup with insert. Ones that
// can not be read change nothing: the ones before stay, in use and kept.
func ChangeHiddifySettings(in *ChangeHiddifySettingsRequest, insert bool) (*CoreInfoResponse, error) {
	options := config.DefaultHiddifyOptions()
	if in.HiddifySettingsJson != "" {
		if err := readHiddifySettings(in.HiddifySettingsJson, options); err != nil {
			return nil, err
		}
	}
	settingsChange.Lock()
	defer settingsChange.Unlock()
	if insert && in.HiddifySettingsJson != "" {
		settings := db.GetTable[hcommon.AppSettings]()
		settings.UpdateInsert(&hcommon.AppSettings{
			Id:    "HiddifySettingsJson",
			Value: in.HiddifySettingsJson,
		})
	}
	useSettings(options)
	return &CoreInfoResponse{}, nil
}

// useSettings puts options in place of the settings; they are not changed after it.
func useSettings(options *config.HiddifyOptions) {
	static.HiddifyOptions.Store(options)
	applyLogLevel(options.LogLevel)
	scheduleLogLevelEnd(options)
}

// restoreHiddifySettings puts the settings kept from an earlier run in use. What does not read in them,
// of another version of the core, is its default: the rest is still what the user chose.
func restoreHiddifySettings(settings string) error {
	options := config.DefaultHiddifyOptions()
	err := readHiddifySettings(settings, options)
	settingsChange.Lock()
	defer settingsChange.Unlock()
	useSettings(options)
	return err
}

// readHiddifySettings reads the settings the app sends into options, over what they hold.
func readHiddifySettings(settings string, options *config.HiddifyOptions) error {
	if err := json.Unmarshal([]byte(settings), options); err != nil {
		return err
	}
	for _, warp := range []*config.WarpOptions{&options.Warp, &options.Warp2} {
		if warp.WireguardConfigStr == "" {
			continue
		}
		if err := json.Unmarshal([]byte(warp.WireguardConfigStr), &warp.WireguardConfig); err != nil {
			return err
		}
	}
	return nil
}

func (s *CoreService) GenerateConfig(ctx context.Context, in *GenerateConfigRequest) (*GenerateConfigResponse, error) {
	return GenerateConfig(libbox.FromContext(ctx, nil), in)
}

// GenerateConfig builds the full config of a profile; a panic while building it is returned as
// the error, and does not touch the running core.
func GenerateConfig(ctx context.Context, in *GenerateConfigRequest) (response *GenerateConfigResponse, err error) {
	defer config.DeferPanicToError("generateConfig", func(recovered error) {
		Log(LogLevel_ERROR, LogType_CONFIG, recovered.Error())
		response, err = nil, recovered
	})
	hopt := static.settings()
	if hopt == nil {
		hopt = config.DefaultHiddifyOptions()
	}
	config, err := config.ParseBuildConfigBytes(ctx, hopt, &config.ReadOptions{Path: in.Path})
	if err != nil {
		return nil, err
	}

	return &GenerateConfigResponse{
		ConfigContent: string(config),
	}, nil
}

func removeTunnelIfNeeded(options *option.Options) (tuninb *option.TunInboundOptions) {
	if hutils.TunAllowed() {
		return nil
	}

	// Create a new slice to hold the remaining inbounds
	newInbounds := make([]option.Inbound, 0, len(options.Inbounds))

	for _, inb := range options.Inbounds {
		if inb.Type == C.TypeTun {
			if d, ok := inb.Options.(option.TunInboundOptions); ok {
				tuninb = &d
			}

		} else {
			newInbounds = append(newInbounds, inb)
		}
	}

	options.Inbounds = newInbounds
	return tuninb
}
