package apple

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sagernet/sing-ffi/internal/bind"
	"github.com/sagernet/sing-ffi/internal/native"
	E "github.com/sagernet/sing/common/exceptions"
)

func (c *Toolchain) Build(ctx context.Context, src *bind.Sources) error {
	name, output := c.job.Name, c.job.Platform.Output
	err := os.MkdirAll(output, 0o755)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(output, ".sing-ffi-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	framework := "C" + name + ".xcframework"
	artifact := filepath.Join(work, framework)
	if err = c.buildXCFramework(ctx, work, artifact, src); err != nil {
		return err
	}

	sources := filepath.Join(output, "Sources", name)
	if err = os.MkdirAll(sources, 0o755); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(sources, "Bindings.swift"), src.Swift, 0o644); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(output, "Package.swift"), swiftManifest(name, c.platforms, "", ""), 0o644); err != nil {
		return err
	}
	target := filepath.Join(output, framework)
	if err = os.Rename(target, filepath.Join(work, "old")); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(artifact, target)
}

func (c *Toolchain) buildXCFramework(ctx context.Context, work, artifact string, src *bind.Sources) error {
	type library struct {
		path  string
		links []string
	}
	module := "C" + c.job.Name
	archives := make(map[string][]*library)
	builds, buildCtx := native.NewGroup(ctx, len(c.targets))
	for i, t := range c.targets {
		lib := &library{path: filepath.Join(work, t.label, "lib"+module+".a")}
		archives[t.sdk] = append(archives[t.sdk], lib)
		builds.Go(func(procs string) error {
			env := append(t.env, "GOMAXPROCS="+procs)
			if err := native.BuildTarget(buildCtx, lib.path, src, i, env...); err != nil {
				return E.Cause(err, "build ", t.label)
			}
			links, err := linkDependencies(buildCtx, c.job.Dir, lib.path, t.cpu, c.job.Builds[i].CgoLDFLAGS)
			if err != nil {
				return E.Cause(err, "link dependencies for ", t.label)
			}
			lib.links = links
			return nil
		})
	}
	if err := builds.Wait(); err != nil {
		return err
	}
	args := []string{"-create-xcframework"}
	for _, sdk := range slices.Sorted(maps.Keys(archives)) {
		var parts, links []string
		for _, lib := range archives[sdk] {
			parts = append(parts, lib.path)
			links = append(links, lib.links...)
		}
		headers := filepath.Join(work, sdk, "Headers")
		if err := os.MkdirAll(headers, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(headers, module+".h"), src.Header, 0o644); err != nil {
			return err
		}
		var moduleMap strings.Builder
		fmt.Fprintf(&moduleMap, "module %[1]s {\n    header \"%[1]s.h\"\n", module)
		slices.Sort(links)
		for _, link := range slices.Compact(links) {
			fmt.Fprintf(&moduleMap, "    %s\n", link)
		}
		moduleMap.WriteString("    export *\n}\n")
		if err := os.WriteFile(filepath.Join(headers, "module.modulemap"), []byte(moduleMap.String()), 0o644); err != nil {
			return err
		}
		archive := parts[0]
		if len(parts) > 1 {
			archive = filepath.Join(work, sdk, "lib"+module+".a")
			merge := exec.CommandContext(ctx, "xcrun", append([]string{"lipo", "-create", "-output", archive}, parts...)...)
			if log, err := merge.CombinedOutput(); err != nil {
				return E.Cause(err, "merge ", sdk, " libraries: ", string(log))
			}
		}
		args = append(args, "-library", archive, "-headers", headers)
	}
	create := exec.CommandContext(ctx, "xcodebuild", append(args, "-output", artifact)...)
	if log, err := create.CombinedOutput(); err != nil {
		return E.Cause(err, "create XCFramework: ", string(log))
	}
	return nil
}
