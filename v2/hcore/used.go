package hcore

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/adapter"
)

// Used marks: when the user last picked each proxy in a selector, so that in a long list they see
// the ones they already tried, and can sort by the latest. A proxy is marked when SelectOutbound
// moves a selector to it; the app calls that only for the user's own pick (an automatic mode
// moves a selector to a group, and a group is never marked), and the engine restoring the last
// pick at start does not go through it. The marks are kept by speedKey, like the speeds: what the
// proxy connects to, so a mark follows the server, not a tag another profile or an update may
// give to another one. They outlive the run, in usedMarksFile, until ClearUsedMarks forgets them,
// and go out with the outbounds info (last_use).

// savedUsedMarksVersion is the version of usedMarksFile's content. 1 kept only whether a proxy
// was picked, with no time; it is not read.
const savedUsedMarksVersion = 2

// savedUsedMarks is usedMarksFile's content.
type savedUsedMarks struct {
	Version int              `json:"version,omitempty"`
	LastUse map[string]int64 `json:"last_use,omitempty"` // speedKey → when last picked, Unix milliseconds
}

var usedMarks struct {
	sync.Mutex
	lastUse   map[string]int64 // speedKey → when last picked, Unix milliseconds
	listeners map[chan struct{}]struct{}
	loaded    bool // the marks of earlier runs were read
}

// usedMarksFile keeps the marks across runs and restarts; "" until set up.
func usedMarksFile() string {
	if sWorkingPath == "" {
		return ""
	}
	return filepath.Join(sWorkingPath, "data", "used_proxies.json")
}

// loadUsedMarksLocked reads the marks of earlier runs, once; usedMarks must be locked.
func loadUsedMarksLocked() {
	if usedMarks.lastUse == nil {
		usedMarks.lastUse = make(map[string]int64)
	}
	if usedMarks.loaded {
		return
	}
	path := usedMarksFile()
	if path == "" {
		return
	}
	usedMarks.loaded = true
	content, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved savedUsedMarks
	if json.Unmarshal(content, &saved) != nil || saved.Version != savedUsedMarksVersion {
		return
	}
	for key, at := range saved.LastUse {
		// a pick of this run is later than any of an earlier one
		if at > usedMarks.lastUse[key] {
			usedMarks.lastUse[key] = at
		}
	}
}

// saveUsedMarksLocked writes every mark to usedMarksFile; usedMarks must be locked.
func saveUsedMarksLocked() {
	path := usedMarksFile()
	if path == "" {
		return
	}
	content, err := json.Marshal(savedUsedMarks{Version: savedUsedMarksVersion, LastUse: usedMarks.lastUse})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	// written beside it, then moved over it: a core killed while it writes (the system does that
	// to a VPN service) left half a file, and the next run read no mark at all
	if err == nil {
		err = os.WriteFile(path+".tmp", content, 0o644)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		Log(LogLevel_DEBUG, LogType_CORE, "saving the used marks: ", err.Error())
	}
}

// notifyUsedMarksLocked tells the listeners a mark changed; usedMarks must be locked.
func notifyUsedMarksLocked() {
	for ch := range usedMarks.listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// subscribeUsedMarks is told of each change of the marks, until unsubscribed.
func subscribeUsedMarks() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	usedMarks.Lock()
	if usedMarks.listeners == nil {
		usedMarks.listeners = make(map[chan struct{}]struct{})
	}
	usedMarks.listeners[ch] = struct{}{}
	usedMarks.Unlock()
	return ch, func() {
		usedMarks.Lock()
		delete(usedMarks.listeners, ch)
		usedMarks.Unlock()
	}
}

// markUsed records that the user picked the proxy kept by key at, keeps it, and tells the
// listeners. A pick is never earlier than the one kept: a clock set back does not reorder them.
func markUsed(key string, at time.Time) {
	usedMarks.Lock()
	defer usedMarks.Unlock()
	loadUsedMarksLocked()
	ms := at.UnixMilli()
	if ms <= usedMarks.lastUse[key] {
		return
	}
	usedMarks.lastUse[key] = ms
	saveUsedMarksLocked()
	notifyUsedMarksLocked()
}

// markPickedUsed marks the outbound a selector was moved to as used now, if it is a proxy: a group
// is an automatic mode (lowest, balance) or a list, not a server the user tried.
func markPickedUsed(picked adapter.Outbound) {
	if _, isGroup := picked.(adapter.OutboundGroup); isGroup {
		return
	}
	markUsed(speedKey(picked.Tag()), time.Now())
}

// lastUse is when the user last picked the proxy kept by key, in Unix milliseconds; 0 never.
func lastUse(key string) int64 {
	usedMarks.Lock()
	defer usedMarks.Unlock()
	loadUsedMarksLocked()
	return usedMarks.lastUse[key]
}

// clearUsedMarks forgets every mark, of this run and the earlier ones. Its error is a file that
// stays: the marks are gone for this run, and would be back at the next one.
func clearUsedMarks() error {
	usedMarks.Lock()
	defer usedMarks.Unlock()
	usedMarks.lastUse = make(map[string]int64)
	// nothing left to read: the file goes with them
	usedMarks.loaded = true
	var err error
	if path := usedMarksFile(); path != "" {
		if err = os.Remove(path); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}
	notifyUsedMarksLocked()
	return err
}

func (s *CoreService) ClearUsedMarks(ctx context.Context, empty *hcommon.Empty) (*hcommon.Response, error) {
	if err := clearUsedMarks(); err != nil {
		Log(LogLevel_WARNING, LogType_CORE, "clearing the used marks: ", err.Error())
		return &hcommon.Response{Code: hcommon.ResponseCode_FAILED, Message: err.Error()}, nil
	}
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}
