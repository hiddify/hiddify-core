package hcore

import (
	"sync"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/db"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
)

// The last start request is saved for the starts without one (Android's tile, shortcut and always-on, an iOS
// on-demand start). A write of the store waits for the disk several times, which took seconds on a slow
// one, before the engine started and with a Stop waiting behind it. So it is written beside the start, and
// only when it is not what is saved already, as it is for most starts.
var lastStart lastStartSaver

type lastStartSaver struct {
	access  sync.Mutex
	next    []*hcommon.AppSettings // to be written; nil when nothing waits
	writing chan struct{}          // closed when all is written; nil when nothing is
}

func saveLastStartRequest(in *StartRequest) {
	if in.ConfigContent == "" && in.ConfigPath == "" {
		return
	}
	currentProfileName.Store(in.ConfigName)
	lastStart.save([]*hcommon.AppSettings{
		{Id: "lastStartRequestPath", Value: workingRelative(in.ConfigPath)},
		{Id: "lastStartRequestContent", Value: lastStartContent(in)},
		{Id: "lastStartRequestName", Value: in.ConfigName},
		// a start without a request runs with the user's memory limit setting too, not with the limit
		// always on
		{Id: "lastStartRequestDisableMemoryLimit", Value: in.DisableMemoryLimit},
	})
}

// save has items written; of several saves while one is written, the last.
func (s *lastStartSaver) save(items []*hcommon.AppSettings) {
	s.access.Lock()
	defer s.access.Unlock()
	s.next = items
	if s.writing == nil {
		s.writing = make(chan struct{})
		go s.write()
	}
}

func (s *lastStartSaver) write() {
	for {
		s.access.Lock()
		items := s.next
		s.next = nil
		if items == nil {
			close(s.writing)
			s.writing = nil
			s.access.Unlock()
			return
		}
		s.access.Unlock()
		if err := writeRecovered(items); err != nil {
			Log(LogLevel_WARNING, LogType_CORE, "saving the last start request: ", err.Error())
		}
	}
}

// writeRecovered is writeLastStart with a panic of the database as an error. The panics of an operation are
// recovered where it runs, and this goroutine is outside of it: the panic would end the process, and with it
// the connection that has just started. The connection does not need the request to be saved.
func writeRecovered(items []*hcommon.AppSettings) (err error) {
	defer config.DeferPanicToError("saving the last start request", func(panicked error) { err = panicked })
	return writeLastStart(items)
}

// wait returns once what was to be saved is.
func (s *lastStartSaver) wait() {
	s.access.Lock()
	writing := s.writing
	s.access.Unlock()
	if writing != nil {
		<-writing
	}
}

// writeLastStart is writeSettings; a variable for the tests.
var writeLastStart = writeSettings

// writeSettings writes items unless the store has all of them already.
func writeSettings(items []*hcommon.AppSettings) error {
	settings := db.GetTable[hcommon.AppSettings]()
	for _, item := range items {
		saved, err := settings.Get(item.Id)
		if err != nil || saved == nil || saved.Value != item.Value {
			return settings.UpdateInsert(items...)
		}
	}
	return nil
}
