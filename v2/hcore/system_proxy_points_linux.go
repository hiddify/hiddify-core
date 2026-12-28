//go:build linux && !android

package hcore

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// systemProxyMayPointAt says whether the user's system proxy may still point at address: a proxy the
// user chose since is left alone. What can not be read counts as pointing there.
func systemProxyMayPointAt(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || os.Getuid() == 0 { // root does not see the user's settings
		return true
	}
	if _, err := exec.LookPath("gsettings"); err == nil {
		get := func(schema, key string) (string, bool) {
			out, err := exec.Command("gsettings", "get", schema, key).Output()
			return strings.Trim(strings.TrimSpace(string(out)), "'"), err == nil
		}
		mode, read := get("org.gnome.system.proxy", "mode")
		if !read {
			return true
		}
		if mode == "manual" {
			gnomeHost, readHost := get("org.gnome.system.proxy.http", "host")
			gnomePort, readPort := get("org.gnome.system.proxy.http", "port")
			if !readHost || !readPort || gnomeHost == host && gnomePort == port {
				return true
			}
		}
	}
	directory, err := os.UserConfigDir()
	if err != nil {
		return true
	}
	content, err := os.ReadFile(filepath.Join(directory, "kioslaverc"))
	if err != nil {
		return !os.IsNotExist(err)
	}
	return kdeProxyPointsAt(string(content), address)
}

// kdeProxyPointsAt reads KDE's kioslaverc: ProxyType=1 is a proxy set by hand.
func kdeProxyPointsAt(content string, address string) bool {
	values := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	// KDE itself writes "http://host port", kwriteconfig what it is given
	proxy := strings.ReplaceAll(strings.TrimPrefix(values["httpProxy"], "http://"), " ", ":")
	return values["ProxyType"] == "1" && proxy == address
}
