package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/sagernet/sing-ffi/internal/native"
	"github.com/sagernet/sing-ffi/internal/project"
	E "github.com/sagernet/sing/common/exceptions"
)

type buildCache struct {
	path    string
	inputs  []byte
	outputs []string
}

func checkBuild(ctx context.Context, job *project.Job, tools toolchain) (buildCache, error) {
	cache := buildCache{outputs: tools.Outputs()}
	envs := tools.Environments()
	h := sha256.New()
	err := native.Inspect(ctx, job, envs, h)
	if err != nil {
		return cache, err
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return cache, err
	}
	executable, err := os.Executable()
	if err != nil {
		return cache, err
	}
	if err = hashFile(h, executable); err != nil {
		return cache, err
	}
	if err = json.NewEncoder(h).Encode(job); err != nil {
		return cache, err
	}
	for _, key := range []string{"GOFLAGS", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS", "CC", "CXX", "SDKROOT", "DEVELOPER_DIR", "JAVA_HOME", "KOTLIN_HOME"} {
		fmt.Fprintf(h, "%s=%s\x00", key, os.Getenv(key))
	}
	names, err := tools.Tools(ctx)
	if err != nil {
		return cache, err
	}
	for _, tool := range names {
		if !filepath.IsAbs(tool) {
			tool, err = exec.LookPath(tool)
			if err != nil {
				return cache, err
			}
		}
		path, err := filepath.EvalSymlinks(tool)
		if err != nil {
			return cache, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return cache, err
		}
		fmt.Fprintf(h, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
	}

	libraries := make(map[string]bool)
	for _, build := range job.Builds {
		for _, path := range build.CgoLDFLAGS {
			if !filepath.IsAbs(path) || libraries[path] {
				continue
			}
			libraries[path] = true
			info, err := os.Stat(path)
			if err != nil {
				return cache, err
			}
			if info.IsDir() {
				continue
			}
			if err = hashFile(h, path); err != nil {
				return cache, err
			}
		}
	}
	cache.inputs = h.Sum(nil)
	cache.path = filepath.Join(root, "sing-ffi", fmt.Sprintf("%x", sha256.Sum256([]byte(cache.outputs[0]))))
	return cache, nil
}

func hashFile(h hash.Hash, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(h, file)
	return err
}

func (c buildCache) fingerprint() []byte {
	h := sha256.New()
	for _, output := range c.outputs {
		err := filepath.WalkDir(output, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			fmt.Fprintln(h, path)
			return hashFile(h, path)
		})
		if err != nil {
			return nil
		}
	}
	return h.Sum(c.inputs)
}

func (c buildCache) current() bool {
	stamp, err := os.ReadFile(c.path)
	return err == nil && bytes.HasPrefix(stamp, c.inputs) && bytes.Equal(stamp, c.fingerprint())
}

func (c buildCache) save() error {
	stamp := c.fingerprint()
	if stamp == nil {
		return E.New("missing build outputs")
	}
	err := os.MkdirAll(filepath.Dir(c.path), 0o700)
	if err != nil {
		return err
	}
	return os.WriteFile(c.path, stamp, 0o600)
}
