package hcore

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// builtStandalone is the clash API's address and secret of the config built with hopts, and what was
// printed.
func builtStandalone(t *testing.T, hopts *config.HiddifyOptions) (controller, secret, printed string) {
	t.Helper()
	stdout := os.Stdout
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = writer
	content, buildErr := buildStandaloneConfig(libbox.BaseContext(nil), &config.ReadOptions{
		Content: `{"outbounds":[{"type":"socks","tag":"proxy-a","server":"192.0.2.1","server_port":1080}]}`,
	}, hopts)
	os.Stdout = stdout
	writer.Close()
	output, _ := io.ReadAll(reader)
	require.NoError(t, buildErr)
	var built struct {
		Experimental struct {
			ClashAPI struct {
				ExternalController string `json:"external_controller"`
				Secret             string `json:"secret"`
			} `json:"clash_api"`
		} `json:"experimental"`
	}
	require.NoError(t, json.Unmarshal([]byte(content), &built))
	return built.Experimental.ClashAPI.ExternalController, built.Experimental.ClashAPI.Secret, string(output)
}

// The control API listened on every address with no secret, though the settings gave one, so anyone
// on the network could control the core; the printed link had an empty secret.
func TestStandaloneControlAPIHasItsSecret(t *testing.T) {
	hopts := config.DefaultHiddifyOptions()
	hopts.AllowConnectionFromLAN = true
	hopts.ClashApiSecret = "a&b c"
	controller, secret, printed := builtStandalone(t, hopts)
	require.Equal(t, "0.0.0.0:16756", controller)
	require.Equal(t, "a&b c", secret)
	require.Contains(t, printed, "/ui/?secret=a%26b+c in your browser")

	// none in the settings, nor the clash API itself (a settings file that does not name it): one is
	// made, the same at each refresh, or every refresh would restart the core
	hopts = config.DefaultHiddifyOptions()
	hopts.EnableClashApi = false
	_, made, printed := builtStandalone(t, hopts)
	require.NotEmpty(t, made)
	require.Contains(t, printed, "?secret="+made+" in")
	_, again, _ := builtStandalone(t, hopts)
	require.Equal(t, made, again)
}

// An updated subscription that did not start left the core stopped, for good: the next refreshes gave
// the same config, which was not tried again.
func TestStandaloneGoesBackWhenTheUpdateDoesNotStart(t *testing.T) {
	previous := startStandalone
	t.Cleanup(func() { startStandalone = previous })
	var started []string
	fails := map[string]error{}
	startStandalone = func(_ context.Context, it ConfigResult) (*CoreInfoResponse, error) {
		started = append(started, it.Config)
		return nil, fails[it.Config]
	}
	run := func() (string, bool, error) {
		started = nil
		current, down, err := switchStandalone(context.Background(), ConfigResult{Config: "old"}, ConfigResult{Config: "new"})
		return current.Config, down, err
	}

	current, down, err := run()
	require.NoError(t, err)
	require.False(t, down)
	require.Equal(t, "new", current)
	require.Equal(t, []string{"new"}, started)

	fails["new"] = errors.New("does not start")
	current, down, err = run()
	require.NoError(t, err)
	require.False(t, down)
	require.Equal(t, "old", current, "the next refresh tries the new one again")
	require.Equal(t, []string{"new", "old"}, started)

	fails["old"] = errors.New("does not start either")
	current, down, err = run()
	require.NoError(t, err)
	require.True(t, down)
	require.Equal(t, "old", current)

	// a stop asked for meanwhile: nothing starts after it
	fails["new"] = errStopped
	_, _, err = run()
	require.ErrorIs(t, err, errStopped)
	require.Equal(t, []string{"new"}, started)
}
