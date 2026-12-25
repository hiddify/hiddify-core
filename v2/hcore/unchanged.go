package hcore

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/option"
)

// appliedConfig is what the running engine was last asked to run, so that a hot reload that asks
// for the same leaves it alone. static.lock guards it.
var appliedConfig []byte

// runningConfigKey tells a built config, and the system proxy taken out of it, from another one; nil
// when the config can not be written, which counts as changed. It is a hash: the text itself of a long
// profile is 700 KB, kept as long as the engine runs.
func runningConfigKey(ctx context.Context, options *option.Options, delegated *config.SystemProxyTarget) []byte {
	content, err := options.MarshalJSONContext(ctx)
	if err != nil {
		return nil
	}
	if delegated != nil {
		content = fmt.Appendf(content, "\n%+v", *delegated)
	}
	key := sha256.Sum256(content)
	return key[:]
}
