package hcore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
)

// Speed test: how fast a proxy uploads and downloads, through Cloudflare's speed test. An upload
// sends a few megabytes, which the server answers once it has them all; a download receives them.
// The results are kept by proxy (speedKey: its tag and what it connects to) and go out with the
// outbounds info (upload_speed, download_speed). They outlive the run, in speedTestsFile: the next run may be on another network, so they go out
// marked as from an earlier run (upload_speed_cached, download_speed_cached) until tested again,
// or until ClearSpeedTests forgets them.

type direction int

const (
	upload direction = iota
	download
)

func (d direction) String() string {
	if d == download {
		return "download"
	}
	return "upload"
}

const (
	speedTestHost    = "speed.cloudflare.com"
	speedTestDefault = 1 << 20
	speedTestMax     = 50 << 20
	// speedTestMaxParallel proxies at most move their bytes at once (SpeedTestRequest.parallel)
	speedTestMaxParallel = 10
	// speedTestConnecting more connect meanwhile, or wait for their turn
	speedTestConnecting = 2
	// a proxy may take speedTestTimeout to connect, and as long again to move the bytes, with a
	// second more for each speedTestSlowest of them
	speedTestTimeout = 30 * time.Second
	speedTestSlowest = 256 << 10
	// a connection that waited longer for its turn is made again: a server or a proxy may have
	// dropped it meanwhile
	speedTestIdle = 10 * time.Second
)

// speedTestSlots are held by the tests that run at once, of every batch together, downloads and
// uploads: those that move their bytes, and speedTestConnecting more.
var speedTestSlots speedTestTurns

// speedTestTurn is held by the tests that move their bytes now, of every batch and direction: one,
// unless the request asks for more. Two at once share this device's link, and each measures only
// its part of it, so the test of the whole list showed less than a test of one proxy (hiddify-app
// #3056).
var speedTestTurn speedTestTurns

// proxyTests keeps the tests of one proxy to one at a time: its download and upload at once would
// share its link, and each measure less than it can.
var proxyTests sync.Map // speedKey → *sync.Mutex

// lockProxyTest waits for key's turn, and returns its release.
func lockProxyTest(key string) func() {
	lock, _ := proxyTests.LoadOrStore(key, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

// uploadBlock is what an upload test sends, again and again: random, so nothing on the way can
// make it smaller, and one block for every test, so 50 MB tests do not take 50 MB of memory each.
var uploadBlock = sync.OnceValue(func() []byte {
	block := make([]byte, 64<<10)
	_, _ = rand.Read(block)
	return block
})

// uploadBody reads size bytes of uploadBlock, over and over.
type uploadBody struct {
	left int64
	at   int
}

func (b *uploadBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, io.EOF
	}
	block := uploadBlock()
	n := copy(p[:min(int64(len(p)), b.left)], block[b.at:])
	b.at = (b.at + n) % len(block)
	b.left -= int64(n)
	return n, nil
}

// runningProxyIdentities are what each proxy of the config the engine runs connects to, by tag
// (proxyIdentity).
var runningProxyIdentities atomic.Pointer[map[string]string]

// rememberProxyIdentities keeps the identities of the config the engine runs now: after a start,
// or a hot reload, that applied it.
func rememberProxyIdentities(options *option.Options) {
	identities := make(map[string]string)
	if options != nil {
		for _, out := range options.Outbounds {
			identities[out.Tag] = proxyIdentity(out.Type, out.Options)
		}
		for _, end := range options.Endpoints {
			identities[end.Tag] = proxyIdentity(end.Type, end.Options)
		}
	}
	runningProxyIdentities.Store(&identities)
}

// proxyIdentity is a short hash of a proxy's type and options: its server, port, transport and
// the rest. Two profiles name their configs alike ("name § 1"), and a tag alone gave the speed of
// one profile's server to the other's of the same name; the same proxy in two profiles is one
// proxy, and shares its speed. The options are deterministic (hot reload compares the configs),
// so a proxy keeps its identity across runs.
func proxyIdentity(typ string, options any) string {
	content, err := json.Marshal(options)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(append([]byte(typ+"\n"), content...))
	return hex.EncodeToString(sum[:8])
}

// speedKey is what tag's speeds are kept by: the tag and the identity of the proxy it names in the
// config the engine runs, or the tag alone when that config has no such proxy.
func speedKey(tag string) string {
	if identities := runningProxyIdentities.Load(); identities != nil {
		if identity := (*identities)[tag]; identity != "" {
			return tag + "|" + identity
		}
	}
	return tag
}

type speedResults struct {
	speed   map[string]int64 // speedKey → bytes a second; -1 failed
	testing map[string]bool // measured now
	queued  map[string]bool // waiting for a free slot or for its proxy's other test (hiddify-app #2544)
	cached  map[string]bool // the speed is from an earlier run
}

var speedTests struct {
	sync.Mutex
	results   [2]speedResults // by direction
	listeners map[chan struct{}]struct{}
	loaded    bool // the results of earlier runs were read
}

// speedInfo is what the outbounds info tells of the test in direction d of the proxy kept by key.
func speedInfo(d direction, key string) (speed int64, testing bool, queued bool, cached bool) {
	speedTests.Lock()
	defer speedTests.Unlock()
	loadSpeedTestsLocked()
	results := speedTests.results[d]
	return results.speed[key], results.testing[key], results.queued[key], results.cached[key]
}

// savedSpeedTestsVersion is the version of speedTestsFile's content. 0 kept the speeds by tag
// alone; they are not read, as they may be of another profile's proxy of the same name.
const savedSpeedTestsVersion = 1

// savedSpeedTests is speedTestsFile's content: the last speed of each proxy, by direction.
type savedSpeedTests struct {
	Version  int              `json:"version,omitempty"`
	Upload   map[string]int64 `json:"upload,omitempty"`
	Download map[string]int64 `json:"download,omitempty"`
}

// speedTestsFile keeps the speed test results across runs and restarts; "" until set up.
func speedTestsFile() string {
	if sWorkingPath == "" {
		return ""
	}
	return filepath.Join(sWorkingPath, "data", "speed_tests.json")
}

// loadSpeedTestsLocked reads the results of earlier runs, once, as cached; speedTests must be
// locked.
func loadSpeedTestsLocked() {
	path := speedTestsFile()
	if speedTests.loaded || path == "" {
		return
	}
	speedTests.loaded = true
	content, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved savedSpeedTests
	if json.Unmarshal(content, &saved) != nil || saved.Version != savedSpeedTestsVersion {
		return
	}
	for d, speeds := range map[direction]map[string]int64{upload: saved.Upload, download: saved.Download} {
		results := resultsLocked(d)
		for key, speed := range speeds {
			if _, known := results.speed[key]; !known {
				results.speed[key], results.cached[key] = speed, true
			}
		}
	}
}

// saveSpeedTestsLocked writes every speed to speedTestsFile; speedTests must be locked.
func saveSpeedTestsLocked() {
	path := speedTestsFile()
	if path == "" {
		return
	}
	content, err := json.Marshal(savedSpeedTests{
		Version:  savedSpeedTestsVersion,
		Upload:   speedTests.results[upload].speed,
		Download: speedTests.results[download].speed,
	})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(path, content, 0o644)
	}
	if err != nil {
		Log(LogLevel_DEBUG, LogType_CORE, "saving the speed tests: ", err.Error())
	}
}

// resultsLocked is direction d's results, made ready; speedTests must be locked.
func resultsLocked(d direction) *speedResults {
	results := &speedTests.results[d]
	if results.speed == nil {
		results.speed, results.testing, results.queued, results.cached = make(map[string]int64), make(map[string]bool), make(map[string]bool), make(map[string]bool)
	}
	return results
}

// notifyLocked tells the listeners a speed test changed; speedTests must be locked.
func notifyLocked() {
	for ch := range speedTests.listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// subscribeSpeedTests is told of each change of a speed test, until unsubscribed.
func subscribeSpeedTests() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	speedTests.Lock()
	if speedTests.listeners == nil {
		speedTests.listeners = make(map[chan struct{}]struct{})
	}
	speedTests.listeners[ch] = struct{}{}
	speedTests.Unlock()
	return ch, func() {
		speedTests.Lock()
		delete(speedTests.listeners, ch)
		speedTests.Unlock()
	}
}

// pendingLocked tells whether a test in direction d of the proxy kept by key is queued or
// running; speedTests must be locked.
func pendingLocked(d direction, key string) bool {
	results := speedTests.results[d]
	return results.testing[key] || results.queued[key]
}

// queueTestLocked records the test in direction d of the proxy kept by key as waiting for its
// turn, and tells the listeners; speedTests must be locked.
func queueTestLocked(d direction, key string) {
	loadSpeedTestsLocked()
	resultsLocked(d).queued[key] = true
	notifyLocked()
}

// startTestLocked records the queued test in direction d of the proxy kept by key as measured
// now, and tells the listeners; speedTests must be locked.
func startTestLocked(d direction, key string) {
	results := resultsLocked(d)
	delete(results.queued, key)
	results.testing[key] = true
	notifyLocked()
}

// setSpeedLocked ends the test in direction d of the proxy kept by key with speed, keeps it, and
// tells the listeners; speedTests must be locked.
func setSpeedLocked(d direction, key string, speed int64) {
	loadSpeedTestsLocked()
	results := resultsLocked(d)
	delete(results.testing, key)
	delete(results.queued, key)
	delete(results.cached, key)
	results.speed[key] = speed
	saveSpeedTestsLocked()
	notifyLocked()
}

// dropTestLocked ends the test in direction d of the proxy kept by key with no result, queued or
// running, as one the core stopped; the speed it had stays. speedTests must be locked.
func dropTestLocked(d direction, key string) {
	results := resultsLocked(d)
	delete(results.testing, key)
	delete(results.queued, key)
	notifyLocked()
}

// cacheSpeedTests marks every speed as from an earlier run, as the core stops: the next run may be
// on another network.
func cacheSpeedTests() {
	speedTests.Lock()
	defer speedTests.Unlock()
	for d := range speedTests.results {
		results := resultsLocked(direction(d))
		for tag := range results.speed {
			results.cached[tag] = true
		}
		clear(results.testing)
		clear(results.queued)
	}
	notifyLocked()
}

// clearSpeedTests forgets every speed, of this run and the earlier ones.
func clearSpeedTests() {
	speedTests.Lock()
	defer speedTests.Unlock()
	speedTests.results = [2]speedResults{}
	// nothing left to read: the file goes with them
	speedTests.loaded = true
	if path := speedTestsFile(); path != "" {
		_ = os.Remove(path)
	}
	notifyLocked()
}

func (s *CoreService) ClearSpeedTests(ctx context.Context, empty *hcommon.Empty) (*hcommon.Response, error) {
	clearSpeedTests()
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}

func (s *CoreService) UploadTest(ctx context.Context, in *SpeedTestRequest) (*hcommon.Response, error) {
	return static.SpeedTest(upload, in)
}

func (s *CoreService) DownloadTest(ctx context.Context, in *SpeedTestRequest) (*hcommon.Response, error) {
	return static.SpeedTest(download, in)
}

// SpeedTest starts the test in direction d of a proxy, or of each proxy of a group, and returns at
// once; one already testing is not tested twice.
func (h *HiddifyInstance) SpeedTest(d direction, in *SpeedTestRequest) (*hcommon.Response, error) {
	box, ctx := h.running()
	if box == nil || ctx == nil {
		err := E.New("the core is not running")
		return &hcommon.Response{Code: hcommon.ResponseCode_FAILED, Message: err.Error()}, err
	}
	tag := in.Tag
	if tag == "" {
		tag = h.activeSpeedTestTag()
	}
	outbound, loaded := box.Outbound().Outbound(tag)
	if !loaded {
		err := E.New("outbound not found: ", tag)
		return &hcommon.Response{Code: hcommon.ResponseCode_FAILED, Message: err.Error()}, err
	}
	size := in.Size
	if size <= 0 {
		size = speedTestDefault
	}
	size = min(size, speedTestMax)
	parallel := min(max(int(in.Parallel), 1), speedTestMaxParallel)

	targets := speedTestTargets(outbound, box.Outbound().Outbound, proxyRests, func(group string) string {
		return resolveActiveOutbound(box, group, h.UrlTestHistory())
	})
	// the key is taken now: a hot reload to another profile while the test runs must not give
	// its result to that profile's proxy of the same tag
	speedTests.Lock()
	var queued []queuedSpeedTest
	for _, out := range targets {
		key := speedKey(out.Tag())
		if !pendingLocked(d, key) {
			queueTestLocked(d, key)
			queued = append(queued, queuedSpeedTest{out, key})
		}
	}
	speedTests.Unlock()

	go runSpeedTests(ctx, d, parallel, queued, func(ctx context.Context, out adapter.Outbound) (int64, error) {
		return measureSpeed(ctx, d, out, size, parallel)
	})
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}

// queuedSpeedTest is a proxy SpeedTest queued, by the key taken when it was asked for.
type queuedSpeedTest struct {
	out adapter.Outbound
	key string
}

// runSpeedTests measures the queued tests in direction d, parallel of them at once and
// speedTestConnecting more that connect, and returns once all ended. A test stays queued until it
// has a slot and its proxy's turn; only then is it testing. When ctx ends, the tests still waiting
// end with no result.
func runSpeedTests(ctx context.Context, d direction, parallel int, queued []queuedSpeedTest, measure func(context.Context, adapter.Outbound) (int64, error)) {
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := parallel + speedTestConnecting
	for i, test := range queued {
		if _, err := speedTestSlots.take(ctx, slots); err != nil {
			// the core stopped: the tests still waiting will not run
			speedTests.Lock()
			for _, left := range queued[i:] {
				dropTestLocked(d, left.key)
			}
			speedTests.Unlock()
			return
		}
		wg.Add(1)
		go func(out adapter.Outbound, key string) {
			defer func() { speedTestSlots.give(slots); wg.Done() }()
			release := lockProxyTest(key)
			defer release()
			speedTests.Lock()
			if ctx.Err() != nil {
				dropTestLocked(d, key)
				speedTests.Unlock()
				return
			}
			startTestLocked(d, key)
			speedTests.Unlock()
			speed, err := measure(ctx, out)
			// the core stopped under it: no result, rather than a failure of the proxy
			if err != nil && ctx.Err() != nil {
				speedTests.Lock()
				dropTestLocked(d, key)
				speedTests.Unlock()
				return
			}
			if err != nil {
				Log(LogLevel_DEBUG, LogType_CORE, d.String(), " test of ", key, ": ", err.Error())
				speed = -1
			}
			speedTests.Lock()
			setSpeedLocked(d, key, speed)
			speedTests.Unlock()
		}(test.out, test.key)
	}
}

// speedTestTargets are the proxies a speed test of outbound measures. A proxy is itself. A
// selector (the list's "select") is its proxies in use: the test of the whole list; one keep top
// left at rest is tested by its own tag. A group that chooses by itself (lowest, balance) is the
// proxy it stands for, whose speeds its row shows (speedTestTagOf): testing all its members
// measured every proxy of the list again, already tested on its own row, and once more for the
// other group. member is the proxy a group stands for, the group's own tag when none.
func speedTestTargets(outbound adapter.Outbound, lookup func(tag string) (adapter.Outbound, bool), rests func(tag string) bool, member func(group string) string) []adapter.Outbound {
	group, isGroup := outbound.(adapter.OutboundGroup)
	if !isGroup {
		return []adapter.Outbound{outbound}
	}
	if _, selects := group.(interface{ SelectOutbound(tag string) bool }); !selects {
		if tag := member(group.Tag()); tag != group.Tag() {
			if out, ok := lookup(tag); ok {
				if _, isGroup := out.(adapter.OutboundGroup); !isGroup {
					return []adapter.Outbound{out}
				}
			}
		}
	}
	var targets []adapter.Outbound
	for _, tag := range group.All() {
		out, ok := lookup(tag)
		if !ok || !isProxyTag(tag) || rests(tag) {
			continue
		}
		if _, isGroup := out.(adapter.OutboundGroup); !isGroup {
			targets = append(targets, out)
		}
	}
	return targets
}

// activeSpeedTestTag is the proxy the user's selection uses now, down through its groups.
func (h *HiddifyInstance) activeSpeedTestTag() string {
	return resolveActiveOutbound(h.Box(), config.OutboundSelectTag, h.UrlTestHistory())
}

// speedTestTagOf is whose speeds the outbound shows: its own, or a group's, the proxy the group
// uses now.
func (h *HiddifyInstance) speedTestTagOf(outbound adapter.Outbound) string {
	if _, isGroup := outbound.(adapter.OutboundGroup); isGroup {
		if box := h.Box(); box != nil {
			return resolveActiveOutbound(box, outbound.Tag(), h.UrlTestHistory())
		}
	}
	return outbound.Tag()
}

// A download is timed past its start: a new connection (each test's own, and the proxy's under
// it) begins slow and speeds up over some round trips. With a few megabytes over a distant proxy
// that start was much of the time, and it differed from one run to the next. The clock starts
// once speedWarmupShare of the bytes came, or speedWarmupTime passed since the first byte,
// whichever is first; only the rest is measured.
const (
	speedWarmupShare = 4 // a quarter
	speedWarmupTime  = time.Second
)

// downloadRate reads body to its end and returns its bytes a second past the start. first is when
// its first byte came. When too little came after the start (an answer shorter than asked), the
// whole answer is measured, from first.
func downloadRate(body io.Reader, size int64, first time.Time, now func() time.Time) (int64, error) {
	if first.IsZero() {
		return 0, E.New("no timing")
	}
	buffer := make([]byte, 32<<10)
	warmup := size / speedWarmupShare
	var moved, warm int64
	var warmed time.Time
	for {
		n, err := body.Read(buffer)
		if n > 0 {
			moved += int64(n)
			if warmed.IsZero() {
				if at := now(); moved >= warmup || at.Sub(first) >= speedWarmupTime {
					warmed, warm = at, moved
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
	}
	end := now()
	from, counted := first, moved
	if !warmed.IsZero() && end.After(warmed) && moved-warm >= moved/2 {
		from, counted = warmed, moved-warm
	}
	elapsed := end.Sub(from)
	if elapsed <= 0 || counted <= 0 {
		return 0, E.New("no timing")
	}
	return int64(float64(counted) / elapsed.Seconds()), nil
}

// speedTestClient reaches the speed test server through out, over a connection it keeps between
// requests.
func speedTestClient(out adapter.Outbound) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return out.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(speedTestHost+":443"))
			},
			TLSClientConfig:    &tls.Config{ServerName: speedTestHost},
			IdleConnTimeout:    speedTestIdle,
			DisableCompression: true,
		},
	}
}

// measureSpeed moves size bytes through out in direction d and returns bytes a second. parallel is
// how many tests may move their bytes at once, this one among them.
func measureSpeed(ctx context.Context, d direction, out adapter.Outbound, size int64, parallel int) (int64, error) {
	client := speedTestClient(out)
	defer client.CloseIdleConnections()
	return measureSpeedWith(ctx, d, client, size, parallel)
}

// measureSpeedWith connects, beside the other tests, so a proxy that does not answer holds none of
// them up; then waits for speedTestTurn and moves the bytes, with
// parallel-1 others at most. The wait counts in no timeout.
// The server may have closed the connection during the wait, and an upload is not sent again on
// another (a download is, net/http does it): after a wait the empty download, which is, goes first.
func measureSpeedWith(ctx context.Context, d direction, client *http.Client, size int64, parallel int) (int64, error) {
	if err := connectSpeedTest(ctx, client); err != nil {
		return 0, err
	}
	waited, err := speedTestTurn.take(ctx, parallel)
	if err != nil {
		return 0, err
	}
	defer speedTestTurn.give(parallel)
	if waited {
		if err := connectSpeedTest(ctx, client); err != nil {
			return 0, err
		}
	}
	return transferSpeed(ctx, d, client, size)
}

// connectSpeedTest leaves client with a connection to the speed test server, ready for the
// transfer: it asks for a download of no bytes.
func connectSpeedTest(ctx context.Context, client *http.Client) error {
	ctx, cancel := context.WithTimeout(ctx, speedTestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+speedTestHost+"/__down?bytes=0", nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("speed test answered %s", response.Status)
	}
	// read to its end, or the connection is not kept
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	return err
}

// transferSpeed moves size bytes in direction d and returns bytes a second. An upload is timed
// from the request's headers to the server's answer, which comes once it has them all; a download
// by downloadRate, past its slow start.
func transferSpeed(ctx context.Context, d direction, client *http.Client, size int64) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, speedTestTimeout+time.Duration(size/speedTestSlowest)*time.Second)
	defer cancel()
	var start, end time.Time
	trace := &httptrace.ClientTrace{
		WroteHeaders:         func() { start = time.Now() },
		GotFirstResponseByte: func() { end = time.Now() },
	}
	var request *http.Request
	var err error
	if d == upload {
		request, err = http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodPost, "https://"+speedTestHost+"/__up", &uploadBody{left: size})
		if err == nil {
			request.ContentLength = size
			request.Header.Set("Content-Type", "application/octet-stream")
		}
	} else {
		request, err = http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, fmt.Sprintf("https://%s/__down?bytes=%d", speedTestHost, size), nil)
	}
	if err != nil {
		return 0, err
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("speed test answered %s", response.Status)
	}
	if d == download {
		return downloadRate(response.Body, size, end, time.Now)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	elapsed := end.Sub(start)
	if start.IsZero() || end.IsZero() || elapsed <= 0 || size <= 0 {
		return 0, E.New("no timing")
	}
	return int64(float64(size) / elapsed.Seconds()), nil
}
