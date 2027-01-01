//go:build windows

package adminbgservice

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// The service runs as SYSTEM, so no file it runs may be one its user can change: a program of the
// user's could put its own there, and be SYSTEM at the next start. Program Files (Setup) and the
// Microsoft Store's folder of apps are safe. The folders of the portable app and of one installed
// elsewhere are not, and their service runs from a copy in a folder of its own in Program Files, as
// macOS's does. Their signature is no way around it: Windows starts a service, and loads its
// libraries, without a look at it.
const serviceFolderName = "Hiddify VPN Service"

// storeApps is where the Microsoft Store puts apps, on any drive: protected as Program Files is.
var storeApps = regexp.MustCompile(`(?i)^[a-z]:\\(Program Files\\)?WindowsApps\\`)

// serviceLibraries are what the launcher loads, beside it; the core loads the second when it needs it.
var serviceLibraries = []string{"hiddify-core.dll", "libcronet.dll"}

func serviceFolder() (string, error) {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", fmt.Errorf("find Program Files: %w", err)
	}
	return filepath.Join(programs, serviceFolderName), nil
}

// under says whether path is in folder, at any depth.
func under(path, folder string) bool {
	relative, err := filepath.Rel(strings.ToLower(folder), strings.ToLower(path))
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, `..\`) && !filepath.IsAbs(relative)
}

// serviceExecutable is the copy the service is to be registered with, "" for this program itself.
func serviceExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	if storeApps.MatchString(filepath.Clean(executable)) {
		return "", nil
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		programs, err := windows.KnownFolderPath(id, 0)
		if err == nil && under(executable, programs) {
			return "", nil
		}
	}
	folder, err := serviceFolder()
	if err != nil {
		return "", err
	}
	return filepath.Join(folder, filepath.Base(executable)), nil
}

// copyServiceFiles puts this program and its libraries beside executable (serviceExecutable). The
// service is stopped; its files are free a moment later.
//
// Setup puts them there itself when it installs outside Program Files (inno_setup.sas), so only a portable
// app copies. A program that copies itself and has the copy start with Windows is what behaviour blockers look
// for, most likely why Kaspersky stopped HiddifyAdmin.exe as PDM:Trojan.Win32.Generic (hiddify-app#3221).
func copyServiceFiles(executable string) error {
	own, err := os.Executable()
	if err != nil {
		return err
	}
	folder := filepath.Dir(executable)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return fmt.Errorf("create the VPN service's folder: %w", err)
	}
	for _, name := range append([]string{filepath.Base(own)}, serviceLibraries...) {
		source := filepath.Join(filepath.Dir(own), name)
		if _, err := os.Stat(source); os.IsNotExist(err) && name != filepath.Base(own) {
			continue // a core without naive has no libcronet.dll
		}
		target := filepath.Join(folder, name)
		if sameContent(source, target) {
			continue
		}
		if err := replaceFile(source, target); err != nil {
			return fmt.Errorf("copy the VPN service's files: %w", err)
		}
	}
	return nil
}

// sameContent says whether both files can be read and have the same bytes.
func sameContent(a, b string) bool {
	first, err := os.Open(a)
	if err != nil {
		return false
	}
	defer first.Close()
	second, err := os.Open(b)
	if err != nil {
		return false
	}
	defer second.Close()
	firstInfo, err := first.Stat()
	if err != nil {
		return false
	}
	secondInfo, err := second.Stat()
	if err != nil || firstInfo.Size() != secondInfo.Size() {
		return false
	}
	left, right := make([]byte, 1<<20), make([]byte, 1<<20)
	for {
		n, err := io.ReadFull(first, left)
		m, secondErr := io.ReadFull(second, right)
		if !bytes.Equal(left[:n], right[:m]) {
			return false
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return secondErr == err
		}
		if err != nil || secondErr != nil {
			return false
		}
	}
}

func replaceFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	fresh := target + ".new"
	out, err := os.Create(fresh)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		// the old service's process may still be on its way out, with its files open
		for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(250 * time.Millisecond) {
			if err = os.Rename(fresh, target); err == nil || time.Now().After(deadline) {
				break
			}
		}
	}
	if err != nil {
		_ = os.Remove(fresh)
	}
	return err
}

// removeServiceFiles removes the copy, when there is one. What a process still runs goes at the next
// restart: the service that removes itself is one.
func removeServiceFiles() {
	folder, err := serviceFolder()
	if err != nil {
		return
	}
	own, _ := os.Executable()
	for attempt := 0; !under(own, folder) && attempt < 20; attempt++ {
		if os.RemoveAll(folder) == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		if os.Remove(path) == nil {
			continue
		}
		// under another name, which a running program's file can take: an app installed again before
		// the restart puts its service at the old one
		old := fmt.Sprintf("%s.%d.old", path, time.Now().UnixNano())
		if os.Rename(path, old) == nil {
			path = old
		}
		removeAtRestart(path)
	}
	removeAtRestart(folder)
}

func removeAtRestart(path string) {
	if name, err := windows.UTF16PtrFromString(path); err == nil {
		_ = windows.MoveFileEx(name, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
	}
}

// goneForGood says whether the app at path, which is not there, was removed: not when its drive is not
// there either, and not when the Microsoft Store put another version of it in its place.
func goneForGood(path string) bool {
	if _, err := os.Stat(filepath.VolumeName(path) + `\`); err != nil {
		return false
	}
	before, rest, store := strings.Cut(path, `\WindowsApps\`)
	if !store {
		return true
	}
	// Hiddify.App.Win_6.1.1.0_x64__publisherid: the name and the publisher stay
	parts := strings.Split(strings.SplitN(rest, `\`, 2)[0], "_")
	entries, err := os.ReadDir(before + `\WindowsApps`)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		other := strings.Split(entry.Name(), "_")
		if len(other) < 2 || !strings.EqualFold(other[0], parts[0]) || !strings.EqualFold(other[len(other)-1], parts[len(parts)-1]) {
			continue
		}
		if _, err := os.Stat(filepath.Join(before, "WindowsApps", entry.Name(), filepath.Base(path))); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// isServiceCopy says whether executable is the service's own copy.
func isServiceCopy(executable string) bool {
	folder, err := serviceFolder()
	return err == nil && under(executable, folder)
}
