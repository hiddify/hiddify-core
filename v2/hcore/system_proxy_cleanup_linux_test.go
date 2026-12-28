//go:build linux && !android

package hcore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// desktop is a GNOME of the test's own: a gsettings that keeps the keys in files, and has no session bus
// while the file "down" is there.
func desktop(t *testing.T) (get func(string) string, set func(key, value string), down string) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root sets the system proxy through su")
	}
	dir := t.TempDir()
	down = filepath.Join(dir, "down")
	script := `#!/bin/sh
[ -e "` + down + `" ] && exit 1
file="` + dir + `/$2.$3"
case "$1" in
get) read -r value < "$file"; echo "$value" ;;
set) echo "'$4'" > "$file" ;;
esac
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gsettings"), []byte(script), 0o755))
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	get = func(key string) string {
		content, _ := os.ReadFile(filepath.Join(dir, key))
		return strings.Trim(string(content), "'\n")
	}
	set = func(key, value string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, key), []byte("'"+value+"'\n"), 0o644))
	}
	return get, set, down
}

// A cleanup that failed deleted the marker: no later start of the app turned the proxy off any more.
func TestTheCleanupOfASystemProxyIsTriedAgain(t *testing.T) {
	get, set, down := desktop(t)
	previousPath := sWorkingPath
	t.Cleanup(func() {
		markUserSystemProxy("")
		sWorkingPath = previousPath
	})
	sWorkingPath = t.TempDir()
	marker := filepath.Join(sWorkingPath, "data", "system-proxy.on")
	left := func() {
		set("org.gnome.system.proxy.mode", "manual")
		set("org.gnome.system.proxy.http.host", "127.0.0.1")
		set("org.gnome.system.proxy.http.port", "2334")
		require.NoError(t, os.MkdirAll(filepath.Dir(marker), 0o755))
		require.NoError(t, os.WriteFile(marker, []byte("127.0.0.1:2334"), 0o644))
	}

	left()
	require.NoError(t, os.WriteFile(down, nil, 0o644))
	cleanupLeftovers()
	require.FileExists(t, marker)
	// an engine without a system proxy of its own writes the marker too
	engineApplying(nil)
	engineApplied(true)
	engineClosed()
	require.FileExists(t, marker)
	require.NoError(t, os.Remove(down))
	cleanupLeftovers()
	require.NoFileExists(t, marker)
	require.Equal(t, "none", get("org.gnome.system.proxy.mode"))

	// the user chose a proxy of their own since: it stays
	left()
	set("org.gnome.system.proxy.http.port", "8080")
	cleanupLeftovers()
	require.NoFileExists(t, marker)
	require.Equal(t, "manual", get("org.gnome.system.proxy.mode"))
}

func TestKDEProxyPointsAt(t *testing.T) {
	const address = "127.0.0.1:12334"
	for content, want := range map[string]bool{
		"[Proxy Settings]\nProxyType=1\nhttpProxy=http://127.0.0.1:12334\n": true,
		"[Proxy Settings]\nProxyType=1\nhttpProxy=http://127.0.0.1 12334\n": true,
		"[Proxy Settings]\nProxyType=0\nhttpProxy=http://127.0.0.1:12334\n": false,
		"[Proxy Settings]\nProxyType=1\nhttpProxy=http://10.0.0.1:8080\n":   false,
		"": false,
	} {
		require.Equal(t, want, kdeProxyPointsAt(content, address), content)
	}
}
