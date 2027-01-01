package hcore

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// The address in a person's link is the first one: not that of a network inside this device.
func TestLinksNameTheNetworkOfThePeople(t *testing.T) {
	for _, name := range []string{"eth0", "wlan0", "en0", "Wi-Fi", "Ethernet 2", "enp3s0", "bridge0", "ap1"} {
		require.Zero(t, farNetwork(name), name)
	}
	for _, name := range []string{"docker0", "br-1a2b3c", "veth12", "virbr0", "VMware Network Adapter VMnet8", "VirtualBox Host-Only Network", "vEthernet (WSL)", "rmnet_data0", "pdp_ip0"} {
		require.Equal(t, 1, farNetwork(name), name)
	}
}

// The settings have passwords and keys, and the log goes into files and reports.
func TestSetupDoesNotLogTheSettings(t *testing.T) {
	dir := t.TempDir()
	setup := func() {
		_, err := (&CoreService{}).Setup(t.Context(), &SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD})
		require.NoError(t, err)
	}
	setup()
	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: `{"log-level":"debug","lan-sharing-password":"top-secret-1"}`}, true)
	require.NoError(t, err)
	old := static.logLevel.Load()
	static.logLevel.Store(int32(LogLevel_DEBUG))
	defer static.logLevel.Store(old)
	messages := static.logObserver.Subscribe(1024)
	defer static.logObserver.Unsubscribe(messages)
	setup()
	var all []string
	for more := true; more; {
		select {
		case message := <-messages:
			all = append(all, message.Message)
		default:
			more = false
		}
	}
	require.True(t, slices.ContainsFunc(all, func(line string) bool { return len(line) > 0 }), "nothing was logged")
	for _, line := range all {
		require.NotContains(t, line, "top-secret-1")
	}
}
