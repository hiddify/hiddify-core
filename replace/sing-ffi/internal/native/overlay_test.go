package native

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing-ffi/internal/bind"
	"github.com/sagernet/sing-ffi/internal/project"
)

func TestBuildKeepsUserOverlay(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.MkdirAll(filepath.Join(dir, "value"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"go.mod":         "module example.com/overlay\n\ngo 1.26\n",
		"value/value.go": "package value\n\nvar Value = \"from disk\"\n",
		"value.txt":      "package value\n\nvar Value = \"from overlay\"\n",
		"overlay.json":   `{"Replace": {"value/value.go": "value.txt"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := "package main\n\nimport \"C\"\n\nimport \"example.com/overlay/value\"\n\n//export Print\nfunc Print() { println(value.Value) }\n\nfunc main() {}\n"
	for _, flags := range []string{"-overlay=overlay.json", "-v '-overlay=" + dir + "/overlay.json' -mod=mod"} {
		output := filepath.Join(t.TempDir(), "library")
		src := &bind.Sources{Job: &project.Job{Dir: dir, Builds: make([]project.Build, 1)}, Go: []byte(source)}
		if err := BuildTarget(t.Context(), output, src, 0, "GOFLAGS="+flags); err != nil {
			t.Fatal(err)
		}
		library, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(library, []byte("from overlay")) {
			t.Errorf("GOFLAGS=%s: overlay not used", flags)
		}
	}
}
