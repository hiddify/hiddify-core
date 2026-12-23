package native

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	E "github.com/sagernet/sing/common/exceptions"
)

// The build constraints Go 1.28 changed to detect CPU features on iOS (go.dev/issue/80931).
var iosCPUConstraints = map[string][2]string{
	"cpu_arm64_darwin.go": {"arm64 && darwin && !ios", "arm64 && darwin"},
	"cpu_arm64_other.go":  {"(!darwin || ios)", "!darwin"},
	"cpu_darwin.go":       {"darwin && !ios", "darwin"},
}

// iosCPUFiles backports that change to older Go versions, which run AES and SHA-2 in software on iOS.
// It writes the changed files to work and returns them by the path they replace.
func iosCPUFiles(ctx context.Context, work, dir string, env []string) (map[string]string, error) {
	replace := make(map[string]string)
	cmd := exec.CommandContext(ctx, "go", "env", "GOOS", "GOARCH", "GOROOT", "GOMODCACHE")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), env...)
	output, err := cmd.Output()
	if err != nil {
		return nil, E.Cause(err, "read Go environment")
	}
	values := strings.Split(string(output), "\n")
	goos, goarch, goroot, modCache := values[0], values[1], values[2], values[3]
	// Go does not allow an overlay on a toolchain it downloaded into the module cache.
	if goos != "ios" || goarch != "arm64" || strings.HasPrefix(goroot, modCache+string(filepath.Separator)) {
		return replace, nil
	}
	for name, constraint := range iosCPUConstraints {
		source := filepath.Join(goroot, "src", "internal", "cpu", name)
		content, err := os.ReadFile(source)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(content), constraint[0]) {
			return make(map[string]string), nil
		}
		path := filepath.Join(work, name)
		if err = os.WriteFile(path, []byte(strings.Replace(string(content), constraint[0], constraint[1], 1)), 0o644); err != nil {
			return nil, err
		}
		replace[source] = path
	}
	return replace, nil
}

func writeOverlay(work string, replace map[string]string) (string, error) {
	replace, err := withUserOverlay(replace)
	if err != nil {
		return "", err
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		return "", err
	}
	path := filepath.Join(work, "overlay.json")
	return path, os.WriteFile(path, overlay, 0o644)
}
