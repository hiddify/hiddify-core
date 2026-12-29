package hcore

import (
	"context"
	"fmt"
	"sync"

	"github.com/sagernet/sing-box/option"

	"github.com/hiddify/hiddify-core/v2/config"
)

// The profile's proxies keep their tags across its updates (see config.StableProxyTags), so a
// hot reload after a subscription update keeps the unchanged proxies, their pings and keep top's
// pick, and tests only what changed.
var lastProfile struct {
	sync.Mutex
	key   string             // see profileKey
	items []config.ProxyItem // the profile's proxies as last built, with their stable tags
}

// profileKey tells a profile from another one: by its file, or by its name where only its content comes
// (the VPN service and the macOS tunnel, which can not read the app's folder).
func profileKey(in *StartRequest) string {
	if in.ConfigPath != "" {
		return "path:" + in.ConfigPath
	}
	return "name:" + in.ConfigName
}

// stableProfileTags renames input's proxies to the tags they had the last time this profile was
// built, when their options are the same, and remembers them for the next time. It returns the
// profile's proxies with their tags and fingerprints; nil when they could not be read, and then
// keep top picks anew.
func stableProfileTags(ctx context.Context, key string, input *option.Options) []config.ProxyItem {
	lastProfile.Lock()
	defer lastProfile.Unlock()
	var previous []config.ProxyItem
	if lastProfile.key == key {
		previous = lastProfile.items
	}
	items, renamed, err := config.StableProxyTags(ctx, input, previous)
	if err != nil {
		Log(LogLevel_WARNING, LogType_CORE, "stable tags: ", err.Error())
		return nil
	}
	if renamed > 0 {
		Log(LogLevel_INFO, LogType_CORE, fmt.Sprintf("stable tags: %d proxies keep the tags they had", renamed))
	}
	lastProfile.key, lastProfile.items = key, items
	return items
}

// TagInProfile tells the tag a proxy that runs has in the profile as the app saved it (config.TagInProfile).
func (s *CoreService) TagInProfile(ctx context.Context, req *TagInProfileRequest) (*TagInProfileResponse, error) {
	if req.ConfigContent == "" {
		return &TagInProfileResponse{Error: "no profile content"}, nil
	}
	lastProfile.Lock()
	running := lastProfile.items // replaced by a build, never changed
	lastProfile.Unlock()
	if len(running) == 0 {
		return &TagInProfileResponse{Error: "no profile runs"}, nil
	}
	tag, err := tagInContent(req.ConfigContent, running, req.Tag)
	if err != nil {
		return &TagInProfileResponse{Error: err.Error()}, nil
	}
	if tag == "" {
		return &TagInProfileResponse{Error: "the profile does not have this proxy"}, nil
	}
	return &TagInProfileResponse{Tag: tag}, nil
}

func tagInContent(content string, running []config.ProxyItem, tag string) (found string, err error) {
	defer config.DeferPanicToError("tag in profile", func(e error) { err = e })
	input, err := config.ReadSingOptions(static.BaseContext, &config.ReadOptions{Content: content})
	if err != nil {
		return "", err
	}
	return config.TagInProfile(static.BaseContext, input, running, tag)
}
