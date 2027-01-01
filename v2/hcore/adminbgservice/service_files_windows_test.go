package adminbgservice

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServiceRunsFromProgramFilesOnly(t *testing.T) {
	folder, err := serviceFolder()
	if err != nil {
		t.Fatal(err)
	}
	// the test runs from a folder of the user's, as a portable app does
	executable, err := serviceExecutable()
	if err != nil || filepath.Dir(executable) != folder {
		t.Fatalf("the service would run from %q (%v)", executable, err)
	}
	for path, want := range map[string]bool{
		`C:\Program Files\Hiddify\a.exe`:  true,
		`c:\program files\Hiddify\a.exe`:  true,
		`C:\Program Files (x86)\a.exe`:    false,
		`C:\Program Files Mine\a.exe`:     false,
		`C:\Program Files\..\Users\a.exe`: false,
		`D:\Program Files\Hiddify\a.exe`:  false,
	} {
		if under(path, `C:\Program Files`) != want {
			t.Errorf("under(%q) is not %v", path, want)
		}
	}
}

func TestStoreAppNeedsNoCopy(t *testing.T) {
	for path, want := range map[string]bool{
		`C:\Program Files\WindowsApps\Hiddify.App.Win_6.1.1.0_x64__p\HiddifyAdmin.exe`: true,
		`d:\windowsapps\Hiddify.App.Win_6.1.1.0_x64__p\HiddifyAdmin.exe`:               true,
		`C:\Users\a\WindowsApps\HiddifyAdmin.exe`:                                      false,
		`C:\Program Files\WindowsApps Mine\HiddifyAdmin.exe`:                           false,
	} {
		if storeApps.MatchString(path) != want {
			t.Errorf("that %q is a Store app is not %v", path, want)
		}
	}
}

func TestStoreAppGone(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "WindowsApps")
	program := func(version, publisher string) string {
		return filepath.Join(apps, "Hiddify.App.Win_"+version+"_x64__"+publisher, "HiddifyAdmin.exe")
	}
	add := func(path string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	add(program("6.1.1.0", "another"))
	old := program("6.1.1.0", "ours")
	if !goneForGood(old) {
		t.Fatal("a removed app is not gone")
	}
	add(program("6.1.2.0", "ours"))
	if goneForGood(old) {
		t.Fatal("an updated app is taken for a removed one")
	}
	if goneForGood(`Q:\Hiddify\HiddifyAdmin.exe`) {
		t.Fatal("an app on a drive that is not there is taken for a removed one")
	}
}

func TestSameContent(t *testing.T) {
	write := func(name string, size int, last byte) string {
		content := make([]byte, size)
		if size > 0 {
			content[size-1] = last
		}
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, size := range []int{0, 10, 1 << 20, 1<<20 + 5} {
		a := write("a", size, 1)
		if !sameContent(a, write("b", size, 1)) {
			t.Errorf("equal files of %d bytes differ", size)
		}
		if size > 0 && sameContent(a, write("c", size, 2)) {
			t.Errorf("different files of %d bytes are the same", size)
		}
		if sameContent(a, write("d", size+1, 1)) || sameContent(a, filepath.Join(t.TempDir(), "none")) {
			t.Errorf("a file of %d bytes is the same as a longer or a missing one", size)
		}
	}
}
