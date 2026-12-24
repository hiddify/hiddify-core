package hcore

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/stretchr/testify/require"
)

func TestUploadBodySendsTheSizeFromOneBlock(t *testing.T) {
	block := uploadBlock()
	for _, size := range []int64{0, 1, int64(len(block)) - 1, int64(len(block)), 3*int64(len(block)) + 17} {
		sent, err := io.ReadAll(&uploadBody{left: size})
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(sent)) != size {
			t.Fatalf("size %d: sent %d", size, len(sent))
		}
		for at := 0; at < len(sent); at += len(block) {
			end := min(at+len(block), len(sent))
			if !bytes.Equal(sent[at:end], block[:end-at]) {
				t.Fatalf("size %d: bytes at %d are not the block's", size, at)
			}
		}
	}
}

func TestSpeedTestsOfAProxyTakeTurns(t *testing.T) {
	var running, most atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release := lockProxyTest("a")
			now := running.Add(1)
			for {
				seen := most.Load()
				if now <= seen || most.CompareAndSwap(seen, now) {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
			running.Add(-1)
			release()
		}()
	}
	wg.Wait()
	if most.Load() != 1 {
		t.Fatalf("%d tests of one proxy ran at once", most.Load())
	}
	// another proxy's test does not wait for this one's
	release := lockProxyTest("a")
	done := make(chan struct{})
	go func() {
		lockProxyTest("b")()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a test of b waited for a test of a")
	}
	release()
}

func TestSpeedResultsOutliveTheRunUntilCleared(t *testing.T) {
	saved := sWorkingPath
	sWorkingPath = t.TempDir()
	reset := func() {
		speedTests.Lock()
		speedTests.results, speedTests.loaded = [2]speedResults{}, false
		speedTests.Unlock()
	}
	reset()
	t.Cleanup(func() {
		sWorkingPath = saved
		reset()
	})

	speedTests.Lock()
	setSpeedLocked(upload, "a", 1000)
	setSpeedLocked(download, "a", -1)
	speedTests.Unlock()
	if speed, _, _, cached := speedInfo(upload, "a"); speed != 1000 || cached {
		t.Fatalf("this run's speed = %d, cached %v", speed, cached)
	}

	// the core stops: the speeds stay, as from an earlier run
	cacheSpeedTests()
	if speed, _, _, cached := speedInfo(upload, "a"); speed != 1000 || !cached {
		t.Fatalf("after the stop: %d, cached %v", speed, cached)
	}

	// the app starts again: they are read back, as from an earlier run
	reset()
	if speed, _, _, cached := speedInfo(download, "a"); speed != -1 || !cached {
		t.Fatalf("after a restart: %d, cached %v", speed, cached)
	}

	// a new test makes it this run's again
	speedTests.Lock()
	setSpeedLocked(upload, "a", 2000)
	speedTests.Unlock()
	if speed, _, _, cached := speedInfo(upload, "a"); speed != 2000 || cached {
		t.Fatalf("after a new test: %d, cached %v", speed, cached)
	}

	clearSpeedTests()
	if speed, _, _, _ := speedInfo(upload, "a"); speed != 0 {
		t.Fatalf("after clearing: %d", speed)
	}
	reset()
	if speed, _, _, _ := speedInfo(download, "a"); speed != 0 {
		t.Fatalf("a cleared speed came back after a restart: %d", speed)
	}
}

type speedGroup struct {
	fakeProxy
	members []string
}

func (g *speedGroup) All() []string                     { return g.members }
func (g *speedGroup) Selected(string) adapter.Outbound  { return nil }
func (g *speedGroup) AttachConnection(io.Closer) func() { return func() {} }

type fakeSelector struct{ speedGroup }

func (s *fakeSelector) SelectOutbound(string) bool { return true }

// A speed test of lowest or balance measures the proxy the group stands for, which its row shows,
// not every member again; a test of the selector is the test of the list, of its proxies in use.
func TestSpeedTestOfAGroupMeasuresWhatItShows(t *testing.T) {
	p1 := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "p1", nil, nil)}
	p2 := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "p2", nil, nil)}
	p3 := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "p3", nil, nil)}
	lowest := &speedGroup{fakeProxy: fakeProxy{outbound.NewAdapter(C.TypeBalancer, "lowest", nil, nil)}, members: []string{"p1", "p2", "p3"}}
	selector := &fakeSelector{speedGroup{fakeProxy: fakeProxy{outbound.NewAdapter(C.TypeSelector, "select", nil, nil)}, members: []string{"lowest", "p1", "p2", "p3"}}}
	all := map[string]adapter.Outbound{"p1": p1, "p2": p2, "p3": p3, "lowest": lowest, "select": selector}
	lookup := func(tag string) (adapter.Outbound, bool) { out, ok := all[tag]; return out, ok }
	rests := func(tag string) bool { return tag == "p3" }
	member := func(group string) string {
		if group == "lowest" {
			return "p2"
		}
		return group
	}
	tags := func(outs []adapter.Outbound) (tags []string) {
		for _, out := range outs {
			tags = append(tags, out.Tag())
		}
		return tags
	}
	require.Equal(t, []string{"p2"}, tags(speedTestTargets(lowest, lookup, rests, member)))
	require.Equal(t, []string{"p1", "p2"}, tags(speedTestTargets(selector, lookup, rests, member)))
	require.Equal(t, []string{"p1"}, tags(speedTestTargets(p1, lookup, rests, member)))
	// a group that stands for nothing yet: its proxies in use
	require.Equal(t, []string{"p1", "p2"}, tags(speedTestTargets(lowest, lookup, rests, func(group string) string { return group })))
}

// Two profiles name their configs alike: a speed measured on one profile's "name § 1" is not the
// speed of the other profile's "name § 1", another server, before or after a restart; the same
// server in both profiles is one proxy, and shares it. Speeds kept by tag alone, by an earlier
// version, may be of either, and are not read.
func TestSpeedResultsAreOfTheProxyNotItsName(t *testing.T) {
	saved := sWorkingPath
	sWorkingPath = t.TempDir()
	reset := func() {
		speedTests.Lock()
		speedTests.results, speedTests.loaded = [2]speedResults{}, false
		speedTests.Unlock()
	}
	reset()
	t.Cleanup(func() {
		sWorkingPath = saved
		runningProxyIdentities.Store(nil)
		reset()
	})
	profile := func(server string) *option.Options {
		return &option.Options{Outbounds: []option.Outbound{{Type: C.TypeVLESS, Tag: "name § 1", Options: &option.VLESSOutboundOptions{
			ServerOptions: option.ServerOptions{Server: server, ServerPort: 443},
		}}}}
	}
	speedOf := func() (int64, bool) {
		speed, _, _, cached := speedInfo(download, speedKey("name § 1"))
		return speed, cached
	}

	rememberProxyIdentities(profile("a.example"))
	keyOfA := speedKey("name § 1")
	speedTests.Lock()
	setSpeedLocked(download, keyOfA, 1000)
	speedTests.Unlock()

	// the other profile: its proxy of the same name was never tested
	rememberProxyIdentities(profile("b.example"))
	require.NotEqual(t, keyOfA, speedKey("name § 1"))
	speed, _ := speedOf()
	require.Zero(t, speed, "the speed of a.example shown on b.example")

	// back to the first profile, and after a restart: its own speed, from an earlier run
	rememberProxyIdentities(profile("a.example"))
	speed, cached := speedOf()
	require.Equal(t, int64(1000), speed)
	require.False(t, cached)
	cacheSpeedTests()
	reset()
	speed, cached = speedOf()
	require.Equal(t, int64(1000), speed)
	require.True(t, cached)

	// a third profile with the same server: the same proxy
	rememberProxyIdentities(profile("a.example"))
	require.Equal(t, keyOfA, speedKey("name § 1"))

	// the file of an earlier version, by tag alone
	require.NoError(t, os.WriteFile(speedTestsFile(), []byte(`{"download":{"name § 1":2000}}`), 0o644))
	reset()
	rememberProxyIdentities(profile("b.example"))
	speed, _ = speedOf()
	require.Zero(t, speed, "a speed kept by tag alone was read")
	speed, _, _, _ = speedInfo(download, "name § 1")
	require.Zero(t, speed, "a speed kept by tag alone was read")
	require.FileExists(t, filepath.Join(sWorkingPath, "data", "speed_tests.json"))
}

// Only testsAtOnce tests are testing at once; the others are queued until their turn, so
// the app can tell the one measured now from the ones waiting (hiddify-app #2544).
func TestSpeedTestsAreQueuedUntilTheyRun(t *testing.T) {
	saved := sWorkingPath
	sWorkingPath = ""
	reset := func() {
		speedTests.Lock()
		speedTests.results, speedTests.loaded = [2]speedResults{}, true
		speedTests.Unlock()
	}
	reset()
	t.Cleanup(func() {
		sWorkingPath = saved
		reset()
	})

	keys := []string{"q1", "q2", "q3", "q4", "q5"}
	var queued []queuedSpeedTest
	speedTests.Lock()
	for _, key := range keys {
		queueTestLocked(upload, key)
		queued = append(queued, queuedSpeedTest{key: key})
	}
	speedTests.Unlock()
	count := func() (testing, waiting int) {
		for _, key := range keys {
			_, isTesting, isQueued, _ := speedInfo(upload, key)
			if isTesting && isQueued {
				t.Fatalf("%s is both testing and queued", key)
			}
			if isTesting {
				testing++
			}
			if isQueued {
				waiting++
			}
		}
		return
	}
	if testing, waiting := count(); testing != 0 || waiting != len(keys) {
		t.Fatalf("before the run: testing %d, queued %d", testing, waiting)
	}

	running := make(chan struct{}, len(keys))
	finish := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runSpeedTests(context.Background(), upload, 1, queued, func(ctx context.Context, _ adapter.Outbound) (int64, error) {
			running <- struct{}{}
			<-finish
			return 1000, nil
		})
		close(done)
	}()
	for range testsAtOnce {
		<-running
	}
	if testing, waiting := count(); testing != testsAtOnce || waiting != len(keys)-testsAtOnce {
		t.Fatalf("while %d run: testing %d, queued %d", testsAtOnce, testing, waiting)
	}
	close(finish)
	<-done
	if testing, waiting := count(); testing != 0 || waiting != 0 {
		t.Fatalf("after the run: testing %d, queued %d", testing, waiting)
	}
	for _, key := range keys {
		if speed, _, _, _ := speedInfo(upload, key); speed != 1000 {
			t.Fatalf("%s: speed %d", key, speed)
		}
	}
}

// The core stops while tests wait: none of them stays queued, and none starts.
func TestSpeedTestsQueuedWhenTheCoreStopsEnd(t *testing.T) {
	saved := sWorkingPath
	sWorkingPath = ""
	reset := func() {
		speedTests.Lock()
		speedTests.results, speedTests.loaded = [2]speedResults{}, true
		speedTests.Unlock()
	}
	reset()
	t.Cleanup(func() {
		sWorkingPath = saved
		reset()
	})

	keys := []string{"s1", "s2", "s3", "s4", "s5"}
	var queued []queuedSpeedTest
	speedTests.Lock()
	for _, key := range keys {
		queueTestLocked(download, key)
		queued = append(queued, queuedSpeedTest{key: key})
	}
	speedTests.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	var started atomic.Int32
	running := make(chan struct{}, len(keys))
	done := make(chan struct{})
	go func() {
		runSpeedTests(ctx, download, 1, queued, func(ctx context.Context, _ adapter.Outbound) (int64, error) {
			started.Add(1)
			running <- struct{}{}
			<-ctx.Done()
			return 0, ctx.Err()
		})
		close(done)
	}()
	for range testsAtOnce {
		<-running
	}
	cancel()
	<-done
	if n := started.Load(); n != testsAtOnce {
		t.Fatalf("%d tests started after the stop", n-testsAtOnce)
	}
	for _, key := range keys {
		if speed, testing, isQueued, _ := speedInfo(download, key); testing || isQueued || speed != 0 {
			t.Fatalf("%s: speed %d, testing %v, queued %v", key, speed, testing, isQueued)
		}
	}
}

// serverProxy reaches one test server, whatever it is asked for.
type serverProxy struct {
	fakeProxy
	address string
	dials   atomic.Int32
}

func (p *serverProxy) DialContext(ctx context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	p.dials.Add(1)
	return (&net.Dialer{}).DialContext(ctx, "tcp", p.address)
}

func speedServer(t *testing.T, transfer func(moved func())) *httptest.Server {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		switch {
		case r.Method == http.MethodPost:
			transfer(func() { _, _ = io.Copy(io.Discard, r.Body) })
		case size > 0:
			transfer(func() { _, _ = w.Write(make([]byte, size)) })
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func serverClient(t *testing.T, server *httptest.Server) (*http.Client, *serverProxy) {
	proxy := &serverProxy{fakeProxy: fakeProxy{outbound.NewAdapter(C.TypeVLESS, "p", nil, nil)}, address: server.Listener.Addr().String()}
	client := speedTestClient(proxy)
	tlsConfig := client.Transport.(*http.Transport).TLSClientConfig
	tlsConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	tlsConfig.ServerName = "example.com"
	t.Cleanup(client.CloseIdleConnections)
	return client, proxy
}

// testsAtOnce run at once when the request asks for one at a time.
const testsAtOnce = 1 + speedTestConnecting

func takeSpeedTurn(t *testing.T) {
	_, err := speedTestTurn.take(context.Background(), 1)
	require.NoError(t, err)
}

// The tests of a list share the device's link: no more move their bytes at once than asked for,
// downloads and uploads alike, though more run together (hiddify-app #3056).
func TestSpeedTestsMoveTheirBytesAsManyAsAskedFor(t *testing.T) {
	for _, parallel := range []int{1, 3} {
		t.Run(fmt.Sprint(parallel), func(t *testing.T) { testSpeedTestsAtOnce(t, parallel) })
	}
}

func testSpeedTestsAtOnce(t *testing.T, parallel int) {
	var moving, most atomic.Int32
	server := speedServer(t, func(move func()) {
		now := moving.Add(1)
		for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
		}
		time.Sleep(50 * time.Millisecond)
		moving.Add(-1)
		move()
	})
	var clients []*http.Client
	var queued []queuedSpeedTest
	index := make(map[adapter.Outbound]int)
	for i := range 6 {
		client, proxy := serverClient(t, server)
		clients = append(clients, client)
		index[proxy] = i
		queued = append(queued, queuedSpeedTest{out: proxy, key: fmt.Sprint("turn", i)})
	}
	var failed atomic.Int32
	measure := func(ctx context.Context, out adapter.Outbound) (int64, error) {
		i := index[out]
		speed, err := measureSpeedWith(ctx, direction(i%2), clients[i], 256<<10, parallel)
		if err != nil || speed <= 0 {
			t.Log(i, speed, err)
			failed.Add(1)
		}
		return speed, err
	}
	runSpeedTests(context.Background(), download, parallel, queued, measure)
	require.Zero(t, failed.Load())
	require.Equal(t, int32(parallel), most.Load(), "transfers at once")
	for out := range index {
		require.Equal(t, int32(1), out.(*serverProxy).dials.Load(), "the transfer uses the connection already made")
	}
}

// A proxy that does not answer holds no turn: the others are measured meanwhile. A stop ends the
// one waiting for its turn.
func TestSpeedTestTurnIsOnlyForTheTransfer(t *testing.T) {
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer silent.Close()
	server := speedServer(t, func(move func()) { move() })

	dead, deadProxy := serverClient(t, server)
	deadProxy.address = silent.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := measureSpeedWith(ctx, download, dead, 1<<10, 1)
		ended <- err
	}()
	require.Eventually(t, func() bool { return deadProxy.dials.Load() == 1 }, time.Second, time.Millisecond)
	client, _ := serverClient(t, server)
	alive, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	_, err = measureSpeedWith(alive, download, client, 256<<10, 1)
	require.NoError(t, err)
	cancel()
	require.Error(t, <-ended)

	takeSpeedTurn(t)
	defer speedTestTurn.give(1)
	waiting, stop := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer stop()
	client, _ = serverClient(t, server)
	_, err = measureSpeedWith(waiting, download, client, 1<<10, 1)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

// The server closed the connection while it waited for its turn: the test makes another, and does
// not count the proxy as failed.
func TestSpeedTestConnectsAgainAfterItsWait(t *testing.T) {
	for _, d := range []direction{download, upload} {
		server := speedServer(t, func(move func()) { move() })
		client, proxy := serverClient(t, server)
		takeSpeedTurn(t)
		ended := make(chan error, 1)
		go func() {
			_, err := measureSpeedWith(context.Background(), d, client, 256<<10, 1)
			ended <- err
		}()
		time.Sleep(200 * time.Millisecond)
		server.CloseClientConnections()
		speedTestTurn.give(1)
		require.NoError(t, <-ended, d.String())
		require.Equal(t, int32(2), proxy.dials.Load(), d.String())
	}
}

// A test that wants to be alone waits for the ones running, and none starts beside it; one that
// gives up holds up nobody.
func TestSpeedTestTurnsRespectTheSmallestLimit(t *testing.T) {
	var turns speedTestTurns
	take := func(ctx context.Context, limit int) <-chan error {
		done := make(chan error, 1)
		before := func() int { turns.Lock(); defer turns.Unlock(); return len(turns.held) + len(turns.waiting) }
		count := before()
		go func() { _, err := turns.take(ctx, limit); done <- err }()
		require.Eventually(t, func() bool { return before() == count+1 }, time.Second, time.Millisecond)
		return done
	}
	waits := func(done <-chan error) {
		t.Helper()
		select {
		case <-done:
			t.Fatal("it did not wait")
		case <-time.After(20 * time.Millisecond):
		}
	}
	require.NoError(t, <-take(context.Background(), 3))
	require.NoError(t, <-take(context.Background(), 3))
	alone := take(context.Background(), 1)
	third := take(context.Background(), 3)
	waits(alone)
	waits(third)
	turns.give(3)
	waits(alone)
	turns.give(3)
	require.NoError(t, <-alone)
	waits(third)
	turns.give(1)
	require.NoError(t, <-third)

	ctx, cancel := context.WithCancel(context.Background())
	gone := take(ctx, 1)
	behind := take(context.Background(), 3)
	waits(behind)
	cancel()
	require.ErrorIs(t, <-gone, context.Canceled)
	require.NoError(t, <-behind)
	turns.give(3)
	turns.give(3)
	require.Empty(t, turns.held)
	require.Empty(t, turns.waiting)
}
