package hcore

import (
	"os"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// usedMarksIn makes the marks start empty, kept in a new directory, as at a first run.
func usedMarksIn(t *testing.T) (restart func()) {
	saved := sWorkingPath
	sWorkingPath = t.TempDir()
	restart = func() {
		usedMarks.Lock()
		usedMarks.lastUse, usedMarks.loaded = nil, false
		usedMarks.Unlock()
	}
	restart()
	t.Cleanup(func() {
		sWorkingPath = saved
		restart()
	})
	return restart
}

// A proxy the user picks gets the time of the pick; a group (lowest, balance, a list) never does.
func TestPickedProxyGetsItsLastUseButNotAGroup(t *testing.T) {
	usedMarksIn(t)
	p1 := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "p1", nil, nil)}
	lowest := &speedGroup{fakeProxy: fakeProxy{outbound.NewAdapter(C.TypeURLTest, "lowest", nil, nil)}, members: []string{"p1"}}

	markPickedUsed(lowest)
	require.Zero(t, lastUse(speedKey("lowest")), "a group is an automatic mode, not a server tried")
	require.Zero(t, lastUse(speedKey("p1")))

	before := time.Now().UnixMilli()
	markPickedUsed(p1)
	require.GreaterOrEqual(t, lastUse(speedKey("p1")), before)
}

// Each pick moves the time on, so the latest pick sorts first; a clock set back does not move it
// back.
func TestLastUseIsTheLatestPick(t *testing.T) {
	usedMarksIn(t)
	t0 := time.UnixMilli(1_000_000)
	markUsed("a", t0)
	markUsed("b", t0.Add(time.Second))
	require.Greater(t, lastUse("b"), lastUse("a"))

	markUsed("a", t0.Add(2*time.Second))
	require.Equal(t, t0.Add(2*time.Second).UnixMilli(), lastUse("a"))
	require.Greater(t, lastUse("a"), lastUse("b"), "picked again, it is the latest")

	markUsed("a", t0)
	require.Equal(t, t0.Add(2*time.Second).UnixMilli(), lastUse("a"), "an earlier time does not replace a later one")
}

// The marks outlive the run, until cleared; then they do not come back at the next start.
func TestUsedMarksOutliveTheRunUntilCleared(t *testing.T) {
	restart := usedMarksIn(t)
	at := time.UnixMilli(1_234_567)
	markUsed("a", at)
	restart()
	require.Equal(t, at.UnixMilli(), lastUse("a"), "a mark is kept across restarts, with its time")
	require.Zero(t, lastUse("b"))

	require.NoError(t, clearUsedMarks())
	require.Zero(t, lastUse("a"))
	restart()
	require.Zero(t, lastUse("a"), "a cleared mark came back after a restart")
}

// A file of the version that kept no time is not read: it cannot say which pick was the latest.
func TestUsedMarksWithoutTimesAreNotRead(t *testing.T) {
	restart := usedMarksIn(t)
	require.NoError(t, os.MkdirAll(sWorkingPath+"/data", 0o755))
	require.NoError(t, os.WriteFile(usedMarksFile(), []byte(`{"version":1,"used":["a"]}`), 0o644))
	restart()
	require.Zero(t, lastUse("a"))
}

// A change of the marks is told to the outbounds stream, which sends them again.
func TestUsedMarksTellTheirListeners(t *testing.T) {
	usedMarksIn(t)
	ch, unsubscribe := subscribeUsedMarks()
	defer unsubscribe()
	at := time.UnixMilli(1_000_000)
	markUsed("a", at)
	select {
	case <-ch:
	default:
		t.Fatal("marking did not tell the listeners")
	}
	markUsed("a", at)
	select {
	case <-ch:
		t.Fatal("a pick at the same time changed nothing, yet the listeners were told")
	default:
	}
	markUsed("a", at.Add(time.Second))
	select {
	case <-ch:
	default:
		t.Fatal("a later pick did not tell the listeners")
	}
	require.NoError(t, clearUsedMarks())
	select {
	case <-ch:
	default:
		t.Fatal("clearing did not tell the listeners")
	}
}

// The proxies info says when a proxy was last picked; a group never has a time.
func TestProxyInfoSaysLastUse(t *testing.T) {
	usedMarksIn(t)
	h := &HiddifyInstance{}
	proxy := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "proxy", nil, nil)}
	require.Zero(t, h.GetProxyInfo(nil, proxy).LastUse)
	at := time.UnixMilli(1_700_000_000_000)
	markUsed(speedKey("proxy"), at)
	require.Equal(t, at.UnixMilli(), h.GetProxyInfo(nil, proxy).LastUse)

	group := &speedGroup{fakeProxy: fakeProxy{outbound.NewAdapter(C.TypeSelector, "select", nil, nil)}}
	markUsed(speedKey("select"), at)
	var _ adapter.OutboundGroup = group
	require.Zero(t, h.GetProxyInfo(nil, group).LastUse)
}

// The descriptors patched without protoc carry the new field and RPC, and the field goes over the
// wire.
func TestLastUseGoesOverTheWire(t *testing.T) {
	data, err := proto.Marshal(&OutboundInfo{Tag: "p", LastUse: 1_700_000_000_123})
	require.NoError(t, err)
	var back OutboundInfo
	require.NoError(t, proto.Unmarshal(data, &back))
	require.Equal(t, int64(1_700_000_000_123), back.LastUse)
	field := back.ProtoReflect().Descriptor().Fields().ByNumber(31)
	require.NotNil(t, field)
	require.Equal(t, "last_use", string(field.Name()))
	require.Equal(t, "int64", field.Kind().String())
	method := File_v2_hcore_hcore_service_proto.Services().ByName("Core").Methods().ByName("ClearUsedMarks")
	require.NotNil(t, method)
	require.Equal(t, "hcommon.Empty", string(method.Input().FullName()))
	require.Equal(t, "hcommon.Response", string(method.Output().FullName()))
}

// The proxies info carries what the automatic transfer check told of a proxy; a proxy that was not
// checked, and a group, which shows its member's ping, have none (hiddify-app #3157).
func TestProxyInfoSaysTransferCheck(t *testing.T) {
	usedMarksIn(t)
	h := &HiddifyInstance{}
	proxy := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "proxy", nil, nil)}
	at := time.UnixMilli(1_700_000_000_000)
	passed, failed := true, false
	his := &adapter.URLTestHistory{Delay: 120, Transfer: &passed, TransferTime: 640, TransferAt: at}
	check := h.GetProxyInfo(his, proxy).TransferCheck
	require.NotNil(t, check)
	require.True(t, check.Passed)
	require.EqualValues(t, 640, check.TimeMs)
	require.Equal(t, at.UnixMilli(), check.At)

	check = h.GetProxyInfo(&adapter.URLTestHistory{Delay: 120, Transfer: &failed, TransferAt: at}, proxy).TransferCheck
	require.NotNil(t, check)
	require.False(t, check.Passed)

	require.Nil(t, h.GetProxyInfo(&adapter.URLTestHistory{Delay: 120}, proxy).TransferCheck)
	require.Nil(t, h.GetProxyInfo(nil, proxy).TransferCheck)
	group := &speedGroup{fakeProxy: fakeProxy{outbound.NewAdapter(C.TypeSelector, "select", nil, nil)}}
	require.Nil(t, h.GetProxyInfo(his, group).TransferCheck)
}
