package android

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/sagernet/sing-ffi/internal/jvm"
	"github.com/sagernet/sing-ffi/internal/project"
	"github.com/sagernet/sing/common"
	E "github.com/sagernet/sing/common/exceptions"

	"golang.org/x/mod/semver"
)

var coordinate = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)

type Toolchain struct {
	job     *project.Job
	targets []target
}

type target struct {
	abi string
	env []string
}

var targets = map[string]struct{ abi, triple string }{
	"arm64": {"arm64-v8a", "aarch64-linux-android"},
	"amd64": {"x86_64", "x86_64-linux-android"},
	"arm":   {"armeabi-v7a", "armv7a-linux-androideabi"},
	"386":   {"x86", "i686-linux-android"},
}

func Resolve(job *project.Job) (*Toolchain, error) {
	p := job.Platform
	if p.Format == "maven" && (!coordinate.MatchString(p.Group) || !coordinate.MatchString(p.ArtifactID) || !coordinate.MatchString(p.Version)) {
		return nil, E.New("invalid Maven coordinates")
	}
	root, err := ndkRoot(p.NDKVersion)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "meta", "platforms.json"))
	if err != nil {
		return nil, E.Cause(err, "read Android NDK platform levels")
	}
	var levels struct{ Min, Max int }
	if err = json.Unmarshal(data, &levels); err != nil {
		return nil, err
	}
	if p.MinSDK < levels.Min || p.MinSDK > levels.Max {
		return nil, E.New("Android API ", p.MinSDK, " outside NDK range ", levels.Min, "-", levels.Max)
	}
	bin := filepath.Join(root, "toolchains", "llvm", "prebuilt", runtime.GOOS+"-x86_64", "bin")
	if _, err = os.Stat(bin); err != nil {
		return nil, err
	}
	ldflags := "-Wl,-z,max-page-size=16384,-soname,lib" + p.LibName + ".so"
	switch {
	case p.MinSDK >= 28:
		ldflags += ",--pack-dyn-relocs=android+relr"
		if p.MinSDK < 30 {
			ldflags += ",--use-android-relr-tags"
		}
	case p.MinSDK >= 23:
		ldflags += ",--pack-dyn-relocs=android"
	}
	c := &Toolchain{job: job}
	for _, build := range job.Builds {
		arch := build.Target.Arch
		t := targets[arch]
		flags := " --target=" + t.triple + strconv.Itoa(p.MinSDK)
		env := []string{
			"GOOS=android", "GOARCH=" + arch, "CGO_ENABLED=1",
			fmt.Sprintf("CC=%q%s", filepath.Join(bin, "clang"), flags),
			fmt.Sprintf("CXX=%q%s", filepath.Join(bin, "clang++"), flags),
			"CGO_LDFLAGS=" + ldflags,
		}
		if arch == "arm" {
			env = append(env, "GOARM=7")
		}
		c.targets = append(c.targets, target{t.abi, env})
	}
	return c, nil
}

func (c *Toolchain) Environments() [][]string {
	return common.Map(c.targets, func(t target) []string { return t.env })
}

func (c *Toolchain) Tools(context.Context) ([]string, error) {
	jar, err := jvm.CoroutinesJar()
	if err != nil {
		return nil, err
	}
	return []string{"kotlinc", "java", jar, filepath.Join(filepath.Dir(jar), "kotlin-compiler.jar")}, nil
}

func (c *Toolchain) Outputs() []string {
	path := c.artifact()
	if c.job.Platform.Format == "maven" {
		return []string{path, strings.TrimSuffix(path, ".aar") + ".pom"}
	}
	return []string{path}
}

func (c *Toolchain) artifact() string {
	p := c.job.Platform
	if p.Format == "maven" {
		return filepath.Join(p.Output, strings.ReplaceAll(p.Group, ".", "/"), p.ArtifactID, p.Version, p.ArtifactID+"-"+p.Version+".aar")
	}
	return p.Output
}

func ndkRoot(version string) (string, error) {
	if version != "" && !semver.IsValid("v"+version) {
		return "", E.New("invalid Android NDK version ", version)
	}
	if root := os.Getenv("ANDROID_NDK_HOME"); root != "" {
		if version == "" {
			return root, nil
		}
		properties, err := os.ReadFile(filepath.Join(root, "source.properties"))
		if err == nil {
			for line := range strings.Lines(string(properties)) {
				key, value, _ := strings.Cut(line, "=")
				if strings.TrimSpace(key) == "Pkg.Revision" && strings.TrimSpace(value) == version {
					return root, nil
				}
			}
		}
	}
	sdk := cmp.Or(os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"))
	if sdk == "" {
		if version != "" {
			return "", E.New("Android NDK ", version, " not found, set ANDROID_HOME or ANDROID_NDK_HOME")
		}
		return "", E.New("set ANDROID_HOME or ANDROID_NDK_HOME")
	}
	if version != "" {
		return filepath.Join(sdk, "ndk", version), nil
	}
	versions, err := filepath.Glob(filepath.Join(sdk, "ndk", "[0-9]*"))
	if err != nil {
		return "", err
	}
	if len(versions) == 0 {
		return "", E.New("no Android NDK in ", sdk)
	}
	return slices.MaxFunc(versions, func(a, b string) int {
		return semver.Compare("v"+filepath.Base(a), "v"+filepath.Base(b))
	}), nil
}
