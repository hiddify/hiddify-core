package hcore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

func systemProxyConfig(port uint16) *option.Options {
	return &option.Options{Inbounds: []option.Inbound{{
		Type:    C.TypeMixed,
		Options: &option.HTTPMixedInboundOptions{ListenOptions: option.ListenOptions{ListenPort: port}, SetSystemProxy: true},
	}}}
}

// The marker names what the running engine changed: a refused hot reload keeps the running
// config's address (it was the new config's), and the marker goes only once the engine is closed,
// not when the state says STOPPED (StopAndAlert says it before it closes the engine).
func TestEngineMarkerFollowsWhatTheEngineRuns(t *testing.T) {
	previousPath := sWorkingPath
	t.Cleanup(func() {
		engineClosed()
		sWorkingPath = previousPath
	})
	sWorkingPath = t.TempDir()
	marker := filepath.Join(sWorkingPath, "data", "system-proxy.on")
	addresses := func() []string {
		content, err := os.ReadFile(marker)
		if os.IsNotExist(err) {
			return nil
		}
		require.NoError(t, err)
		return strings.Fields(string(content))
	}

	engineApplying(systemProxyConfig(2334))
	require.Equal(t, []string{"127.0.0.1:2334"}, addresses(), "marked before the engine applies it")
	engineApplied(true)

	engineApplying(systemProxyConfig(2335))
	require.ElementsMatch(t, []string{"127.0.0.1:2334", "127.0.0.1:2335"}, addresses(), "both while a reload applies")
	engineApplied(false)
	require.Equal(t, []string{"127.0.0.1:2334"}, addresses(), "a refused reload keeps the running config's")

	SetCoreStatus(CoreStates_STOPPED, MessageType_EMPTY, "")
	require.Equal(t, []string{"127.0.0.1:2334"}, addresses(), "STOPPED alone does not clear it")

	engineClosed()
	require.Empty(t, addresses())
}

// The marker of a TUN names its routing table, by which the cleanup knows the auto_redirect fallback
// rule for the TUN's. The marker of an older core has no table and is still read.
func TestTunMarkerNamesTheRoutingTable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux marks its TUNs")
	}
	previousPath := sWorkingPath
	t.Cleanup(func() {
		engineClosed()
		sWorkingPath = previousPath
	})
	sWorkingPath = t.TempDir()
	engineApplying(&option.Options{Inbounds: []option.Inbound{{
		Type:    C.TypeTun,
		Options: &option.TunInboundOptions{AutoRoute: true, AutoRedirect: true, IPRoute2TableIndex: 2100, IPRoute2RuleIndex: 9100},
	}}})
	content, err := os.ReadFile(filepath.Join(sWorkingPath, "data", "tun.on"))
	require.NoError(t, err)
	var tuns []tunLeftover
	require.NoError(t, json.Unmarshal(content, &tuns))
	require.Len(t, tuns, 1)
	require.Equal(t, 2100, tuns[0].cleanupOptions().IPRoute2TableIndex)
	require.Equal(t, 9100, tuns[0].cleanupOptions().IPRoute2RuleIndex)

	var old []tunLeftover
	require.NoError(t, json.Unmarshal([]byte(`[{"rule_index":9100,"auto_redirect":true}]`), &old))
	require.Equal(t, []tunLeftover{{RuleIndex: 9100, AutoRedirect: true}}, old)
	require.Zero(t, old[0].cleanupOptions().IPRoute2TableIndex, "the cleanup takes the default table")
}
