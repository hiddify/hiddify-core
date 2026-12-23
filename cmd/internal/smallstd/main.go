// Command smallstd writes a `go build -overlay` file that lets the Go linker drop unused methods.
//
//	go run ./cmd/internal/smallstd <output directory>
//
// text/template looks a method up by a name known only at run time. One such lookup anywhere in the
// program makes the linker keep every exported method of every type, about 16 MB of this core. The
// overlay looks up only the names in templateMethods, as constants, which the linker follows one by
// one. A template naming another method fails with text/template's own "can't evaluate field" error.
//
// It prints the path of the overlay, or nothing when Go cannot use one (a warning says why).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// templateMethods are the methods the templates of this program call: Addr is the Tailscale DERP
// debug page, the others are Xray's HTTP header templates ({{.Source.NetAddr}}).
var templateMethods = []string{"Addr", "NetAddr", "String"}

const lookup = "ptr.MethodByName(fieldName)"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smallstd:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: smallstd <output directory>")
	}
	dir, err := filepath.Abs(os.Args[1])
	if err != nil {
		return err
	}
	env, err := exec.Command("go", "env", "GOROOT", "GOMODCACHE").Output()
	if err != nil {
		return fmt.Errorf("go env: %w", err)
	}
	lines := strings.Split(strings.ReplaceAll(string(env), "\r", ""), "\n")
	goroot, modcache := lines[0], lines[1]
	if strings.HasPrefix(goroot, modcache+string(filepath.Separator)) {
		fmt.Fprintln(os.Stderr, "smallstd: warning: Go was downloaded into the module cache, where it takes no overlay: the core is about 16 MB larger. Install the Go version of go.mod.")
		return nil
	}
	source := filepath.Join(goroot, "src", "text", "template", "exec.go")
	content, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	patched, err := patch(string(content))
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	target := filepath.Join(dir, "text_template_exec.go")
	if err = os.WriteFile(target, []byte(patched), 0o644); err != nil {
		return err
	}
	overlay, err := json.Marshal(map[string]map[string]string{"Replace": {source: target}})
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "overlay.json")
	if err = os.WriteFile(path, overlay, 0o644); err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

func patch(source string) (string, error) {
	if n := strings.Count(source, lookup); n != 1 {
		return "", fmt.Errorf("found %d times %q, want 1: this Go version needs a new patch", n, lookup)
	}
	var b strings.Builder
	b.WriteString(strings.Replace(source, lookup, "knownMethod(ptr, fieldName)", 1))
	b.WriteString("\nfunc knownMethod(v reflect.Value, name string) reflect.Value {\n\tswitch name {\n")
	for _, name := range templateMethods {
		fmt.Fprintf(&b, "\tcase %q:\n\t\treturn v.MethodByName(%q)\n", name, name)
	}
	b.WriteString("\t}\n\treturn reflect.Value{}\n}\n")
	return b.String(), nil
}
