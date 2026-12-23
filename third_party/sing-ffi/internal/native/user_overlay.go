package native

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
)

// overlayEnv names a `go build -overlay` file of the project. sing-ffi passes an -overlay of its own,
// which hides one set in GOFLAGS, so the two are merged here.
const overlayEnv = "SING_FFI_OVERLAY"

func withUserOverlay(replace map[string]string) (map[string]string, error) {
	path := os.Getenv(overlayEnv)
	if path == "" {
		return replace, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var user struct{ Replace map[string]string }
	if err = json.Unmarshal(content, &user); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	merged := maps.Clone(user.Replace)
	if merged == nil {
		merged = make(map[string]string)
	}
	for from, to := range replace {
		if _, both := merged[from]; both {
			return nil, fmt.Errorf("%s: %s is already replaced by sing-ffi", path, from)
		}
		merged[from] = to
	}
	return merged, nil
}
