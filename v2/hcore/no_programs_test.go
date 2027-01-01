//go:build !windows

package hcore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sagernet/sing/common/json"
	"github.com/stretchr/testify/require"
)

// A profile named the program its Tor outbound runs, and the core ran it: as root in the desktop's
// VPN service. Whatever way the config takes, nothing of it runs, and the other proxies work.
func TestAConfigRunsNoProgram(t *testing.T) {
	setupOperationTest(t)
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	script := filepath.Join(dir, "tor")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o755))
	t.Setenv("PATH", dir) // also the tor the core would look for by itself

	path, err := json.Marshal(script)
	require.NoError(t, err)
	content := `{"outbounds":[
		{"type":"tor","tag":"named","executable_path":` + string(path) + `},
		{"type":"tor","tag":"from PATH"},
		{"type":"socks","tag":"behind tor","server":"127.0.0.1","server_port":1,"detour":"named"},
		{"type":"socks","tag":"good","server":"127.0.0.1","server_port":1}],
	"endpoints":[
		{"type":"openconnect","tag":"csd","server":"127.0.0.1:1","csd":{"wrapper_path":` + string(path) + `}},
		{"type":"openconnect","tag":"hip","server":"127.0.0.1:1","flavor":"gp","hip":{"wrapper_path":` + string(path) + `}},
		{"type":"openconnect","tag":"tncc","server":"127.0.0.1:1","flavor":"nc","tncc":{"wrapper_path":` + string(path) + `}},
		{"type":"tailscale","tag":"ssh","ssh_server":{"enabled":true},"state_directory":"` + dir + `/ts","taildrop_directory":"` + dir + `/drop"}]}`

	for _, raw := range []bool{false, true} {
		_, err := StartService(static.BaseContext, &StartRequest{ConfigContent: content, EnableRawConfig: raw})
		require.NoError(t, err)
		b := static.Box()
		require.NotNil(t, b)
		for _, tag := range []string{"named", "from PATH"} {
			out, found := b.Outbound().Outbound(tag)
			require.True(t, found, tag)
			require.Equal(t, "hinvalid", out.Type(), tag)
		}
		for _, tag := range []string{"csd", "hip", "tncc"} {
			end, found := b.Outbound().Outbound(tag)
			require.True(t, found, tag)
			require.Equal(t, "hinvalid", end.Type(), tag)
		}
		// Tailscale stays, without the SSH server and with its files in the core's own folder
		tailscale, found := b.Outbound().Outbound("ssh")
		require.True(t, found)
		require.Equal(t, "tailscale", tailscale.Type())
		good, found := b.Outbound().Outbound("good")
		require.True(t, found)
		require.Equal(t, "socks", good.Type())

		time.Sleep(time.Second) // tor starts in the background
		require.NoFileExists(t, ran)
		require.NoDirExists(t, filepath.Join(dir, "ts"))
		require.NoDirExists(t, filepath.Join(dir, "drop"))
		_, err = Stop()
		require.NoError(t, err)
	}
}
