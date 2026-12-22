package csharp

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/sagernet/sing-ffi/internal/bind"
	"github.com/sagernet/sing-ffi/internal/native"
	"github.com/sagernet/sing-ffi/internal/project"
	E "github.com/sagernet/sing/common/exceptions"
)

func (c *Toolchain) Build(ctx context.Context, src *bind.Sources) error {
	p := c.job.Platform
	parent := p.Output
	if p.Format == "project" {
		parent = filepath.Dir(p.Output)
	}
	err := os.MkdirAll(parent, 0o755)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(parent, ".sing-ffi-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	stage := filepath.Join(work, "project")
	builds, buildCtx := native.NewGroup(ctx, len(c.targets))
	for i, t := range c.targets {
		builds.Go(func(procs string) error {
			path := filepath.Join(stage, t.library)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			env := append(t.env, "GOMAXPROCS="+procs)
			if err := native.BuildTarget(buildCtx, path, src, i, env...); err != nil {
				return E.Cause(err, "build ", t.name)
			}
			return nil
		})
	}
	if err = builds.Wait(); err != nil {
		return err
	}
	manifest := filepath.Join(stage, c.job.Name+".csproj")
	if err = os.WriteFile(manifest, projectFile(p, c.targets), 0o644); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, "Bindings.cs"), src.CSharp, 0o644); err != nil {
		return err
	}
	if p.Format == "nuget" {
		pack := exec.CommandContext(ctx, "dotnet", "pack", manifest, "-o", p.Output, "-p:NuGetAudit=false")
		if log, err := pack.CombinedOutput(); err != nil {
			return E.Cause(err, "pack NuGet: ", string(log))
		}
		return nil
	}
	if err = os.Rename(p.Output, filepath.Join(work, "old")); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(stage, p.Output)
}

const projectHeader = `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <TargetFramework>net8.0</TargetFramework>
    <AllowUnsafeBlocks>true</AllowUnsafeBlocks>
    <Nullable>enable</Nullable>
`

func projectFile(p project.Platform, targets []target) []byte {
	var b bytes.Buffer
	b.WriteString(projectHeader)
	b.WriteString("    <AssemblyName>$(MSBuildProjectName).Bindings</AssemblyName>\n")
	fmt.Fprintf(&b, "    <PackageId>%s</PackageId>\n    <Version>%s</Version>\n", p.PackageID, p.Version)
	if len(targets) > 1 {
		b.WriteString(`    <IsRidAgnostic>false</IsRidAgnostic>
    <_SingFfiRuntime>$(RuntimeIdentifier)</_SingFfiRuntime>
    <_SingFfiRuntime Condition="'$(_SingFfiRuntime)' == ''">$(NETCoreSdkRuntimeIdentifier)</_SingFfiRuntime>
`)
	}
	b.WriteString("  </PropertyGroup>\n  <ItemGroup>\n")
	for _, t := range targets {
		file := filepath.Base(t.library)
		folder := "runtimes/" + t.rid + "/native/"
		if len(targets) == 1 {
			fmt.Fprintf(&b, "    <None Update=\"%s\" CopyToOutputDirectory=\"PreserveNewest\" Pack=\"true\" PackagePath=\"%s\" />\n", file, folder)
		} else {
			fmt.Fprintf(&b, `    <None Update="%[1]s" Pack="true" PackagePath="%[1]s">
      <CopyToOutputDirectory Condition="'$(_SingFfiRuntime)' == '%[3]s'">PreserveNewest</CopyToOutputDirectory>
      <TargetPath>%[2]s</TargetPath>
    </None>
`, t.library, file, t.rid)
		}
	}
	b.WriteString("  </ItemGroup>\n</Project>\n")
	return b.Bytes()
}
