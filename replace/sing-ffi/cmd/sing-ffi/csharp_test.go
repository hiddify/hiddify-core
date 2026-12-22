package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNuGetPackage(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("dotnet"); err != nil {
		t.Skip(".NET SDK is required")
	}
	dir := t.TempDir()
	consumer := filepath.Join(dir, "consumer")
	if err := os.CopyFS(consumer, os.DirFS("testdata/dotnet")); err != nil {
		t.Fatal(err)
	}
	run(t, buildCLI(t), "build", "./testdata/ffi.json", "--platform", "csharp", "--set", "OUT="+consumer)
	run(t, "dotnet", "run", "--project", consumer)
}
