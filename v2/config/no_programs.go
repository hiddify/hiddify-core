package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/transport/sip003"
	singjson "github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/filemanager"
)

// noPrograms refuses what makes a config start a program or open a shell on this device: the Tor
// outbound (it runs a tor program, with the path, arguments and torrc of the config), the wrappers
// of OpenConnect and Tailscale's ssh_server. A profile comes from somebody else, and on a desktop
// the core may run as root.
type noPrograms struct {
	// allow is what the user of a command can add to allow it, if there is such a thing.
	allow string
}

// harmlessFeatures are what the engine asks about that starts no program. Anything else is refused,
// also what a later engine adds.
var harmlessFeatures = map[string]bool{"NTP `write_to_system`": true}

func (n noPrograms) CheckFeature(_ context.Context, feature string) error {
	if harmlessFeatures[feature] {
		return nil
	}
	if n.allow != "" {
		return fmt.Errorf("%s is refused: a config can not run a program on this device, unless you wrote it yourself and add %s", feature, n.allow)
	}
	return fmt.Errorf("%s is refused: a config can not run a program on this device", feature)
}

// WithoutPrograms returns ctx for an engine whose config can not run a program. The proxy that
// needs one is there and shows the reason; it, and what connects through it, carry nothing.
func WithoutPrograms(ctx context.Context) context.Context {
	return WithoutProgramsUnless(ctx, "")
}

// WithoutProgramsUnless is WithoutPrograms for a command: the reason names allow, the flag that allows them.
func WithoutProgramsUnless(ctx context.Context, allow string) context.Context {
	return service.ContextWith[adapter.SecurityPolicy](ctx, noPrograms{allow})
}

// KeepInItsPlace takes from a config what reaches into this device. A profile comes from somebody else, and the
// core can not tell it from a config the user wrote, so the rule is the same for both: what it needs is in the
// config itself, and not in a file of the device.
//
//   - files it names (reachesDevice): a certificate or a key was read from any path, as root in the desktop's
//     VPN service, and showed in the log, or was offered to the profile's server. The fields that hold the
//     content itself stay;
//   - the folders of Tailscale and Psiphon, when they are not below the core's own: Psiphon's server list is a
//     file the profile names the source of, and the tailnet is the profile's, so it wrote files of its choice
//     to any folder, and one read by cron or at sign-in runs what is in it. The files the tailnet sends go to
//     the core's own folder;
//   - the "local" service of XDRIVE, which keeps its data in a folder of this device: no way to a server;
//   - network interfaces the core would make with the name and addresses of the profile;
//   - the SSH server of a Tailscale: it gives the tailnet a shell, and the connection needs none. Refused
//     by noPrograms instead, the whole endpoint would be, and with it the start: the tailnet's DNS
//     server is on that endpoint;
//   - the types that serve others or change this device's network (reachingTypes), whole.
//
// What comes in through its tunnels is for tunnelInboundRules.
func KeepInItsPlace(ctx context.Context, options *option.Options) {
	keepOutOfDevice(options)
	for _, out := range withLegs(options.Outbounds) {
		if psiphon, ok := out.Options.(*option.PsiphonOutboundOptions); ok {
			psiphon.DataDirectory = ownDirectory(ctx, out.Tag, psiphon.DataDirectory, "psiphon")
		}
	}
	for _, end := range options.Endpoints {
		if tailscale, ok := end.Options.(*option.TailscaleEndpointOptions); ok {
			tailscale.StateDirectory = ownDirectory(ctx, end.Tag, tailscale.StateDirectory, "tailscale")
		}
	}
}

// reachingTypes are the outbounds and endpoints a profile can not have, with the reason.
var reachingTypes = map[string]string{
	C.TypeOpenVPNServer: "a profile opens no server on this device",
	C.TypeIKEv2Server:   "a profile opens no server on this device",
	C.TypeSSTPServer:    "a profile opens no server on this device",
	C.TypeMASQUEServer:  "a profile opens no server on this device",
	C.TypeTunnelServer:  "a profile opens no server on this device",
	C.TypeBridge:        "a profile makes no network interface on this device",
}

// keepOutOfDevice is KeepInItsPlace but for the folders, which depend on where the core runs: also for a
// profile that is only read, since the check of it makes its outbounds, and they read their files.
func keepOutOfDevice(options *option.Options) {
	item := ""
	var taken []string
	tell := func() {
		if len(taken) > 0 {
			slices.Sort(taken)
			log.Warn("[", item, "] a profile reads no file and makes no network interface of this device, left out: ",
				strings.Join(slices.Compact(taken), ", "), ". Certificates and keys go in the config itself")
		}
		taken = nil
	}
	optionVisitor{
		item: func(kind *string, tag string, options *any) {
			tell()
			item = tag
			reason, refused := reachingTypes[*kind]
			if !refused {
				return
			}
			log.Warn("[", tag, "] ", *kind, " is refused: ", reason)
			// as one the engine can not read: it is there, shows the reason and carries nothing
			name := *kind + " (" + reason + ")"
			content, _ := json.Marshal(map[string]string{"type": name, "tag": tag})
			*kind, *options = C.TypeHInvalidConfig, &option.HInvalidOptions{
				InvalidConfig: singjson.RawMessage(content), OriginalType: *kind, Err: errors.New(name),
			}
		},
		field: func(owner reflect.Value, name string, field reflect.Value) {
			if name == "plugin_opts" {
				if options, had := withoutPluginFile(field.String()); had {
					field.SetString(options)
					taken = append(taken, "plugin_opts cert")
				}
				return
			}
			if !field.IsZero() && reachesDevice(owner.Type(), name, field) {
				if name == "service" {
					name = "service local"
				}
				field.SetZero()
				taken = append(taken, name)
			}
		},
	}.visitAll(options)
	tell()
}

// withoutPluginFile takes the certificate file out of the options of a Shadowsocks plugin (v2ray-plugin's "cert";
// "certRaw" is the certificate itself). had is false, and the options are as they were, when there is none.
func withoutPluginFile(options string) (without string, had bool) {
	args, err := sip003.ParsePluginOptions(options)
	if _, had = args["cert"]; err != nil || !had {
		return options, false
	}
	delete(args, "cert")
	escape := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `=`, `\=`).Replace
	var items []string
	for key, values := range args {
		for _, value := range values {
			items = append(items, escape(key)+"="+escape(value))
		}
	}
	slices.Sort(items)
	return strings.Join(items, ";"), true
}

// keptPaths are the fields that look like a path (see reachesDevice) and stay.
var keptPaths = map[string]string{
	"CallCommonOptions.credentials_path": "the name of a file in the core's own folder, which the engine checks",
	// refused whole by noPrograms, with a reason the user sees; without the field it would connect in another way
	"OpenConnectCSDOptions.wrapper_path":       "noPrograms",
	"OpenConnectHIPOptions.wrapper_path":       "noPrograms",
	"OpenConnectTNCCOptions.wrapper_path":      "noPrograms",
	"TorOutboundOptions.executable_path":       "noPrograms",
	"TorOutboundOptions.data_directory":        "noPrograms",
	"PsiphonOutboundOptions.data_directory":    "ownDirectory",
	"TailscaleEndpointOptions.state_directory": "ownDirectory",
}

var pathSuffixes = []string{"_path", "_file", "_filename", "_directory", "_dir", "_folder"}

// reachesDevice tells a field with which a profile names a file, a socket or a network namespace of this
// device, or asks for a network interface. It goes by the name of the field in the config, so that a field a
// later engine adds is covered too; TestAProfileReachesNothingOfTheDevice looks at them all.
func reachesDevice(owner reflect.Type, name string, field reflect.Value) bool {
	switch name {
	case "netns", "ssh_server", "system", "system_interface", "system_interface_name", "interface_name", "useIntegratedTun":
		return true
	case "name": // of the interface, next to "system"
		return slices.ContainsFunc(optionFields(owner), func(field optionField) bool { return field.name == "system" })
	case "service":
		return owner == reflect.TypeFor[option.V2RayXDriveOptions]() && field.String() == "local"
	case "remote_folder": // of the storage service
		return false
	}
	if field.Kind() == reflect.Bool || keptPaths[owner.Name()+"."+name] != "" {
		return false
	}
	return slices.ContainsFunc(pathSuffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}

// ownDirectory is directory, relative to the core's own folder, when it is below that, or empty for the
// default; else a name below it, base and a number of its own, as two endpoints must not share one.
func ownDirectory(ctx context.Context, tag string, directory string, base string) string {
	if directory == "" {
		return ""
	}
	if !strings.ContainsAny(directory, "$%") {
		below := directory
		if own := filepath.Dir(filemanager.BasePath(ctx, "x")); filepath.IsAbs(directory) && filepath.IsAbs(own) {
			if relative, err := filepath.Rel(own, directory); err == nil {
				below = relative
			}
		}
		if filepath.IsLocal(below) {
			return below
		}
	}
	sum := sha256.Sum256([]byte(directory))
	replaced := base + "-" + hex.EncodeToString(sum[:4])
	log.Warn("[", tag, "] a profile chooses no folder outside the app's own: ", replaced, " is used, and a sign-in kept in the other one is made again")
	return replaced
}
