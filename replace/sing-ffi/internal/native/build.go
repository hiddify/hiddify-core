package native

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/sagernet/sing-ffi/internal/bind"
	E "github.com/sagernet/sing/common/exceptions"
)

func BuildTarget(ctx context.Context, output string, src *bind.Sources, index int, env ...string) error {
	job := src.Job
	selected := job.Builds[index]
	work, err := os.MkdirTemp("", "sing-ffi-go-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	files := []string{"sing_ffi_main.go"}
	sources := [][]byte{src.Go}
	if len(src.JNI) != 0 {
		files = append(files, "sing_ffi_jni.go")
		sources = append(sources, src.JNI)
	}
	replace, err := userOverlay(job.Dir, env)
	if err != nil {
		return err
	}
	for i, filename := range files {
		path := filepath.Join(work, filename)
		if err = os.WriteFile(path, append([]byte("//go:build ignore\n\n"), sources[i]...), 0o644); err != nil {
			return err
		}
		replace[filename] = path
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		return err
	}
	overlayPath := filepath.Join(work, "overlay.json")
	if err = os.WriteFile(overlayPath, overlay, 0o644); err != nil {
		return err
	}
	args := append([]string{"build", "-buildmode=" + job.BuildMode(), "-overlay=" + overlayPath, "-o", output}, selected.BuildFlags()...)
	if job.Rebuild {
		args = append(args, "-a")
	}
	build := exec.CommandContext(ctx, "go", append(args, files...)...)
	build.Dir = job.Dir
	build.Env = append(build.Environ(), "CGO_ENABLED=1", "ZERO_AR_DATE=1")
	build.Env = append(build.Env, env...)
	if log, err := build.CombinedOutput(); err != nil {
		return E.Cause(err, "build Go ", job.BuildMode(), ": ", string(log))
	}
	return nil
}
