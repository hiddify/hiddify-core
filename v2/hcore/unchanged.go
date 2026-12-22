package hcore

import (
	"context"
	"fmt"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/option"
)

// appliedConfig is what the running engine was last asked to run, so that a hot reload that asks
// for the same leaves it alone. static.lock guards it.
var appliedConfig []byte

// runningConfigKey is a built config and the system proxy taken out of it; nil when the config can
// not be written, which counts as changed.
func runningConfigKey(ctx context.Context, options *option.Options, delegated *config.SystemProxyTarget) []byte {
	content, err := options.MarshalJSONContext(ctx)
	if err != nil {
		return nil
	}
	if delegated != nil {
		content = fmt.Appendf(content, "\n%+v", *delegated)
	}
	return content
}
