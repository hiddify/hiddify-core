package config

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/batch"
	SJ "github.com/sagernet/sing/common/json"
	"github.com/xmdhs/clash2singbox/convert"
	clash2singmodel "github.com/xmdhs/clash2singbox/model"
	"github.com/xmdhs/clash2singbox/model/clash"
	"gopkg.in/yaml.v3"
)

//go:embed config.json.template
var configByte []byte

func ReadContent(ctx context.Context, opt *ReadOptions) ([]byte, error) {
	if opt.Content == "" {
		contentBytes, err := os.ReadFile(opt.Path)
		if err != nil {
			return nil, err
		}
		opt.Content = string(contentBytes)
	}
	return []byte(opt.Content), nil
}

func ParseConfig(ctx context.Context, opt *ReadOptions, debug bool, configOpt *HiddifyOptions, fullConfig bool) (*option.Options, error) {
	content, err := ReadContent(ctx, opt)
	if err != nil {
		return nil, err
	}
	return parseConfigContent(ctx, content, debug, nil, false)
}

// ParseConfigBytes is ParseConfig as text; an encrypted config is refused (ErrProtected).
func ParseConfigBytes(ctx context.Context, opt *ReadOptions, debug bool, configOpt *HiddifyOptions, fullConfig bool) ([]byte, error) {
	if err := refuseProtected(ctx, opt, nil); err != nil {
		return nil, err
	}
	options, err := ParseConfig(ctx, opt, debug, configOpt, fullConfig)
	if err != nil {
		return nil, err
	}
	// a profile without a proxy can not run: stored, it would fail only at connect, and an update
	// without one would replace the servers the profile has
	if len(UserProxyTags(options)) == 0 {
		return nil, ErrNoProxies
	}

	return options.MarshalJSONContext(ctx)

}
func parseConfigContent(ctx context.Context, content []byte, debug bool, configOpt *HiddifyOptions, fullConfig bool) (*option.Options, error) {
	if configOpt == nil {
		configOpt = DefaultHiddifyOptions()
	}
	// an encodify text or an encrypted config is opened first, in memory only
	unprotected, err := Unprotect(ctx, content)
	if err != nil {
		return nil, err
	}
	return parseOpenedContent(ctx, unprotected.Content, configOpt, fullConfig)
}

// parseOpenedContent is parseConfigContent for content that is not, or no longer, protected.
func parseOpenedContent(ctx context.Context, content []byte, configOpt *HiddifyOptions, fullConfig bool) (*option.Options, error) {
	// The content is JSON, YAML or text. JSON and YAML are read as sing-box / hiddify-core first, then as Clash,
	// then as Xray; text is share links.
	var structured any
	isStructured := json.NewDecoder(SJ.NewCommentFilter(bytes.NewReader(content))).Decode(&structured) == nil
	if !isStructured {
		var yamlValue any
		if yaml.Unmarshal(content, &yamlValue) == nil && isYAMLConfig(yamlValue) {
			structured, isStructured = yamlValue, true
		}
	}
	if !isStructured {
		return parseShareLinks(ctx, content, configOpt)
	}

	options, singboxErr := parseSingboxContent(ctx, structured, configOpt, fullConfig)
	if singboxErr == nil {
		return options, nil
	}
	if options, isClash, err := parseClashContent(ctx, content, configOpt); isClash {
		return options, err
	}
	if links, left, ok := ray2sing.XrayLinks(structured); ok {
		fmt.Printf("Convert using xray json\n")
		if links == "" {
			return nil, fmt.Errorf("[XrayJsonParser] none of the outbounds could be read, the first: %s", left.FirstReason)
		}
		v2ray, skipped, err := ray2sing.Ray2SingboxOptionsReport(ctx, links, configOpt.UseXrayCoreWhenPossible)
		if err != nil {
			return nil, fmt.Errorf("[XrayJsonParser] %w", err)
		}
		for i := range skipped.Links {
			skipped.Links[i].Number = 0 // of the links made here, not of the user's outbounds
		}
		tellSkippedLinks(ctx, &left, skipped)
		return patchConfigOptions(ctx, v2ray, "XrayJsonParser", configOpt)
	}
	if options, err := parseShareLinks(ctx, content, configOpt); err == nil {
		return options, nil
	}
	return nil, singboxErr
}

// Errors of content that is not a config, by what it is instead.
var (
	ErrEmptyContent = errors.New("the content is empty")
	ErrHTMLContent  = errors.New("the content is a web page (HTML), not a subscription")
	ErrNoProxies    = errors.New("the config has no proxy server")
)

func parseShareLinks(ctx context.Context, content []byte, configOpt *HiddifyOptions) (*option.Options, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, fmt.Errorf("unable to determine config format: %w", ErrEmptyContent)
	}
	if isHTML(content) {
		return nil, fmt.Errorf("unable to determine config format: %w", ErrHTMLContent)
	}
	content = expandSubscriptionLinks(ctx, content)
	v2ray, skipped, err := ray2sing.Ray2SingboxOptionsReport(ctx, string(content), configOpt.UseXrayCoreWhenPossible)
	if err != nil {
		// what the links were and why none was read (ray2sing.NoOutboundsError), with no part of a link
		return nil, fmt.Errorf("unable to determine config format: %w", err)
	}
	tellSkippedLinks(ctx, skipped)
	return patchConfigOptions(ctx, v2ray, "V2rayParser", configOpt)
}

// isHTML reports a web page, such as a panel's login or error page served at a subscription link.
func isHTML(content []byte) bool {
	head := bytes.ToLower(bytes.TrimSpace(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))))
	if len(head) > 512 {
		head = head[:512]
	}
	return bytes.HasPrefix(head, []byte("<!doctype html")) || bytes.HasPrefix(head, []byte("<html")) ||
		bytes.HasPrefix(head, []byte("<head")) || bytes.HasPrefix(head, []byte("<body")) ||
		(bytes.HasPrefix(head, []byte("<")) && bytes.Contains(head, []byte("<html")))
}

// isYAMLConfig reports YAML that can be a config: a map, or a list of maps. A WireGuard conf
// starting with "[Interface]" is also a YAML list, of one string.
func isYAMLConfig(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		return true
	case []any:
		for _, item := range value {
			if _, ok := item.(map[string]any); !ok {
				return false
			}
		}
		return len(value) > 0
	}
	return false
}

// parseSingboxContent reads a decoded sing-box / hiddify-core config: a config, one outbound or a list of them.
func parseSingboxContent(ctx context.Context, structured any, configOpt *HiddifyOptions, fullConfig bool) (*option.Options, error) {
	fmt.Printf("Convert using singbox\n")
	var jsonObj map[string]interface{} = make(map[string]interface{})
	if tmpJsonObj, ok := structured.(map[string]interface{}); ok {
		if tmpJsonObj["outbounds"] == nil && tmpJsonObj["endpoints"] == nil {
			// a single outbound object (was wrapping the empty result itself)
			jsonObj["outbounds"] = []interface{}{tmpJsonObj}
		} else {
			if fullConfig || (configOpt != nil && configOpt.EnableFullConfig) {
				jsonObj = tmpJsonObj
			} else {
				if tmpJsonObj["outbounds"] != nil {
					jsonObj["outbounds"] = tmpJsonObj["outbounds"]
				}
				if tmpJsonObj["endpoints"] != nil {
					jsonObj["endpoints"] = tmpJsonObj["endpoints"]
				}
			}
		}
	} else if jsonArray, ok := structured.([]interface{}); ok {
		if len(jsonArray) == 0 {
			return nil, fmt.Errorf("[SingboxParser] no outbounds found")
		}
		outbounds := make([]interface{}, 0, len(jsonArray))
		for i, item := range jsonArray {
			itemObj, ok := item.(map[string]interface{})
			if !ok {
				return nil, fmt.Errorf("[SingboxParser] outbound at index %d is %T, expected a json object", i, item)
			}
			outbounds = append(outbounds, itemObj)
		}
		jsonObj["outbounds"] = outbounds
	} else {
		return nil, fmt.Errorf("[SingboxParser] incorrect json format: expected a json object or an array of outbound objects, got %T", structured)
	}

	// the legacy WireGuard outbound was removed from sing-box: use the WireGuard endpoint
	outbounds, _ := jsonObj["outbounds"].([]interface{})
	endpoints, _ := jsonObj["endpoints"].([]interface{})
	if outbounds, endpoints = ray2sing.MoveLegacyWireGuardOutbounds(outbounds, endpoints); len(endpoints) > 0 {
		jsonObj["outbounds"] = outbounds
		jsonObj["endpoints"] = ray2sing.MoveAmneziaWireGuardFields(endpoints)
	}
	tagUntagged(outbounds, endpoints)
	numberSingboxDuplicates(endpoints, outbounds)
	renameReservedSingboxTags(jsonObj)

	newContent, err := json.MarshalIndent(jsonObj, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("[SingboxParser] %w", err)
	}

	return patchConfigStr(ctx, newContent, "SingboxParser", configOpt)
}

// parseClashContent reads a Clash config; isClash is false when content has no Clash proxies.
func parseClashContent(ctx context.Context, content []byte, configOpt *HiddifyOptions) (options *option.Options, isClash bool, err error) {
	config, isClash := readClashConfig(content)
	if !isClash {
		return nil, false, nil
	}
	fmt.Printf("Convert using clash\n")
	if len(config.proxies) == 0 {
		if config.skipped.Count > 0 {
			return nil, true, fmt.Errorf("[ClashParser] none of the proxies could be read, the first: %s", config.skipped.FirstReason)
		}
		return nil, true, fmt.Errorf("[ClashParser] no outbounds found")
	}
	converted, endpoints, err := convert.Clash2sing(config.clash(), clash2singmodel.SINGLATEST)
	if err != nil {
		return nil, true, fmt.Errorf("[ClashParser] converting clash to sing-box error: %w", err)
	}
	output := configByte
	output, err = convert.Patch(output, converted, endpoints, "", "", nil)
	if err != nil {
		return nil, true, fmt.Errorf("[ClashParser] patching clash config error: %w", err)
	}
	if output, err = addClashWireGuardFields(config.proxies, output); err != nil {
		return nil, true, fmt.Errorf("[ClashParser] %w", err)
	}
	if output, err = addClashV2RayFields(config.proxies, output); err != nil {
		return nil, true, fmt.Errorf("[ClashParser] %w", err)
	}
	if output, err = addClashTLSFields(config.proxies, output); err != nil {
		return nil, true, fmt.Errorf("[ClashParser] %w", err)
	}
	if output, err = addClashHops(config, output); err != nil {
		return nil, true, fmt.Errorf("[ClashParser] %w", err)
	}
	tellSkippedLinks(ctx, &config.skipped)
	options, err = patchConfigStr(ctx, output, "ClashParser", configOpt)
	return options, true, err
}

// clashAmneziaFields are the keys of Clash.Meta's "amnezia-wg-option" that hiddify-core reads; the
// AmneziaWG 1.5 drafts' j1–j3 and itime were replaced by i1–i5 and are not read.
var clashAmneziaFields = map[string]bool{
	"jc": true, "jmin": true, "jmax": true, "s1": true, "s2": true, "s3": true, "s4": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "i1": true, "i2": true, "i3": true, "i4": true, "i5": true,
}

// addClashWireGuardFields adds what clash2singbox drops from Clash WireGuard proxies to their
// endpoints in output: "amnezia-wg-option", converted as sing-box-lx's values (see
// ray2sing.MoveAmneziaWireGuardFields), the single peer's "allowed-ips" and
// "persistent-keepalive", and a "reserved" in base64, whose text clash2singbox takes as the bytes.
func addClashWireGuardFields(proxies []clashProxy, output []byte) ([]byte, error) {
	options := map[string]map[string]any{} // endpoint tag → AmneziaWG values
	peerFields := map[string]map[string]any{}
	reserved := map[string][]any{} // of each peer, nil for one that is right as it is
	for _, item := range proxies {
		proxy, name := item.raw, item.Name
		if proxy["type"] != "wireguard" {
			continue
		}
		peerFields[name] = map[string]any{}
		if peers, ok := proxy["peers"].([]any); ok && len(peers) > 0 {
			for _, item := range peers {
				peer, _ := item.(map[string]any)
				reserved[name] = append(reserved[name], clashReserved(peer["reserved"]))
			}
		} else {
			reserved[name] = []any{clashReserved(proxy["reserved"])}
		}
		if allowed, ok := proxy["allowed-ips"].([]any); ok && proxy["peers"] == nil {
			peerFields[name]["allowed_ips"] = allowed
		}
		if keepalive, ok := proxy["persistent-keepalive"]; ok {
			peerFields[name]["persistent_keepalive_interval"] = keepalive
		}
		awg, ok := proxy["amnezia-wg-option"].(map[string]any)
		if !ok {
			continue
		}
		values := map[string]any{}
		for key, value := range awg {
			if clashAmneziaFields[key] {
				values[key] = value
			} else {
				fmt.Printf("[ClashParser] %s: amnezia-wg-option %q is not supported\n", name, key)
			}
		}
		options[name] = values
	}
	var config map[string]any
	if err := json.Unmarshal(output, &config); err != nil {
		return nil, err
	}
	endpoints, _ := config["endpoints"].([]any)
	if len(endpoints) == 0 {
		return output, nil
	}
	for _, item := range endpoints {
		if endpoint, isObject := item.(map[string]any); isObject {
			tag, _ := endpoint["tag"].(string)
			for key, value := range options[tag] {
				endpoint[key] = value
			}
			peers, _ := endpoint["peers"].([]any)
			for i, item := range peers {
				if peer, isObject := item.(map[string]any); isObject && i < len(reserved[tag]) && reserved[tag][i] != nil {
					peer["reserved"] = reserved[tag][i]
				}
			}
			if len(peers) == 1 {
				if peer, isObject := peers[0].(map[string]any); isObject {
					for key, value := range peerFields[tag] {
						peer[key] = value
					}
				}
			}
		}
	}
	config["endpoints"] = ray2sing.MoveAmneziaWireGuardFields(endpoints)
	return json.Marshal(config)
}

// clashReserved is the "reserved" of a Clash WireGuard peer written as base64 text, nil for another.
func clashReserved(value any) any {
	text, _ := value.(string)
	if content, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text)); err == nil && len(content) == 3 {
		return content // in base64 again, in the JSON
	}
	return nil
}

// tagUntagged gives a sing-box outbound or endpoint without a tag its type as one, which numberSingboxDuplicates
// makes unique. The engine takes one without, but the groups of the app name their members.
func tagUntagged(lists ...[]any) {
	for _, list := range lists {
		for _, item := range list {
			if object, isObject := item.(map[string]any); isObject {
				tag, isText := object["tag"].(string)
				if kind, _ := object["type"].(string); tag == "" && (isText || object["tag"] == nil) && kind != "" {
					object["tag"] = kind
				}
			}
		}
	}
}

// numberSingboxDuplicates numbers the repeated tags of sing-box outbounds and endpoints (see
// duplicateNames).
func numberSingboxDuplicates(lists ...[]any) {
	var items []map[string]any
	for _, list := range lists {
		for _, item := range list {
			if object, isObject := item.(map[string]any); isObject {
				items = append(items, object)
			}
		}
	}
	names := make([]string, len(items))
	for i, item := range items {
		names[i], _ = item["tag"].(string)
	}
	renamed, duplicates := numberDuplicates(names)
	if !duplicates.has() {
		return
	}
	for i, item := range items {
		if names[i] != "" {
			item["tag"] = renamed[i]
		}
		if detour := referenceTag(item["detour"]); detour != "" {
			item["detour"] = withReferenceTag(item["detour"], duplicates.detour(i, detour))
		}
		if list, isList := item["outbounds"].([]any); isList {
			members := make([]string, len(list))
			for k, member := range list {
				members[k] = referenceTag(member)
			}
			for k, member := range duplicates.members(i, members) {
				list[k] = withReferenceTag(list[k], member)
			}
		}
	}
}

// numberClashDuplicates numbers the repeated names of Clash proxies and proxy groups (see
// duplicateNames).
func numberClashDuplicates(clashObj *clash.Clash) {
	names := make([]string, 0, len(clashObj.Proxies)+len(clashObj.ProxyGroup))
	for _, proxy := range clashObj.Proxies {
		names = append(names, proxy.Name)
	}
	for _, group := range clashObj.ProxyGroup {
		names = append(names, group.Name)
	}
	renamed, duplicates := numberDuplicates(names)
	if !duplicates.has() {
		return
	}
	for i := range clashObj.Proxies {
		proxy := &clashObj.Proxies[i]
		proxy.Name = renamed[i]
		if proxy.DialerProxy != "" {
			proxy.DialerProxy = duplicates.detour(i, proxy.DialerProxy)
		}
	}
	for j := range clashObj.ProxyGroup {
		i := len(clashObj.Proxies) + j
		group := &clashObj.ProxyGroup[j]
		group.Name = renamed[i]
		group.Proxies = duplicates.members(i, group.Proxies)
	}
}

func patchConfigStr(ctx context.Context, content []byte, name string, configOpt *HiddifyOptions) (*option.Options, error) {
	content, err := hideShadowTLSLayers(content)
	if err != nil {
		return nil, fmt.Errorf("[%s] %w", name, err)
	}
	options := option.Options{}
	err = options.UnmarshalJSONContext(ctx, content)

	if err != nil {
		return nil, fmt.Errorf("[SingboxParser] unmarshal error: %w", err)
	}

	return patchConfigOptions(ctx, &options, name, configOpt)
}
func patchConfigOptions(ctx context.Context, options *option.Options, name string, configOpt *HiddifyOptions) (*option.Options, error) {
	// dns outbounds were removed in sing-box 1.13; drop them instead of keeping invalid placeholders
	options.Outbounds = slices.DeleteFunc(options.Outbounds, isDNSOutbound)
	if err := dropRepeatedProxies(ctx, options); err != nil {
		return nil, fmt.Errorf("[%s] %w", name, err)
	}
	keepOutOfDevice(options)
	if options.DNS == nil {
		withoutProfileResolvers(options)
	}
	b, _ := batch.New(ctx, batch.WithConcurrencyNum[*option.Endpoint](2))
	for i, base := range options.Endpoints {
		out := base
		b.Go(strconv.Itoa(i), func() (*option.Endpoint, error) {
			err := patchWarp(&out, configOpt, false, nil)
			if err != nil {
				return nil, fmt.Errorf("[Warp] patch warp error: %w", err)
			}
			// options.Outbounds[i] = base
			return &out, nil
		})
	}
	if res, err := b.WaitAndGetResult(); err != nil {
		return nil, err
	} else {
		for i := range options.Endpoints {
			options.Endpoints[i] = *res[strconv.Itoa(i)].Value
		}
	}

	// fmt.Printf("%s\n", content)
	return validateResult(ctx, options, name)
}

func validateResult(ctx context.Context, options *option.Options, name string) (*option.Options, error) {
	err := libbox.CheckConfigOptions(options)
	if err != nil {
		return nil, fmt.Errorf("[%s] invalid sing-box config: %w", name, err)
	}
	return options, nil
}
