package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing-box/include"
	"github.com/stretchr/testify/require"
)

// The box takes a broken outbound as long as another one is right. scheck does not, but a reload of srun does, as its
// start did: it refused every SIGHUP after that.
func TestH_CheckIsStrict(t *testing.T) {
	globalCtx = include.Context(context.Background())
	good := `{"type": "socks", "tag": "good", "server": "127.0.0.1", "server_port": 1080}`
	for name, test := range map[string]struct{ config, says string }{
		"good":     {`{"outbounds": [` + good + `]}`, ""},
		"outbound": {`{"outbounds": [` + good + `, {"type": "nonsense", "tag": "bad"}]}`, "nonsense"},
		"endpoint": {`{"outbounds": [` + good + `], "endpoints": [{"type": "wireguard", "tag": "bad", "address": ["10.0.0.1/24"], "private_key": "x"}]}`, "bad"},
	} {
		t.Run(name, func(t *testing.T) {
			configPaths = []string{filepath.Join(t.TempDir(), "config.json")}
			require.NoError(t, os.WriteFile(configPaths[0], []byte(test.config), 0o600))
			require.NoError(t, check(false), "srun starts with it")
			err := check(true)
			if test.says == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.says)
			}
		})
	}
	configPaths = []string{filepath.Join(t.TempDir(), "config.json")}
	require.NoError(t, os.WriteFile(configPaths[0], []byte(`{"inbounds": [{"type": "nonsense"}], "outbounds": [`+good+`]}`), 0o600))
	require.Error(t, check(false), "srun does not start with it")
}
