package adminbgservice

import (
	"path/filepath"
	"strings"
	"testing"
)

// On Windows every user could read the profile in the engine's folder; the app still reads the build id
// and the certificate beside it.
func TestTheEnginesFolderIsPrivate(t *testing.T) {
	t.Setenv("HIDDIFY_ADMIN_BG_DATA", t.TempDir())
	base, work := fullCoreDirectories()
	rights := func(directory string) string {
		relative, err := filepath.Rel(serviceDataDirectory(), directory)
		if err != nil {
			t.Fatal(err)
		}
		is := serviceDirectoryRights
		for _, name := range strings.Split(relative, string(filepath.Separator)) {
			is = rightsBelow(is, name)
		}
		return is
	}
	for _, directory := range []string{base, work, filepath.Join(work, "data"), filepath.Join(work, "resources")} {
		if got := rights(directory); got != privateDirectoryRights {
			t.Errorf("%s has the rights %s", directory, got)
		}
	}
	if rights(filepath.Join(serviceDataDirectory(), "other")) != serviceDirectoryRights {
		t.Error("another folder is private")
	}
	for _, private := range []string{privateDirectoryRights, privateFileRights} {
		if strings.Contains(private, "BU)") || !strings.HasPrefix(private, "D:P") {
			t.Errorf("%s is not private", private)
		}
	}
}
