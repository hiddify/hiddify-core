//go:build linux && !android

package adminbgservice

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func prepareServiceDirectory(dir, action string) error {
	// Only the installed service owns the system path. A configured directory
	// may also be used for other purposes; leave its permissions to its owner.
	if dir != linuxControlDataDir || (action != "install" && action != "run" && action != "") {
		return os.MkdirAll(dir, 0o755)
	}
	return prepareControlDirectory(dir, 0)
}

// dir is an immediate child of the trusted /var/lib directory.
func prepareControlDirectory(dir string, uid uint32) error {
	// os.MkdirAll created a missing /var/lib before; keep doing so on minimal systems.
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o711); err != nil && !os.IsExist(err) {
		return err
	}
	f, err := os.OpenFile(dir, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	if st.Uid != uid || st.Mode&0o022 != 0 {
		return fmt.Errorf("unsafe service directory %s: expected owner UID %d and no group or other write access", dir, uid)
	}
	// Mkdir honors umask, and the AppImage may already have created the
	// directory with 0700. The app only needs to traverse it to known files.
	if st.Mode&0o711 == 0o711 {
		return nil
	}
	return unix.Fchmod(int(f.Fd()), uint32(st.Mode)&0o7777|0o711)
}

func writeBuildStamp(path string, data []byte) error {
	if filepath.Dir(path) != linuxControlDataDir {
		return os.WriteFile(path, data, 0o644)
	}
	return writePublicBuildStamp(path, data)
}

// Publish a complete, readable build id even with a private service umask or
// an old owner-only stamp. Never chmod or truncate the old directory entry.
func writePublicBuildStamp(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".build.id-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(0o644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// prepareCoreDirectory makes the engine's folder.
func prepareCoreDirectory(path string) error { return os.MkdirAll(path, 0o700) }
