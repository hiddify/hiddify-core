//go:build linux && !android

package adminbgservice

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func checkMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s: mode %04o, want %04o", path, got, want)
	}
}

func TestInstalledControlDirectory(t *testing.T) {
	// umask is process-wide. Keep it out of the rest of the test suite.
	if os.Getenv("HIDDIFY_TEST_PRIVATE_UMASK") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestInstalledControlDirectory$")
		cmd.Env = append(os.Environ(), "HIDDIFY_TEST_PRIVATE_UMASK=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	previous := unix.Umask(0o077)
	defer unix.Umask(previous)
	for _, migrated := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "service")
		t.Setenv("HIDDIFY_ADMIN_BG_DATA", dir)
		base, work := fullCoreDirectories()
		if migrated {
			foregroundSecret = strings.Repeat("x", 64)
			if _, err := fullCoreOptions(&AdminBgStartRequest{}); err != nil {
				t.Fatal(err)
			}
			foregroundSecret = ""
			checkMode(t, dir, 0o700)
		}
		for i := 0; i < 2; i++ {
			if err := prepareControlDirectory(dir, uint32(os.Geteuid())); err != nil {
				t.Fatal(err)
			}
			checkMode(t, dir, 0o711)
		}
		if migrated {
			checkMode(t, base, 0o700)
			checkMode(t, work, 0o700)
		}
		if _, err := EnsureControlSecret(""); err != nil {
			t.Fatal(err)
		}
		checkMode(t, controlSecretPath(), 0o600)
		stamp := buildStampPath()
		if err := writePublicBuildStamp(stamp, []byte("build\n")); err != nil {
			t.Fatal(err)
		}
		checkMode(t, stamp, 0o644)
	}
}

func TestRejectUnsafeControlDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	uid := uint32(os.Geteuid())
	link := filepath.Join(t.TempDir(), "service")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := prepareControlDirectory(link, uid); err == nil {
		t.Error("accepted a symlink")
	}
	if err := prepareControlDirectory(dir, uid+1); err == nil {
		t.Error("accepted a directory owned by another user")
	}
	checkMode(t, dir, 0o700)
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := prepareControlDirectory(dir, uid); err == nil {
		t.Error("accepted a group-writable directory")
	}
	checkMode(t, dir, 0o770)
}

func TestConfiguredServiceDirectoryKeepsItsMode(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := prepareServiceDirectory(dir, "install"); err != nil {
		t.Fatal(err)
	}
	checkMode(t, dir, 0o700)
}

func TestReplaceBuildStamp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "private")
	if err := os.WriteFile(target, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := filepath.Join(dir, "build.id")
	if err := os.Symlink(target, stamp); err != nil {
		t.Fatal(err)
	}
	if err := writePublicBuildStamp(stamp, []byte("new")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{target: "private", stamp: "new"} {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != want {
			t.Errorf("read %s: got %q, %v; want %q", path, b, err, want)
		}
	}
	checkMode(t, target, 0o600)
	checkMode(t, stamp, 0o644)
}
