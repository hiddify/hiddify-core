package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing-ffi/internal/jvm"
)

func TestKotlin(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("kotlinc"); err != nil {
		t.Skip("kotlinc is unavailable")
	}
	coroutines, err := jvm.CoroutinesJar()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	run(t, buildCLI(t), "build", "./testdata", "--platform", "kotlin", "--set", "OUT="+dir)
	dir = filepath.Join(dir, "jvm")
	jar := filepath.Join(dir, "consumer.jar")
	run(t, "kotlinc", "-Xjdk-release=8", filepath.Join(dir, "Catalog.kt"), "testdata/kotlin/Main.kt", "-classpath", coroutines, "-include-runtime", "-d", jar)
	run(t, "java", "-Djava.library.path="+dir, "-classpath", jar+string(os.PathListSeparator)+coroutines, "MainKt")
}
