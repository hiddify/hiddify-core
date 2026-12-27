package project

import (
	"bytes"
	"cmp"
	"encoding/json"
	"go/version"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"
)

var (
	moduleName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	variable   = regexp.MustCompile(`\$\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)
)

type Options struct {
	Platform  string
	Target    string
	Debug     bool
	Variables []string
}

func Load(path string, options Options) ([]Job, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		path = filepath.Join(path, "ffi.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var header struct {
		Version   int               `json:"version"`
		Variables map[string]string `json:"variables"`
	}
	if err = json.Unmarshal(data, &header); err != nil {
		return nil, err
	}
	if header.Version != 2 {
		return nil, E.New("expected ffi.json version 2, got ", header.Version)
	}
	if header.Variables == nil {
		header.Variables = make(map[string]string)
	}
	for _, item := range options.Variables {
		key, value, ok := strings.Cut(item, "=")
		if !ok || !identifier.MatchString(key) {
			return nil, E.New("expected --set NAME=value")
		}
		header.Variables[key] = value
	}
	data, err = expand(data, header.Variables)
	if err != nil {
		return nil, err
	}
	var c Project
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&c); err != nil {
		return nil, err
	}
	if c.Package == "" {
		return nil, E.New("expected a package directory in ", path)
	}
	root := filepath.Dir(path)
	c.Package = abs(root, c.Package)
	cmd := exec.Command("go", "env", "GOROOT", "GOVERSION")
	cmd.Dir = c.Package
	output, err := cmd.Output()
	if err != nil {
		return nil, E.Cause(err, "read Go toolchain")
	}
	goRoot, goVersion, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	goVersion = strings.TrimPrefix(goVersion, "devel ")
	var jobs []Job
	ids := make(map[string]bool)
	for _, p := range c.Platforms {
		p.ID = cmp.Or(p.ID, p.Type)
		if ids[p.ID] {
			return nil, E.New("duplicate platform id ", p.ID)
		}
		ids[p.ID] = true
		if options.Platform != "" && options.Platform != p.Type && options.Platform != p.ID {
			continue
		}
		if p.Output != "" {
			p.Output = abs(root, p.Output)
		}
		j, err := c.job(p, root, goRoot, goVersion, options.Debug)
		if err != nil {
			return nil, E.Cause(err, p.ID)
		}
		if options.Target != "" {
			j.Builds = common.Filter(j.Builds, func(b Build) bool { return b.Target.within(options.Target) })
			if len(j.Builds) == 0 {
				continue
			}
		}
		jobs = append(jobs, j)
	}
	if len(jobs) == 0 {
		return nil, E.New("no matching platforms or targets in ", path)
	}
	return jobs, nil
}

func (c Project) job(p Platform, root, goRoot, goVersion string, debug bool) (Job, error) {
	if !moduleName.MatchString(c.Name) {
		return Job{}, E.New("invalid module name ", c.Name)
	}
	targets, err := p.prepare(c.Name)
	if err != nil {
		return Job{}, err
	}
	j := Job{Exclude: c.Exclude, Name: c.Name, Dir: c.Package, Platform: p}
	for _, target := range targets {
		flags := c.Build
		flags.Tags = slices.Clone(flags.Tags)
		flags.Overlay = make(map[string]string)
		maps.Copy(flags.Overlay, c.Build.Overlay)
		flags.apply(p.Changes)
		for _, overrides := range [][]Override{c.Overrides, p.Overrides} {
			for _, o := range overrides {
				if o.Match.matches(target, debug) {
					flags.apply(o.Changes)
				}
			}
		}
		osName := target.OS
		if osName == "macos" && p.Type == "apple" && version.Compare(goVersion, "go1.27") >= 0 {
			flags.apply(Changes{LDFlagsAppend: "-macos=" + p.MacOSVersion})
		}
		if osName == "macos" || osName == "tvos" {
			flags.apply(Changes{TagsAppend: []string{osName}})
		}
		if target.Simulator {
			flags.apply(Changes{TagsAppend: []string{osName + "simulator"}})
		}
		overlay := make(map[string]string, len(flags.Overlay))
		for name, file := range flags.Overlay {
			if file != "" {
				file = abs(root, file)
			}
			overlay[filepath.Join(goRoot, "src", name)] = file
		}
		flags.Overlay = overlay
		j.Builds = append(j.Builds, Build{Target: target, Flags: flags})
	}
	j.Platform.Targets = nil
	j.Platform.Changes = Changes{}
	j.Platform.Overrides = nil

	return j, nil
}

func expand(data []byte, variables map[string]string) ([]byte, error) {
	var err error
	var resolve func(string) string
	active := make(map[string]bool)
	resolve = func(key string) string {
		name := key[2 : len(key)-1]
		value, ok := variables[name]
		if !ok {
			err = E.New("undefined variable ", name)
			return ""
		}
		if active[name] {
			err = E.New("circular variable ", name)
			return ""
		}
		active[name] = true
		value = variable.ReplaceAllStringFunc(value, resolve)
		delete(active, name)
		variables[name] = value
		return value
	}
	expanded := variable.ReplaceAllFunc(data, func(key []byte) []byte {
		v, _ := json.Marshal(resolve(string(key)))
		return v[1 : len(v)-1]
	})
	return expanded, err
}

func abs(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}

func (p *Platform) prepare(name string) ([]Target, error) {
	if p.Output == "" {
		return nil, E.New("missing output path")
	}
	host := Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if host.OS == "darwin" {
		host.OS = "macos"
	}
	defaultTargets := []string{host.String()}
	switch p.Type {
	case "android", "kotlin":
		p.JavaPackage = cmp.Or(p.JavaPackage, "ffi."+strings.ToLower(name))
		p.LibName = cmp.Or(p.LibName, name)
		if !moduleName.MatchString(p.LibName) {
			return nil, E.New("invalid lib_name ", p.LibName)
		}
		for part := range strings.SplitSeq(p.JavaPackage, ".") {
			if !identifier.MatchString(part) {
				return nil, E.New("invalid java_package ", p.JavaPackage)
			}
		}
		if p.Type == "kotlin" {
			p.Format = cmp.Or(p.Format, "jvm")
			if p.Format != "jvm" {
				return nil, E.New("expected jvm format")
			}
			break
		}
		defaultTargets = []string{"arm64", "amd64"}
		p.MinSDK = cmp.Or(p.MinSDK, 23)
		p.Format = cmp.Or(p.Format, "aar")
		if p.Format == "maven" {
			p.Group = cmp.Or(p.Group, "ffi")
			p.ArtifactID = cmp.Or(p.ArtifactID, strings.ToLower(name))
			p.Version = cmp.Or(p.Version, "0.0.0")
		} else if p.Format != "aar" || !strings.HasSuffix(p.Output, ".aar") {
			return nil, E.New("expected Maven repository or .aar output")
		}
	case "apple":
		p.Format = cmp.Or(p.Format, "swiftpm")
		if p.Format != "swiftpm" {
			return nil, E.New("expected swiftpm format")
		}
		defaultTargets = []string{"macos/" + runtime.GOARCH}
		p.IOSVersion = cmp.Or(p.IOSVersion, "15.0")
		p.TVOSVersion = cmp.Or(p.TVOSVersion, "17.0")
		p.MacOSVersion = cmp.Or(p.MacOSVersion, "13.0")
	case "csharp":
		p.Format = cmp.Or(p.Format, "project")
		if !slices.Contains([]string{"project", "nuget"}, p.Format) {
			return nil, E.New("expected project or nuget format")
		}
		p.Namespace = cmp.Or(p.Namespace, name)
		p.Entrypoint = cmp.Or(p.Entrypoint, "Api")
		p.PackageID = cmp.Or(p.PackageID, name)
		p.Version = cmp.Or(p.Version, "1.0.0")
		for part := range strings.SplitSeq(p.Namespace, ".") {
			if !identifier.MatchString(part) {
				return nil, E.New("invalid namespace ", p.Namespace)
			}
		}
		if !identifier.MatchString(p.Entrypoint) {
			return nil, E.New("invalid entrypoint ", p.Entrypoint)
		}
	default:
		return nil, E.New("unknown platform type ", p.Type)
	}
	names := p.Targets
	if len(names) == 0 {
		names = defaultTargets
	}
	targets := make([]Target, 0, len(names))
	for _, name := range names {
		target := Target{OS: "android", Arch: name}
		if p.Type != "android" {
			osName, arch, _ := strings.Cut(name, "/")
			arch, simulator := strings.CutPrefix(arch, "simulator/")
			target = Target{OS: osName, Arch: arch, Simulator: simulator}
		}
		if !target.valid(p.Type, host) {
			return nil, E.New("unsupported ", p.Type, " target ", name)
		}
		if slices.Contains(targets, target) {
			return nil, E.New("duplicate target ", name)
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func (t Target) valid(kind string, host Target) bool {
	desktop := t.Arch == "arm64" || t.Arch == "amd64"
	switch kind {
	case "android":
		return slices.Contains([]string{"arm64", "amd64", "arm", "386"}, t.Arch)
	case "apple":
		switch t.OS {
		case "macos":
			return desktop && !t.Simulator
		case "ios", "tvos":
			return t.Arch == "arm64" || t.Simulator && t.Arch == "amd64"
		}
		return false
	case "csharp":
		return slices.Contains([]string{"windows", "macos", "linux"}, t.OS) && desktop && !t.Simulator
	default:
		return t == host
	}
}
