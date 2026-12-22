package jvm

import (
	"os"
	"os/exec"
	"path/filepath"

	E "github.com/sagernet/sing/common/exceptions"
)

func CoroutinesJar() (string, error) {
	compiler, err := exec.LookPath("kotlinc")
	if err != nil {
		return "", err
	}
	compiler, err = filepath.EvalSymlinks(compiler)
	if err != nil {
		return "", err
	}
	root := filepath.Dir(filepath.Dir(compiler))
	for _, home := range []string{os.Getenv("KOTLIN_HOME"), root, filepath.Join(root, "libexec")} {
		if home == "" {
			continue
		}
		jar := filepath.Join(home, "lib", "kotlinx-coroutines-core-jvm.jar")
		if _, err := os.Stat(jar); err == nil {
			return jar, nil
		}
	}
	return "", E.New("missing kotlinx-coroutines-core-jvm.jar in the Kotlin distribution")
}
