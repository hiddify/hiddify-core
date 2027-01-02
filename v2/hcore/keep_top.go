package hcore

import (
	"context"
	"errors"
	"fmt"

	"github.com/sagernet/sing-box/common/monitoring"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"

	"github.com/hiddify/hiddify-core/v2/config"
)

// Keep chosen: with keep-tags set, the proxies of the profile the user chose run, and only them
// (and the ones they go through), as long as any of them is still in the profile.
//
// Keep top: with keep-top set and a profile with more proxies than that, the core uses only the
// fastest of them, and the one the user selected. The core does all of it by itself (sing-box's
// keep top, see config.ApplyKeepTop and the monitoring's h_keep_top.go): the config keeps every
// proxy, as lazy outbounds that exist only while something goes through them, and the monitoring
// goes through them a few at a time and leaves all but the fastest at rest. Nothing is reloaded
// for it. Here is only what turns it on, and what the app is told while it looks.
//
// Keep top manages the proxies that can be lazy (config.LazyProxyTags): the outbounds, and the
// client endpoints (WireGuard, OpenVPN, WARP, ...). The endpoints in server mode, the outbounds
// that search before they work (Psiphon, the DNS tunnels) and the extra security and unblocker
// hops run for the whole run, as without keep top.

// buildRunningConfig builds the config the core runs. A core that delegates the system proxy (see
// config.InboundOptions.DelegateSystemProxy) takes it out of the config here and returns its
// address, which is recorded (recordDelegatedSystemProxy) once the engine runs the config. It gives up
// with an error once the operation running with ctx should (contextErr): a long profile takes seconds.
func buildRunningConfig(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (*option.Options, *config.SystemProxyTarget, error) {
	ctx, release := untilStopped(ctx)
	defer release()
	hopt, err := preparePanel(hopt)
	if err != nil {
		return nil, nil, err
	}
	options, err := buildConfigToRun(ctx, in, hopt)
	if err != nil {
		return nil, nil, err
	}
	if !in.EnableRawConfig { // a raw config runs as the user wrote it
		freeClashAPIPort(options, static.startedService.Load() != nil)
		fitAppleKillSwitch(options, static.globalPlatformInterface)
	}
	return options, takeDelegatedSystemProxy(options, hopt), nil
}

// fitAppleKillSwitch changes a TUN stack that cannot run under Apple's kill switch
// (config.AppleKillSwitchStack). It asks the tunnel, not the settings: a start from the widget or
// On-Demand reuses the settings of the last connect, and the kill switch may be newer than them.
func fitAppleKillSwitch(options *option.Options, platform libbox.PlatformInterface) {
	if platform == nil || !platform.UnderNetworkExtension() || !platform.IncludeAllNetworks() {
		return
	}
	if replaced := config.AppleKillSwitchStack(options); replaced != "" {
		Log(LogLevel_WARNING, LogType_CORE, fmt.Sprintf("kill switch: the %q TUN stack does not work with it on Apple systems; the default one runs instead", replaced))
	}
}

func buildConfigToRun(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (*option.Options, error) {
	options, err := buildConfigToRunUnprotected(ctx, in, hopt)
	if err != nil {
		if isProtectedContent(ctx, in) {
			err = protectedConfigError(ctx, in, err)
		}
		return nil, err
	}
	// an encrypted profile behind the chain hop is protected as an encrypted main profile is
	protectRun(ctx, isProtectedContent(ctx, in) || config.ChainProfileProtected(ctx, hopt), options)
	return options, nil
}

func buildConfigToRunUnprotected(ctx context.Context, in *StartRequest, hopt *config.HiddifyOptions) (_ *option.Options, err error) {
	var hop config.ChainHopItems
	ctx = config.WithChainHopItems(ctx, &hop)
	defer func() {
		if err == nil {
			rememberChainHop(hop)
		}
	}()
	if hopt == nil {
		return nil, errors.New("HiddifyOptions not initialized")
	}
	if in.EnableRawConfig { // a raw config keeps the tags the user wrote
		return buildConfigWith(ctx, in, hopt)
	}
	watch := newStopwatch("config")
	input, err := config.ReadSingOptions(ctx, &config.ReadOptions{Content: in.ConfigContent, Path: in.ConfigPath})
	if err != nil {
		return nil, err
	}
	watch.step("reading the profile")
	if err := contextErr(ctx); err != nil {
		return nil, err
	}
	stableProfileTags(ctx, profileKey(in), input)
	watch.step("keeping the tags")
	if err := contextErr(ctx); err != nil {
		return nil, err
	}
	// helpers run only for others to go through: in no group, so nothing picks them
	helpers, byHand := config.RunOnlyChosen(ctx, input, hopt, func(warning bool, message string) {
		level := LogLevel_INFO
		if warning {
			level = LogLevel_WARNING
		}
		Log(level, LogType_CORE, message)
	})
	var candidates []string
	if !byHand { // the ones the user chose all run, whatever keep top says
		candidates = config.LazyProxyTags(input)
	}
	if err := contextErr(ctx); err != nil {
		return nil, err
	}
	options, err := config.BuildConfig(ctx, hopt, &config.ReadOptions{Options: input, Helpers: helpers})
	if err != nil {
		return nil, err
	}
	watch.step("building")
	if err := contextErr(ctx); err != nil {
		return nil, err
	}
	if managed := config.ApplyKeepTop(options, hopt, candidates, helpers); managed > 0 {
		Log(LogLevel_INFO, LogType_CORE, fmt.Sprintf("keep top: the core finds the fastest of %d proxies and leaves the others at rest", managed))
	}
	return options, nil
}

// keepTopConnectivity is the state of the core by its proxies, with keep top: while its first
// pick still has proxies to test, the ones in use all timing out does not mean none is available.
func keepTopConnectivity(h *HiddifyInstance, state CoreStates) CoreStates {
	if state != CoreStates_NO_AVAILABLE_PROXIES {
		return state
	}
	if ctx := h.Context(); ctx != nil {
		if monitor := monitoring.Get(ctx); monitor != nil && monitor.KeepTopSearching() {
			return CoreStates_WAITING
		}
	}
	return state
}
