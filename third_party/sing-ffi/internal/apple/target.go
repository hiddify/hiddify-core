package apple

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/sagernet/sing-ffi/internal/project"
	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
)

type Toolchain struct {
	job       *project.Job
	targets   []target
	platforms string
}

type target struct {
	label string
	sdk   string
	cpu   string
	env   []string
}

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+(\.[0-9]+)?$`)

func Resolve(job *project.Job) (*Toolchain, error) {
	if runtime.GOOS != "darwin" {
		return nil, E.New("building a Swift package requires macOS and Xcode")
	}
	p := job.Platform
	systems := map[string]struct{ name, goos, sdk, simulator, version string }{
		"macos": {"macOS", "darwin", "macosx", "", p.MacOSVersion},
		"ios":   {"iOS", "ios", "iphoneos", "iphonesimulator", p.IOSVersion},
		"tvos":  {"tvOS", "ios", "appletvos", "appletvsimulator", p.TVOSVersion},
	}
	var targets []target
	var platforms []string
	for _, build := range job.Builds {
		t := build.Target
		system := systems[t.OS]
		if !versionPattern.MatchString(system.version) {
			return nil, E.New("invalid ", system.name, " version ", system.version)
		}
		platform := fmt.Sprintf(".%s(%q)", system.name, system.version)
		if !slices.Contains(platforms, platform) {
			platforms = append(platforms, platform)
		}
		cpu := t.Arch
		if cpu == "amd64" {
			cpu = "x86_64"
		}
		sdk := system.sdk
		triple := cpu + "-apple-" + t.OS + system.version
		if t.Simulator {
			sdk = system.simulator
			triple += "-simulator"
		}
		compiler := "xcrun --sdk " + sdk + " clang"
		env := []string{
			"GOOS=" + system.goos, "GOARCH=" + t.Arch, "CGO_ENABLED=1",
			"CC=" + compiler + " -target " + triple, "CXX=" + compiler + "++ -target " + triple,
		}
		targets = append(targets, target{t.String(), sdk, cpu, env})
	}
	return &Toolchain{job, targets, strings.Join(platforms, ", ")}, nil
}

func (c *Toolchain) Environments() [][]string {
	return common.Map(c.targets, func(t target) []string { return t.env })
}

func (c *Toolchain) Tools(ctx context.Context) ([]string, error) {
	compiler, err := exec.CommandContext(ctx, "xcrun", "--find", "clang").Output()
	if err != nil {
		return nil, E.Cause(err, "find clang")
	}
	return []string{strings.TrimSpace(string(compiler)), "xcodebuild"}, nil
}

func (c *Toolchain) Outputs() []string {
	output, name := c.job.Platform.Output, c.job.Name
	return []string{
		filepath.Join(output, "Package.swift"),
		filepath.Join(output, "Sources", name, "Bindings.swift"),
		filepath.Join(output, "C"+name+".xcframework"),
	}
}
