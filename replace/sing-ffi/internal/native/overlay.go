package native

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	E "github.com/sagernet/sing/common/exceptions"
)

var overlayFlag = regexp.MustCompile(`(?:^|\s)(?:'--?overlay=([^']*)'|"--?overlay=([^"]*)"|--?overlay=(\S*))`)

// userOverlay returns the replacements of the -overlay in GOFLAGS, which our own -overlay would override.
func userOverlay(dir string, env []string) (map[string]string, error) {
	overlay := struct{ Replace map[string]string }{make(map[string]string)}
	cmd := exec.Command("go", "env", "GOFLAGS")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), env...)
	flags, err := cmd.Output()
	if err != nil {
		return nil, E.Cause(err, "read GOFLAGS")
	}
	matches := overlayFlag.FindAllStringSubmatch(string(flags), -1)
	if len(matches) == 0 {
		return overlay.Replace, nil
	}
	last := matches[len(matches)-1]
	path := last[1] + last[2] + last[3]
	if path == "" {
		return overlay.Replace, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, E.Cause(err, "read GOFLAGS overlay")
	}
	if err = json.Unmarshal(content, &overlay); err != nil {
		return nil, E.Cause(err, "parse GOFLAGS overlay")
	}
	if overlay.Replace == nil {
		overlay.Replace = make(map[string]string)
	}
	return overlay.Replace, nil
}
