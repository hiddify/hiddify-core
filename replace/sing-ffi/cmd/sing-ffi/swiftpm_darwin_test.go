package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwiftPackage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/consumer")); err != nil {
		t.Fatal(err)
	}
	cli := buildCLI(t)
	local := filepath.Join(dir, "Catalog")
	run(t, cli, "build", "./testdata", "--platform", "apple", "--target", "macos", "--set", "OUT="+dir)
	run(t, "swift", "run", "--package-path", dir)

	const url = "https://example.org/downloads/CCatalog.xcframework.zip"
	release := filepath.Join(dir, "release")
	run(t, cli, "package", "--url", url, "-o", release, local)
	checksum := strings.TrimSpace(string(run(t, "swift", "package", "compute-checksum", filepath.Join(release, "CCatalog.xcframework.zip"))))
	var manifest struct {
		Targets []struct{ Name, URL, Checksum string }
	}
	if err := json.Unmarshal(run(t, "swift", "package", "--package-path", release, "dump-package"), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, target := range manifest.Targets {
		if target.Name == "CCatalog" && target.URL == url && target.Checksum == checksum {
			return
		}
	}
	t.Fatal("missing remote XCFramework or incorrect checksum")
}
