package hcore

import (
	"math"
	"runtime/debug"
	"testing"

	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/stretchr/testify/require"
)

// The app's core, set up while the VPN of the same process runs, leaves the VPN's memory limit (#3214).
func TestASecondSetupKeepsTheMemoryLimit(t *testing.T) {
	const budget = 360 << 20
	initial := debug.SetMemoryLimit(-1)
	previous := deviceMemoryLimit
	t.Cleanup(func() {
		setGoMemoryLimit(false)
		deviceMemoryLimit = previous
		libbox.ReloadSetupOptions(libbox.SetupOptions{})
		debug.SetMemoryLimit(initial)
	})
	deviceMemoryLimit = budget
	setup := func(mode SetupMode) {
		dir := t.TempDir()
		t.Chdir(dir)
		require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Listen: "127.0.0.1:0", Mode: mode}, nil))
		t.Cleanup(func() { CloseGrpcServer(mode) })
	}

	setup(SetupMode_GRPC_BACKGROUND_INSECURE)
	setGoMemoryLimit(true)
	require.EqualValues(t, budget*3/4, debug.SetMemoryLimit(-1))
	setup(SetupMode_GRPC_NORMAL_INSECURE)
	require.EqualValues(t, budget*3/4, debug.SetMemoryLimit(-1))

	setGoMemoryLimit(false)
	keepGoMemoryLimit()
	require.EqualValues(t, int64(math.MaxInt64), debug.SetMemoryLimit(-1))
}

func TestMemoryLogFrom(t *testing.T) {
	require.EqualValues(t, 40<<20, memoryLogFrom(true, 0))
	require.EqualValues(t, 360<<20, memoryLogFrom(false, 360<<20))
	require.Zero(t, memoryLogFrom(false, 0), "a desktop core has no budget and logs nothing")
}
