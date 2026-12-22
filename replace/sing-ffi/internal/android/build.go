package android

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sagernet/sing-ffi/internal/bind"
	"github.com/sagernet/sing-ffi/internal/jvm"
	"github.com/sagernet/sing-ffi/internal/native"
	E "github.com/sagernet/sing/common/exceptions"
)

func (c *Toolchain) Build(ctx context.Context, src *bind.Sources) error {
	p, name := c.job.Platform, c.job.Name
	artifact := c.artifact()
	work, err := os.MkdirTemp("", "sing-ffi-android-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	aar := filepath.Join(work, "aar")
	if err = os.MkdirAll(filepath.Join(aar, "res"), 0o755); err != nil {
		return err
	}
	source := filepath.Join(work, name+".kt")
	if err = os.WriteFile(source, src.Kotlin, 0o644); err != nil {
		return err
	}
	args := []string{"-language-version", "2.2", "-Xjdk-release=8", "-module-name", strings.ToLower(name), "-d", filepath.Join(aar, "classes.jar")}
	coroutines := src.Async || src.AsyncCallbacks
	if coroutines {
		jar, err := jvm.CoroutinesJar()
		if err != nil {
			return err
		}
		args = append(args, "-classpath", jar)
	}
	library := "lib" + p.LibName + ".so"
	builds, ctx := native.NewGroup(ctx, len(c.targets)+1)
	builds.Go(func(procs string) error {
		compile := exec.CommandContext(ctx, "kotlinc", append(args, "-J-XX:ActiveProcessorCount="+procs, source)...)
		if log, err := compile.CombinedOutput(); err != nil {
			return E.Cause(err, "compile Kotlin bindings: ", string(log))
		}
		return nil
	})
	for i, target := range c.targets {
		builds.Go(func(procs string) error {
			path := filepath.Join(aar, "jni", target.abi)
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			lib := filepath.Join(work, target.abi+".so")
			env := append(target.env, "GOMAXPROCS="+procs)
			err := native.BuildTarget(ctx, lib, src, i, env...)
			if err != nil {
				return E.Cause(err, target.abi)
			}
			return os.Rename(lib, filepath.Join(path, library))
		})
	}
	if err = builds.Wait(); err != nil {
		return err
	}

	manifest := fmt.Sprintf(`<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="%s">
    <uses-sdk android:minSdkVersion="%d" />
</manifest>
`, p.JavaPackage, p.MinSDK)
	rules := fmt.Sprintf("-keep class %s.Native { *; }\n", p.JavaPackage)
	if src.Async {
		rules += fmt.Sprintf("-keep interface %s.Completion { *; }\n", p.JavaPackage)
	}
	if src.Callbacks {
		rules += fmt.Sprintf("-keep interface %s._Callback { *; }\n", p.JavaPackage)
	}
	for name, data := range map[string]string{"AndroidManifest.xml": manifest, "proguard.txt": rules, "R.txt": ""} {
		if err = os.WriteFile(filepath.Join(aar, name), []byte(data), 0o644); err != nil {
			return err
		}
	}
	repo := filepath.Dir(artifact)
	if err = os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	archive, err := os.CreateTemp(repo, ".sing-ffi-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	writer := zip.NewWriter(archive)
	if err = E.Errors(writer.AddFS(os.DirFS(aar)), writer.Close(), archive.Close()); err != nil {
		return err
	}
	if err = os.Chmod(archive.Name(), 0o644); err != nil {
		return err
	}
	if err = os.Rename(archive.Name(), artifact); err != nil {
		return err
	}
	if p.Format != "maven" {
		return nil
	}
	var extra string
	if coroutines {
		extra = `
        <dependency>
            <groupId>org.jetbrains.kotlinx</groupId>
            <artifactId>kotlinx-coroutines-core-jvm</artifactId>
            <version>1.10.2</version>
            <scope>runtime</scope>
        </dependency>`
	}
	pom := fmt.Sprintf(`<project xmlns="http://maven.apache.org/POM/4.0.0">
    <modelVersion>4.0.0</modelVersion>
    <groupId>%s</groupId>
    <artifactId>%s</artifactId>
    <version>%s</version>
    <packaging>aar</packaging>
    <dependencies>
        <dependency>
            <groupId>org.jetbrains.kotlin</groupId>
            <artifactId>kotlin-stdlib</artifactId>
            <version>2.2.21</version>
        </dependency>%s
    </dependencies>
</project>
`, p.Group, p.ArtifactID, p.Version, extra)
	return os.WriteFile(strings.TrimSuffix(artifact, ".aar")+".pom", []byte(pom), 0o644)
}
