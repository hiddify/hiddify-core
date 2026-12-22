// Command iosoverlay writes the go build overlay of the iOS library: Go detects no CPU features on
// iOS, so its AES, GHASH and SHA-2 run in software there. The overlay replaces the one file of
// internal/cpu that says so by one that asks the device.
//
//	go run ./cmd/internal/iosoverlay <directory>
//
// It writes <directory>/overlay.json, for GOFLAGS=-overlay=. It fails when the file of the Go
// toolchain is not the one the replacement was written for.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed cpu_arm64_ios.go.txt
var replacement []byte

// What Go's file holds without its comments.
const expected = `package cpu
func osInit() {
}`

const constraint = "//go:build arm64 && !linux && !freebsd && !android && (!darwin || ios) && !openbsd && !windows"

func main() {
	if len(os.Args) != 2 {
		fail("usage: iosoverlay <directory>")
	}
	output, err := exec.Command("go", "env", "GOROOT", "GOMODCACHE", "GOVERSION").Output()
	if err != nil {
		fail("read the Go environment: ", err)
	}
	env := strings.Split(string(output), "\n")
	if strings.HasPrefix(env[0], env[1]+string(filepath.Separator)) {
		fail("go downloaded ", env[2], " by itself, and it allows no overlay there. Install ", env[2], " or newer and run again.")
	}
	original := filepath.Join(env[0], "src", "internal", "cpu", "cpu_arm64_other.go")
	content, err := os.ReadFile(original)
	if err != nil {
		fail(err)
	}
	if err = check(string(content)); err != nil {
		fail(original, ": ", err, "\nGo changed how it detects CPU features on iOS. Check whether it finds AES by itself now, ",
			"and remove or update cmd/internal/iosoverlay.")
	}
	dir, err := filepath.Abs(os.Args[1])
	if err != nil {
		fail(err)
	}
	if err = write(dir, original); err != nil {
		fail(err)
	}
}

func check(content string) error {
	var code []string
	var constrained bool
	for line := range strings.Lines(content) {
		line = strings.TrimSpace(line)
		constrained = constrained || line == constraint
		if line != "" && !strings.HasPrefix(line, "//") {
			code = append(code, line)
		}
	}
	if !constrained {
		return fmt.Errorf("the build constraint is not %q", constraint)
	}
	if got := strings.Join(code, "\n"); got != expected {
		return fmt.Errorf("unexpected code:\n%s", got)
	}
	return nil
}

func write(dir, original string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file := filepath.Join(dir, "cpu_arm64_ios.go")
	if err := os.WriteFile(file, replacement, 0o644); err != nil {
		return err
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": {original: file}})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "overlay.json"), overlay, 0o644)
}

func fail(message ...any) {
	fmt.Fprintln(os.Stderr, "iosoverlay: "+fmt.Sprint(message...))
	os.Exit(1)
}
