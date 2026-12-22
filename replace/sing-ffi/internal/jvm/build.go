package jvm

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sagernet/sing-ffi/internal/bind"
	"github.com/sagernet/sing-ffi/internal/native"
	"github.com/sagernet/sing-ffi/internal/project"
	E "github.com/sagernet/sing/common/exceptions"
)

type Toolchain struct {
	job *project.Job
	env []string
}

func Resolve(ctx context.Context, job *project.Job) (*Toolchain, error) {
	home := os.Getenv("JAVA_HOME")
	if home == "" {
		info, err := exec.CommandContext(ctx, "java", "-XshowSettings:properties", "-version").CombinedOutput()
		if err != nil {
			return nil, E.Cause(err, "find Java installation: ", string(info))
		}
		for line := range strings.SplitSeq(string(info), "\n") {
			if path, ok := strings.CutPrefix(strings.TrimSpace(line), "java.home = "); ok {
				home = path
				break
			}
		}
	}
	include := filepath.Join(home, "include")
	if _, err := os.Stat(filepath.Join(include, "jni.h")); err != nil {
		return nil, E.Cause(err, "set JAVA_HOME to a JDK with JNI headers")
	}
	platform := runtime.GOOS
	if platform == "windows" {
		platform = "win32"
	}
	flags := os.Getenv("CGO_CPPFLAGS") + " \"-I" + include + "\" \"-I" + filepath.Join(include, platform) + "\""
	env := []string{"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=1", "CGO_CPPFLAGS=" + flags}
	return &Toolchain{job, env}, nil
}

func (c *Toolchain) Environments() [][]string {
	return [][]string{c.env}
}

func (c *Toolchain) Tools(context.Context) ([]string, error) {
	return nil, nil
}

func (c *Toolchain) Outputs() []string {
	output := c.job.Platform.Output
	return []string{filepath.Join(output, c.job.Name+".kt"), filepath.Join(output, c.library())}
}

func (c *Toolchain) library() string {
	libName := c.job.Platform.LibName
	switch runtime.GOOS {
	case "darwin":
		return "lib" + libName + ".dylib"
	case "windows":
		return libName + ".dll"
	default:
		return "lib" + libName + ".so"
	}
}

func (c *Toolchain) Build(ctx context.Context, src *bind.Sources) error {
	output := c.job.Platform.Output
	err := os.MkdirAll(output, 0o755)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp(output, ".sing-ffi-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	library := c.library()
	artifact := filepath.Join(work, library)
	if err = native.BuildTarget(ctx, artifact, src, 0, c.env...); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(output, c.job.Name+".kt"), src.Kotlin, 0o644); err != nil {
		return err
	}
	return os.Rename(artifact, filepath.Join(output, library))
}
