package adminbgservice

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The service notices when the app it belongs to is removed, and removes itself: with the kill switch
// on, the app gone is no stop of the user's, so the firewall's rule stays (see kill_switch.go), and
// with the app removed nothing was left to remove it. The Microsoft Store tells nobody of a removal,
// and a portable app is a folder in the trash: the computer stayed offline for good. (The Store takes
// the service's program with the app, so there only a service that still runs can do this.)
//
// A wrong guess would end the protection, so it takes the app's program missing at each look for a
// minute, on a drive that is there, with no other version of it (goneForGood) and no engine running. A
// file that cannot be looked at is not a missing one.

// appPathFileName is the file, in the service's directory, that names the program that installed the
// service: the app's launcher, which Setup's uninstaller also reads (inno_setup.sas).
const appPathFileName = "app.path"

const appRemovedLooks = 3

var appLookInterval = 20 * time.Second

func appPathFile() string {
	return filepath.Join(controlDataDir(), appPathFileName)
}

// rememberApp notes the app this install is for. The service's own copy is not one.
func rememberApp() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if isServiceCopy(executable) {
		return nil
	}
	return writeBuildStamp(appPathFile(), []byte(executable))
}

// appRemoved says whether the app the service was installed for is gone. An install of a version that
// did not note it is never taken for one.
func appRemoved() bool {
	content, err := os.ReadFile(appPathFile())
	if err != nil {
		return false
	}
	path := strings.TrimSpace(string(content))
	if path == "" {
		return false
	}
	_, err = os.Stat(path)
	return os.IsNotExist(err) && goneForGood(path)
}

// watchApp calls removed once the app is gone, and returns; or when done closes.
func (s *hiddifyAdminBG) watchApp(done <-chan struct{}, removed func()) {
	ticker := time.NewTicker(appLookInterval)
	defer ticker.Stop()
	for looks := 0; ; {
		select {
		case <-done:
			return
		case <-ticker.C:
		}
		if s.running.Load() || s.fullStarts.Load() > 0 || !appRemoved() {
			looks = 0
			continue
		}
		if looks++; looks == appRemovedLooks {
			removed()
			return
		}
	}
}

// removeItself is what `admin_bgservice uninstall` does, from inside: the firewall first.
func (m *hiddifyNext) removeItself(uninstall, stop func() error) {
	log.Print("admin_bgservice: the app was removed: the VPN service removes itself")
	_ = m.adminBg.stopService()
	if err := uninstall(); err != nil {
		log.Printf("admin_bgservice: the service could not be removed: %v", err)
	}
	removeServiceFiles()
	_ = os.Remove(appPathFile())
	if err := stop(); err != nil {
		log.Printf("admin_bgservice: the service could not be stopped: %v", err)
		exitProcess(0)
	}
}
