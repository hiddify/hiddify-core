package config

import (
	"time"

	"github.com/sagernet/sing/common/json/badoption"

	"github.com/sagernet/sing-box/option"
)

// psiphonKeepServerGrace is how long a Psiphon outbound waits for the server of its last tunnel
// with psiphon-keep-server on, before it tries other servers too (the tunnel core's own head start
// is 1s). Behind the main proxy (extra security) a Psiphon handshake often takes several seconds,
// so 1s lets another server win and changes the exit IP; 10s covers a slow handshake, and costs
// at most that much when the last server is gone or blocked.
const psiphonKeepServerGrace = 10 * time.Second

// psiphonKeepServer gives every Psiphon outbound, the chain hop's and the profile's own, the
// longer head start for its last server when the user asked to keep the exit IP
// (hiddify-app#2935). A head start the profile set itself is kept.
func psiphonKeepServer(outbounds []option.Outbound, opt HiddifyOptions) {
	if !opt.PsiphonKeepServer {
		return
	}
	for _, outbound := range outbounds {
		psiphon, ok := outbound.Options.(*option.PsiphonOutboundOptions)
		if !ok || psiphon.ServerAffinityGracePeriod != 0 {
			continue
		}
		psiphon.ServerAffinityGracePeriod = badoption.Duration(psiphonKeepServerGrace)
	}
}
