package hcore

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/monitoring"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// fullList is the full list as the app reads it, with the pings of histories, or the monitoring's when nil.
func fullList(t *testing.T, histories map[string]*adapter.URLTestHistory) *OutboundGroupList {
	t.Helper()
	read := monitoring.Get(static.Context()).ReadHistory
	if histories != nil {
		read = readFrom(histories)
	}
	encoded, err := static.appendFullList(nil, read)
	require.NoError(t, err)
	sent, err := proto.Marshal(encodedList(encoded))
	require.NoError(t, err)
	list := new(OutboundGroupList)
	require.NoError(t, proto.Unmarshal(sent, list))
	require.Empty(t, list.ProtoReflect().GetUnknown(), "all of it is the message the app knows")
	return list
}

// readFrom stands for the monitoring's ReadHistory.
func readFrom(histories map[string]*adapter.URLTestHistory) func(string, *adapter.URLTestHistory) bool {
	return func(tag string, history *adapter.URLTestHistory) bool {
		known := histories[tag]
		if known != nil {
			*history = *known
		}
		return known != nil
	}
}

func startWith(t *testing.T, outbounds ...string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "data"), 0o755))
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: hotReloadSettings(t, freeTCPPort(t), "warn")}, false)
	require.NoError(t, err)
	t.Cleanup(func() { Stop() })
	_, err = StartService(static.BaseContext, &StartRequest{ConfigContent: profile(outbounds...)})
	require.NoError(t, err)
}

// The full list is written without its messages: each row has to be what GetProxyInfo tells, with nothing
// left of the row before it.
func TestFullListRowsAreTheProxiesInfos(t *testing.T) {
	startWith(t, socks("proxy-a", 1080), socks("proxy-b", 1081), socks("proxy-c", 1082))
	a, b := runningOutbound(t, "proxy-a").Tag(), runningOutbound(t, "proxy-b").Tag()
	at := time.Now()
	histories := map[string]*adapter.URLTestHistory{
		a: {Time: at, Delay: 65535, Error: "connection refused"},
		b: {Time: at, Delay: 120},
	}
	list := fullList(t, histories)
	require.Equal(t, config.OutboundSelectTag, list.Items[0].Tag)
	rows := 0
	for _, row := range list.Items[0].Items {
		if row.IsGroup {
			continue
		}
		outbound, loaded := static.Box().Outbound().Outbound(row.Tag)
		require.True(t, loaded)
		want := static.GetProxyInfo(histories[row.Tag], outbound)
		want.IsVisible, want.IsSelected = true, row.Tag == list.Items[0].Selected
		require.True(t, proto.Equal(want, row), "%v\n%v", want, row)
		rows++
	}
	require.Equal(t, 3, rows)

	// the pings the app gets are the monitoring's, as in the main list
	monitor := monitoring.Get(static.Context())
	waitForMonitorQuiet(t, a, b, runningOutbound(t, "proxy-c").Tag())
	for tag, want := range monitor.OutboundsHistory("") {
		var got adapter.URLTestHistory
		require.Equal(t, want != nil, monitor.ReadHistory(tag, &got), tag)
		if want != nil {
			require.Equal(t, *want, got, tag)
		}
	}
}

// A list of thousands is sent every second while it is tested. Each time it took more than iOS leaves the VPN,
// and iOS ended it (hiddify-app#3198).
func TestFullListOfThousandsNeedsLittleMemory(t *testing.T) {
	if raceDetector {
		t.Skip("-race allocates by itself")
	}
	const count = 2000
	var outbounds []string
	for i := range count {
		outbounds = append(outbounds, socks(fmt.Sprintf("🇺🇸 %d - US - VLESS/WS/TLS - 8443", i), 2000+i))
	}
	startWith(t, outbounds...)
	history := adapter.URLTestHistory{Time: time.Now(), Delay: 65535, Error: "dial tcp 192.0.2.1:443: i/o timeout"}
	read := func(tag string, into *adapter.URLTestHistory) bool { *into = history; return true }
	list, err := static.appendFullList(nil, read)
	require.NoError(t, err)
	require.Greater(t, len(list), count*100)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	list, err = static.appendFullList(list[:0], read)
	require.NoError(t, err)
	runtime.ReadMemStats(&after)
	took := after.TotalAlloc - before.TotalAlloc
	t.Log("the list: ", len(list)>>10, " KB, and ", took>>10, " KB to write it again")
	require.Less(t, took, uint64(count*600), "it was 1,300 bytes for each proxy, and the list besides")
}
