package config

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/filemanager"
	"github.com/stretchr/testify/require"
)

// deviceWords are in the name of a field with which a config may reach a file, a program, a network interface
// or a port of this device.
var deviceWords = regexp.MustCompile(`(?i)path|(^|_)file|dir(ectory)?$|folder|home|exec|program|command|script|wrapper|plugin|binary|args|interface|netns|namespace|socket|unix|system|tun$|state|listen|bind|ssh|relay_server|protect`)

// lookedAt are the fields with such a name that a profile keeps, with the reason. A new field is put here only
// when it can not reach this device; one that can belongs in reachesDevice.
var lookedAt = map[string]string{
	"V2RayHTTPOptions.path": "of a URL", "V2RayWebsocketOptions.path": "of a URL", "V2RayHTTPUpgradeOptions.path": "of a URL",
	"V2RayXHTTPBaseOptions.path": "of a URL", "HTTPOutboundOptions.path": "of a URL", "SSTPClientEndpointOptions.path": "of a URL",
	"MASQUEClientEndpointOptions.path":                                      "of a URL",
	"AwgOptions.header_protection_key":                                      "a key",
	"AbstractDialerOptions.bind_interface":                                  "chooses among the interfaces that are there, for the profile's own connections",
	"AbstractDialerOptions.inet4_bind_address":                              "the same",
	"AbstractDialerOptions.inet6_bind_address":                              "the same",
	"AbstractDialerOptions.bind_address_no_port":                            "a socket option",
	"AbstractDialerOptions.tcp_multi_path":                                  "a socket option",
	"QUICOptions.disable_path_mtu_discovery":                                "a socket option",
	"DnsttOptions.udp-shared-socket":                                        "one socket for all queries",
	"SmartPoolOptions.queries_per_socket":                                   "a number",
	"SoarOptions.max_path_window":                                           "a number, of the way through a resolver",
	"SudokuHTTPMask.path_root":                                              "of a URL",
	"V2RayXDriveOptions.remote_folder":                                      "of the storage service: the local one is refused",
	"V2RayXDriveS3Options.path_style":                                       "how a URL is written",
	"GooseRelayOptions.script_keys":                                         "of a script at Google",
	"ShadowsocksOutboundOptions.plugin":                                     "obfs-local or v2ray-plugin, which are in the engine; no program is run",
	"ShadowsocksOutboundOptions.plugin_opts":                                "of these two; see withoutPluginFile",
	"MieruOutboundOptions.portBindings":                                     "ports of the server",
	"OpenConnectTLSOptions.system_trust_disabled":                           "which certificates are trusted",
	"PsiphonOutboundOptions.allow_default_dns_resolver_with_bind_to_device": "a switch",
	"WARPConfig.interface":                                                  "the addresses in the tunnel",
	"CallCommonOptions.credentials_path":                                    "see keptPaths",
	"OpenConnectCSDOptions.wrapper_path":                                    "see keptPaths",
	"OpenConnectHIPOptions.wrapper_path":                                    "see keptPaths",
	"OpenConnectTNCCOptions.wrapper_path":                                   "see keptPaths",
	"TorOutboundOptions.executable_path":                                    "see keptPaths",
	"TorOutboundOptions.extra_args":                                         "Tor is refused whole by noPrograms",
	"TorOutboundOptions.data_directory":                                     "see keptPaths",
	"PsiphonOutboundOptions.data_directory":                                 "see keptPaths",
	"TailscaleEndpointOptions.state_directory":                              "see keptPaths",
	"TailscaleEndpointOptions.system_interface_mtu":                         "a number, without the interface",
	// the port of the tunnel's own packets: what comes out of the tunnel is for tunnelInboundRules
	"AwgEndpointOptions.listen_port":                         "the tunnel's own port",
	"WARPEndpointOptions.listen_port":                        "the tunnel's own port",
	"WireGuardEndpointOptions.listen_port":                   "the tunnel's own port",
	"TailscaleEndpointOptions.listen_port":                   "the tunnel's own port",
	"NetBirdEndpointOptions.listen_port":                     "the tunnel's own port",
	"TailscaleEndpointOptions.relay_server_port":             "carries packets between two devices of the tailnet, not into this one",
	"TailscaleEndpointOptions.relay_server_static_endpoints": "the same",
}

// opaque are the fields whose content the engine's options do not describe, with what it can be.
var opaque = map[string]string{
	"OutboundReference.Parameters":        "the peer or exit node of an endpoint",
	"FinalMaskItem.settings":              "read by hiddify/finalmask, whose TLS has no files",
	"FinalMaskOptions.quicParams":         "numbers",
	"V2RayXDriveOptions.template":         "HTTP requests",
	"V2RayHTTPOptions.headers":            "HTTP headers",
	"V2RayWebsocketOptions.headers":       "HTTP headers",
	"V2RayHTTPUpgradeOptions.headers":     "HTTP headers",
	"V2RayXHTTPBaseOptions.headers":       "HTTP headers",
	"HTTPOutboundOptions.headers":         "HTTP headers",
	"HTTPClientOptions.headers":           "HTTP headers",
	"NaiveOutboundOptions.extra_headers":  "HTTP headers",
	"MASQUEClientEndpointOptions.headers": "HTTP headers",
	"TorOutboundOptions.torrc":            "Tor is refused whole by noPrograms",
	// an Xray config can do anything; the engine has the type only to say that it does not run one
	"XrayOutboundOptions.xconfig":           "not implemented",
	"XrayOutboundOptions.xray_outbound_raw": "not implemented",
	"XrayOutboundOptions.xray_fragment":     "not implemented",
}

type deviceField struct{ name, kind string }

// fillOptions sets every field below value to something that is not its zero value.
func fillOptions(value reflect.Value, depth int) {
	if !value.CanSet() || depth > 14 {
		return
	}
	switch value.Kind() {
	case reflect.String:
		value.SetString("local")
	case reflect.Bool:
		value.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		value.SetUint(1)
	case reflect.Float32, reflect.Float64:
		value.SetFloat(1)
	case reflect.Pointer:
		value.Set(reflect.New(value.Type().Elem()))
		fillOptions(value.Elem(), depth+1)
	case reflect.Slice:
		value.Set(reflect.MakeSlice(value.Type(), 1, 1))
		fillOptions(value.Index(0), depth+1)
	case reflect.Map:
		key, item := reflect.New(value.Type().Key()).Elem(), reflect.New(value.Type().Elem()).Elem()
		fillOptions(key, depth+1)
		fillOptions(item, depth+1)
		value.Set(reflect.MakeMap(value.Type()))
		value.SetMapIndex(key, item)
	case reflect.Interface:
		if value.NumMethod() == 0 {
			value.Set(reflect.ValueOf("any"))
		}
	case reflect.Struct:
		switch value.Type() {
		case outboundType, reflect.TypeFor[option.Inbound]():
			// an outbound inside another
			inner := &option.VLESSOutboundOptions{}
			fillOptions(reflect.ValueOf(inner).Elem(), depth+1)
			value.FieldByName("Type").SetString(C.TypeVLESS)
			value.FieldByName("Tag").SetString("inner")
			value.FieldByName("Options").Set(reflect.ValueOf(inner))
			return
		}
		for i := range value.NumField() {
			fillOptions(value.Field(i), depth+1)
		}
	}
}

// leftFields calls found with every field below value that has one, of any package.
func leftFields(value reflect.Value, found func(field deviceField, opaque bool)) {
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		leftFields(value.Elem(), found)
	case reflect.Slice:
		for i := range value.Len() {
			leftFields(value.Index(i), found)
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			leftFields(value.MapIndex(key), found)
		}
	case reflect.Struct:
		for i := range value.NumField() {
			field, content := value.Type().Field(i), value.Field(i)
			if content.IsZero() || !field.IsExported() && !field.Anonymous {
				continue
			}
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			hidden := name == "-" // not in a config
			if name == "" || hidden {
				name = field.Name
			}
			kind := content.Type()
			for kind.Kind() == reflect.Pointer {
				kind = kind.Elem()
			}
			raw := kind == reflect.TypeFor[json.RawMessage]() || kind.Kind() == reflect.Map || kind.Kind() == reflect.Interface
			if !hidden {
				found(deviceField{value.Type().Name() + "." + name, kind.String()}, raw)
			}
			leftFields(content, found)
		}
	}
}

// Every field of every outbound and endpoint the engine knows is filled, and what a profile keeps of it is
// looked at by name: a field that could reach this device, of this engine or a later one, fails the test until
// it is handled in reachesDevice or explained above.
func TestAProfileReachesNothingOfTheDevice(t *testing.T) {
	ctx := filemanager.WithDefault(libbox.BaseContext(nil), t.TempDir(), t.TempDir(), os.Getuid(), os.Getgid())
	outbounds, endpoints := service.FromContext[option.OutboundOptionsRegistry](ctx), service.FromContext[option.EndpointOptionsRegistry](ctx)
	seen := map[string]bool{}
	var unknown []string
	survey := func(kind string, options any) {
		leftFields(reflect.ValueOf(options), func(field deviceField, raw bool) {
			known, list := lookedAt[field.name], "lookedAt"
			if raw {
				known, list = opaque[field.name], "opaque"
			} else if !deviceWords.MatchString(field.name[strings.Index(field.name, ".")+1:]) {
				return
			}
			seen[list+field.name] = true
			if entry := list + " " + field.name + " (" + field.kind + ")"; known == "" && !slices.Contains(unknown, entry) {
				unknown = append(unknown, entry)
			}
		})
	}
	for _, kind := range outbounds.OptionTypes() {
		options, _ := outbounds.CreateOptions(kind)
		fillOptions(reflect.ValueOf(options).Elem(), 0)
		config := option.Options{Outbounds: []option.Outbound{{Type: kind, Tag: "x", Options: options}}}
		KeepInItsPlace(ctx, &config)
		survey(kind, config.Outbounds[0].Options)
	}
	for _, kind := range endpoints.OptionTypes() {
		options, _ := endpoints.CreateOptions(kind)
		fillOptions(reflect.ValueOf(options).Elem(), 0)
		config := option.Options{Endpoints: []option.Endpoint{{Type: kind, Tag: "x", Options: options}}}
		KeepInItsPlace(ctx, &config)
		survey(kind, config.Endpoints[0].Options)
	}
	require.Empty(t, unknown, "look at each: can a profile reach this device with it?")
	for name := range lookedAt {
		require.True(t, seen["lookedAt"+name], "%s is no more", name)
	}
	for name := range opaque {
		require.True(t, seen["opaque"+name], "%s is no more", name)
	}
}

// Real configs, through the parser and the builder: a VLESS proxy printed /etc/passwd into the log, an SSH one
// offered the user's own key, a WireGuard one made an interface, and an XDRIVE one wrote files into any folder.
func TestAProfileNamesNoFile(t *testing.T) {
	own := t.TempDir()
	ctx := filemanager.WithDefault(libbox.BaseContext(nil), own, t.TempDir(), os.Getuid(), os.Getgid())
	secret := own + "/secret"
	require.NoError(t, os.WriteFile(secret, []byte("not a certificate"), 0o600))
	const uuid = "6f9d4a9e-2d1c-4c7e-9a7b-3b2b0b6e1c11"
	content := strings.ReplaceAll(`{"outbounds":[
		{"type":"vless","tag":"v","server":"192.0.2.1","server_port":443,"uuid":"`+uuid+`","netns":"SECRET","protect_path":"SECRET","tls":{"enabled":true,
			"server_name":"a.example","certificate_path":"SECRET","ech":{"enabled":true,"config_path":"SECRET"}}},
		{"type":"ssh","tag":"s","server":"192.0.2.1","private_key_path":"SECRET","password":"p"},
		{"type":"shadowsocks","tag":"ss","server":"192.0.2.1","server_port":1,"method":"aes-128-gcm","password":"p","plugin":"v2ray-plugin","plugin_opts":"tls;c\\ert=SECRET;host=a.example;path=/x\\;y"},
		{"type":"vless","tag":"x","server":"192.0.2.1","server_port":443,"uuid":"`+uuid+`","transport":{"type":"xdrive","service":"local","remote_folder":"some/folder"}},
		{"type":"bond","tag":"b","outbounds":[{"download_ratio":100,"upload_ratio":100,"outbound":{"type":"psiphon","data_directory":"/etc/cron.d","server_entries_file":"SECRET"}}]},
		{"type":"bridge","tag":"br","interface":"eth0"}],
	"endpoints":[
		{"type":"wireguard","tag":"w","system":true,"name":"eth9","address":["10.0.0.2/32"],"private_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=",
			"peers":[{"address":"192.0.2.1","port":1,"public_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE=","allowed_ips":["0.0.0.0/0"]}]},
		{"type":"openvpn-server","tag":"o","listen_port":1194}]}`, "SECRET", secret)
	check := func(options *option.Options) {
		options.Route, options.DNS = nil, nil // the app's own rules have the names too
		content, err := options.MarshalJSONContext(ctx)
		require.NoError(t, err)
		for _, word := range []string{secret, "/etc/", "eth0", "eth9", `"system"`, `"type":"bridge"`, `"type":"openvpn-server"`, `"service":"local"`} {
			require.NotContains(t, string(content), word)
		}
		for _, out := range options.Outbounds {
			if ss, ok := out.Options.(*option.ShadowsocksOutboundOptions); ok {
				require.Equal(t, `host=a.example;path=/x\;y;tls=1`, ss.PluginOptions)
			}
			if vless, ok := out.Options.(*option.VLESSOutboundOptions); ok && out.Tag == "v" {
				require.True(t, vless.TLS.Enabled && vless.TLS.ECH.Enabled)
				require.Equal(t, "a.example", vless.TLS.ServerName)
			}
		}
		// what is refused whole stays refused when the config is written and read again, and says why
		var again option.Options
		require.NoError(t, again.UnmarshalJSONContext(ctx, content))
		refused := 0
		for _, out := range again.Outbounds {
			if out.Tag == "br" {
				require.ErrorContains(t, out.Options.(*option.HInvalidOptions).Err, "makes no network interface")
				refused++
			}
		}
		for _, end := range again.Endpoints {
			if end.Tag == "o" {
				require.ErrorContains(t, end.Options.(*option.HInvalidOptions).Err, "opens no server")
				refused++
			}
		}
		require.Equal(t, 2, refused)
	}
	parsed, err := ParseConfig(ctx, &ReadOptions{Content: content}, false, DefaultHiddifyOptions(), false)
	require.NoError(t, err)
	parsedContent, err := parsed.MarshalJSONContext(ctx)
	require.NoError(t, err)
	for _, name := range []string{"certificate_path", "private_key_path", "config_path", "netns"} {
		require.NotContains(t, string(parsedContent), name) // the check of a profile reads the files too
	}
	built, err := BuildConfig(ctx, DefaultHiddifyOptions(), &ReadOptions{Content: content})
	require.NoError(t, err)
	check(built)
	raw, err := ReadSingOptions(ctx, &ReadOptions{Content: content})
	require.NoError(t, err)
	KeepInItsPlace(ctx, raw)
	check(raw)
	for _, out := range built.Outbounds {
		if bond, ok := out.Options.(*option.BondOutboundOptions); ok {
			require.Regexp(t, `^psiphon-[0-9a-f]{8}$`, bond.Outbounds[0].Outbound.Options.(*option.PsiphonOutboundOptions).DataDirectory)
		}
	}
}
