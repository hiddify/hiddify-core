package hcore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/option"
)

// appliedConfig is what the running engine was last asked to run, so that a hot reload that asks
// for the same leaves it alone. static.lock guards it.
var appliedConfig []byte

// appliedRequest is the startRequestKey of what appliedConfig was built from. static.lock guards it.
var appliedRequest []byte

// startRequestKey tells what a config is built from, the profile, the profile of the chain hop and the
// settings, from another one,
// without building it: for a reload that has no room for a second config (needsRoomToReload). Taken
// before the build, which may change the settings. Nil where no reload needs it, or when it can not be
// told, which counts as changed.
func startRequestKey(in *StartRequest, hopt *config.HiddifyOptions) []byte {
	if in == nil || !oomKillerEnabled() {
		return nil
	}
	settings, err := json.Marshal(hopt)
	if err != nil {
		return nil
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\n%t\n%q\n%d\n%s\n", settings, in.EnableRawConfig, in.ConfigPath, len(in.ConfigContent), in.ConfigContent)
	if in.ConfigPath != "" {
		file, err := os.Open(in.ConfigPath)
		if err != nil {
			return nil
		}
		defer file.Close()
		if _, err := io.Copy(hash, file); err != nil {
			return nil
		}
	}
	hop, err := config.ChainProfileContent(static.BaseContext, hopt)
	if err != nil {
		return nil
	}
	fmt.Fprintf(hash, "\n%d\n", len(hop))
	hash.Write(hop)
	return hash.Sum(nil)
}

// asksWhatRuns says whether the request is for what the engine runs already.
func asksWhatRuns(in *StartRequest, hopt *config.HiddifyOptions) bool {
	in, err := loadLastStartRequestIfNeeded(in)
	if err != nil {
		return false
	}
	key := startRequestKey(in, hopt)
	return key != nil && bytes.Equal(key, appliedRequest)
}

// runningConfigKey tells a built config, and the system proxy taken out of it, from another one; nil
// when the config can not be written, or a stop is asked for meanwhile, which counts as changed. It is a
// hash: the text itself of a long profile is 700 KB, kept as long as the engine runs.
func runningConfigKey(ctx context.Context, options *option.Options, delegated *config.SystemProxyTarget) []byte {
	ctx, release := untilStopped(ctx)
	defer release()
	key, err := config.HashOptions(ctx, options)
	if err != nil {
		return nil
	}
	if delegated != nil {
		key = fmt.Appendf(key, "\n%+v", *delegated)
	}
	return key
}
