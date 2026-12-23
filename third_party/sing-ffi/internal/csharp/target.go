package csharp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/sagernet/sing-ffi/internal/project"
	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
)

type Toolchain struct {
	job     *project.Job
	targets []target
	zig     bool
}

type target struct {
	name, rid, library string
	env                []string
}

var (
	packageID = regexp.MustCompile(`^[a-zA-Z0-9_]+([.-][a-zA-Z0-9_]+)*$`)
	version   = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,3}(-[a-zA-Z0-9.-]+)?(\+[a-zA-Z0-9.-]+)?$`)
)

func Resolve(job *project.Job) (*Toolchain, error) {
	p := job.Platform
	if len(p.PackageID) > 100 || !packageID.MatchString(p.PackageID) {
		return nil, E.New("invalid NuGet package ID ", p.PackageID)
	}
	if !version.MatchString(p.Version) {
		return nil, E.New("invalid NuGet version ", p.Version)
	}
	c := &Toolchain{job: job}
	targetCompiler := len(job.Builds) == 1 && os.Getenv("CC") != ""
	for _, build := range job.Builds {
		t := build.Target
		goos, platform, file := t.OS, t.OS, "lib"+job.Name+".so"
		switch t.OS {
		case "macos":
			if runtime.GOOS != "darwin" {
				return nil, E.New("building ", t.String(), " requires macOS")
			}
			goos, platform, file = "darwin", "osx", "lib"+job.Name+".dylib"
		case "windows":
			platform, file = "win", job.Name+".dll"
		}
		env := []string{"GOOS=" + goos, "GOARCH=" + t.Arch, "CGO_ENABLED=1"}
		if goos != "darwin" && (goos != runtime.GOOS || t.Arch != runtime.GOARCH) && !targetCompiler {
			cpu := "x86_64"
			if t.Arch == "arm64" {
				cpu = "aarch64"
			}
			triple := cpu + "-" + goos + "-gnu"
			env = append(env, "CC=zig cc -target "+triple, "CXX=zig c++ -target "+triple)
			c.zig = true
		}
		arch := t.Arch
		if arch == "amd64" {
			arch = "x64"
		}
		rid := platform + "-" + arch
		if len(job.Builds) > 1 {
			file = "runtimes/" + rid + "/native/" + file
		}
		c.targets = append(c.targets, target{name: t.String(), rid: rid, library: file, env: env})
	}
	if c.zig {
		if _, err := exec.LookPath("zig"); err != nil {
			return nil, E.New("cross-compiling multiple .NET targets requires Zig, a single target also accepts its C compiler in CC")
		}
	}
	return c, nil
}

func (c *Toolchain) Environments() [][]string {
	return common.Map(c.targets, func(t target) []string { return t.env })
}

func (c *Toolchain) Tools(context.Context) ([]string, error) {
	var tools []string
	if c.zig {
		tools = append(tools, "zig")
	}
	if c.job.Platform.Format == "nuget" {
		tools = append(tools, "dotnet")
	}
	return tools, nil
}

func (c *Toolchain) Outputs() []string {
	p := c.job.Platform
	if p.Format == "nuget" {
		return []string{filepath.Join(p.Output, p.PackageID+"."+p.Version+".nupkg")}
	}
	outputs := []string{filepath.Join(p.Output, "Bindings.cs"), filepath.Join(p.Output, c.job.Name+".csproj")}
	for _, t := range c.targets {
		outputs = append(outputs, filepath.Join(p.Output, t.library))
	}
	return outputs
}
