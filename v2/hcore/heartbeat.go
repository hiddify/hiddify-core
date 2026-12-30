package hcore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/metrics"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box/daemon"
	"github.com/sagernet/sing-box/service/oomkiller"
	"github.com/sagernet/sing/common/memory"
)

// The heartbeat tells, at the next start of the process, that the previous one ended while its
// core ran: ended by the system (iOS ends a network extension over its memory limit), killed, or
// crashed without a trace in its log. Every stop path of the core logs, and none of them logged
// when the iOS extension ended about a minute after connecting (hiddify-app #2635, #2637), so
// nothing told an end from outside from a crash.
//
// While a service runs, data/running<mode>.json holds when it started and, every heartbeatEvery,
// what the process used. A stop removes it. Found at Setup, it is moved to unclean_exits/, logged,
// and the diagnostics zip carries it: a high footprint and no crash report there points at the
// memory limit, a crash report at a crash.
const (
	heartbeatEvery         = 10 * time.Second
	uncleanExitsDirectory  = "unclean_exits"
	maxUncleanExitsKept    = maxDiagnosticsReports
	heartbeatReportName    = "heartbeat.json"
	reportDirectoryPattern = "2006-01-02T15-04-05"
)

// heartbeatRecord is what the heartbeat file holds.
type heartbeatRecord struct {
	StartedAt   string  `json:"started_at"` // the start of the service, RFC 3339
	SeenAt      string  `json:"seen_at"`    // the last heartbeat
	UpSeconds   int64   `json:"up_seconds"`
	FootprintMB float64 `json:"footprint_mb,omitempty"` // what the system counts against the process
	LeftMB      float64 `json:"left_mb,omitempty"`      // what the system still gives it
	GoTotalMB   float64 `json:"go_total_mb"`
	GoHeapMB    float64 `json:"go_heap_mb"`
	Goroutines  uint64  `json:"goroutines"`
	Connections int     `json:"connections"`
	// BootID names the run of the system the heartbeat is of (bootID); empty when it does not tell.
	// It is only in the running file: the archived one says Rebooted instead.
	BootID string `json:"boot_id,omitempty"`
	// Rebooted: the system was restarted after the last heartbeat, which ended the run
	Rebooted bool `json:"rebooted,omitempty"`
	// ProgramID names the installed program (programID); as BootID, only in the running file.
	ProgramID string `json:"program_id,omitempty"`
	// Updated: another build was installed after the last heartbeat, which ends a VPN that runs
	Updated bool `json:"updated,omitempty"`
	// OutOfMemory: iOS most likely ended the run for its memory, of which it had almost none left
	OutOfMemory bool `json:"out_of_memory,omitempty"`
}

var heartbeat struct {
	once    sync.Once
	mu      sync.Mutex
	path    string
	service *daemon.StartedService // the service the file is about
	started time.Time
}

func heartbeatPath(workingPath string, mode SetupMode) string {
	return filepath.Join(workingPath, "data", "running"+SetupMode_name[int32(mode)]+".json")
}

// startHeartbeat archives the previous run's file, when it ended without a stop, and starts the
// heartbeat of this run: once per process.
func startHeartbeat(workingPath string) {
	heartbeat.once.Do(func() {
		path := heartbeatPath(workingPath, sSetupMode)
		if line := archiveUncleanExit(workingPath, path); line != "" {
			Log(LogLevel_WARNING, LogType_CORE, line)
		}
		heartbeat.mu.Lock()
		heartbeat.path = path
		heartbeat.mu.Unlock()
		go func() {
			for range time.Tick(heartbeatEvery) {
				beat()
			}
		}()
	})
}

// beat writes the heartbeat of the running service, or removes the file when none runs.
func beat() {
	beatService(static.startedService.Load())
}

func beatService(service *daemon.StartedService) {
	heartbeat.mu.Lock()
	defer heartbeat.mu.Unlock()
	if heartbeat.path == "" {
		return
	}
	// a stop takes the service out, then removes the file under this lock: a beat that read the
	// service before the stop must not write the file again after it
	if service == nil || static.startedService.Load() != service {
		heartbeat.service = nil
		os.Remove(heartbeat.path)
		return
	}
	if service != heartbeat.service {
		heartbeat.service, heartbeat.started = service, time.Now()
	}
	record := heartbeatNow(heartbeat.started, connectionCount(service))
	content, err := json.Marshal(record)
	if err != nil {
		return
	}
	// written whole or not at all: the process may end at any moment
	os.MkdirAll(filepath.Dir(heartbeat.path), 0o755)
	temporary := heartbeat.path + ".tmp"
	if os.WriteFile(temporary, content, 0o644) == nil {
		os.Rename(temporary, heartbeat.path)
	}
}

// heartbeatStopped removes the heartbeat: the service stopped as asked.
func heartbeatStopped() {
	beatService(nil)
}

func connectionCount(service *daemon.StartedService) int {
	instance := service.Instance()
	if instance == nil {
		return 0
	}
	trafficManager := instance.TrafficManager()
	if trafficManager == nil {
		return 0
	}
	return trafficManager.ConnectionsLen()
}

var heartbeatMetrics = []string{
	"/memory/classes/total:bytes",
	"/memory/classes/heap/objects:bytes",
	"/sched/goroutines:goroutines",
}

func heartbeatNow(started time.Time, connections int) heartbeatRecord {
	samples := make([]metrics.Sample, len(heartbeatMetrics))
	for i, name := range heartbeatMetrics {
		samples[i].Name = name
	}
	metrics.Read(samples)
	value := func(i int) uint64 {
		if samples[i].Value.Kind() != metrics.KindUint64 {
			return 0
		}
		return samples[i].Value.Uint64()
	}
	now := time.Now()
	record := heartbeatRecord{
		StartedAt:   started.UTC().Format(time.RFC3339),
		SeenAt:      now.UTC().Format(time.RFC3339),
		UpSeconds:   int64(now.Sub(started).Seconds()),
		GoTotalMB:   megabytes(value(0)),
		GoHeapMB:    megabytes(value(1)),
		Goroutines:  value(2),
		Connections: connections,
		BootID:      bootID(),
		ProgramID:   programID(),
	}
	if memory.TotalAvailable() {
		record.FootprintMB = megabytes(memory.Total())
	}
	if memory.AvailableAvailable() {
		record.LeftMB = megabytes(memory.Available())
	}
	return record
}

func megabytes(bytes uint64) float64 {
	return float64(bytes*10/(1<<20)) / 10
}

// archiveUncleanExit moves the heartbeat file at path, left by a run that ended without a stop,
// to unclean_exits/<its last heartbeat>/heartbeat.json, keeps the newest maxUncleanExitsKept, and
// says what it found; "" when there was none.
//
// A device turned off or restarted while connected stops nothing and leaves the file too: that is no
// crash, and the app must not offer it as one. The system's boot ID tells it, kept as Rebooted: the
// device may restart again before the list of reports is asked for. Without a boot ID (a file of an
// older version, a system that does not tell) the run counts as before.
//
// Nor is an update of the app a crash, which iOS installs while the VPN runs: kept as Updated.
func archiveUncleanExit(workingPath, path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	os.Remove(path)
	var record heartbeatRecord
	if json.Unmarshal(content, &record) != nil {
		return ""
	}
	seen, err := time.Parse(time.RFC3339, record.SeenAt)
	if err != nil {
		return ""
	}
	current := bootID()
	record.Rebooted = record.BootID != "" && current != "" && record.BootID != current
	program := programID()
	record.Updated = !record.Rebooted && record.ProgramID != "" && program != "" && record.ProgramID != program
	if !record.Rebooted && !record.Updated {
		lastMemorySeen(workingPath, &record)
	}
	record.OutOfMemory = endedForMemory(record)
	record.ProgramID = ""
	record.BootID = "" // the reports leave the device: nothing that names it
	if archived, err := json.Marshal(record); err == nil {
		content = archived
	}
	directory := filepath.Join(workingPath, uncleanExitsDirectory, seen.UTC().Format(reportDirectoryPattern))
	if os.MkdirAll(directory, 0o755) == nil {
		os.WriteFile(filepath.Join(directory, heartbeatReportName), content, 0o644)
	}
	pruneReports(filepath.Join(workingPath, uncleanExitsDirectory), maxUncleanExitsKept)
	how := "without a stop"
	if record.Rebooted {
		how = "as the device was turned off or restarted"
	} else if record.Updated {
		how = "as the app was updated"
	} else if record.OutOfMemory {
		how = "without a stop, most likely by iOS for its memory"
	}
	line := fmt.Sprintf("the previous run ended %s, %ds after its start (last seen %s): ", how, record.UpSeconds, record.SeenAt)
	if record.FootprintMB > 0 {
		line += fmt.Sprintf("footprint %.1f MB, %.1f MB left, ", record.FootprintMB, record.LeftMB)
	}
	return line + fmt.Sprintf("Go %.1f MB (heap %.1f MB), %d goroutines, %d connections", record.GoTotalMB, record.GoHeapMB, record.Goroutines, record.Connections)
}

// oomDraftDirectory is where the OOM killer records the run (oomkiller.Recorder): while memory is short it
// writes every second, so it knows more of the end than the last heartbeat.
const oomDraftDirectory = oomkiller.DraftDirectoryName

// lastMemorySeen brings the memory of record up to date with what the OOM killer wrote after the last
// heartbeat: a run may be at 40 MB there and ended at 50 seconds later.
func lastMemorySeen(workingPath string, record *heartbeatRecord) {
	seen, err := time.Parse(time.RFC3339, record.SeenAt)
	if err != nil {
		return
	}
	for _, name := range []string{"timeline.jsonl", "events.jsonl"} {
		content, err := os.ReadFile(filepath.Join(workingPath, oomDraftDirectory, name))
		if err != nil {
			continue
		}
		var row struct {
			At             time.Time `json:"at"`
			MemoryBytes    uint64    `json:"memoryBytes"`
			AvailableBytes uint64    `json:"availableBytes"`
		}
		lines := strings.Split(strings.TrimSpace(string(content)), "\n")
		// the process may have ended in the middle of the last line
		for i := len(lines) - 1; i >= max(0, len(lines)-2); i-- {
			if json.Unmarshal([]byte(lines[i]), &row) == nil {
				break
			}
		}
		if row.MemoryBytes == 0 || row.At.Before(seen) {
			continue
		}
		seen = row.At
		record.SeenAt = row.At.UTC().Format(time.RFC3339)
		record.FootprintMB, record.LeftMB = megabytes(row.MemoryBytes), megabytes(row.AvailableBytes)
	}
}

// endedForMemory reports whether the run of record had less than a tenth of its memory left when it was
// last seen. Only iOS limits the process and says what is left of it.
func endedForMemory(record heartbeatRecord) bool {
	return !record.Rebooted && !record.Updated && record.FootprintMB > 0 && record.LeftMB > 0 && record.LeftMB < (record.FootprintMB+record.LeftMB)/10
}

// archiveDeadRun archives the run of the VPN's process that iOS ended, in the app's own process: the VPN's does so
// only when it starts again, so somebody who opened the app because the VPN was gone was told nothing. A
// process that runs writes its heartbeat every heartbeatEvery, so one whose file stays the same for longer, while
// this process runs too, is gone.
func archiveDeadRun(ctx context.Context, workingPath string, wait time.Duration) {
	for _, mode := range []SetupMode{SetupMode_GRPC_BACKGROUND, SetupMode_GRPC_BACKGROUND_INSECURE} {
		path := heartbeatPath(workingPath, mode)
		before, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		same := true
		// each file is watched for all of wait: a dead run of one mode says nothing about the other's
		for step, left := wait/10, wait; same && left > 0; left -= step {
			select {
			case <-ctx.Done():
				return
			case <-time.After(step):
			}
			now, err := os.ReadFile(path)
			same = err == nil && bytes.Equal(now, before)
		}
		// taken out first: a VPN that starts meanwhile archives it as well
		taken := path + ".ended"
		if !same || os.Rename(path, taken) != nil {
			continue
		}
		if now, err := os.ReadFile(taken); err == nil && !bytes.Equal(now, before) {
			os.Rename(taken, path) // it started just then
			continue
		}
		if line := archiveUncleanExit(workingPath, taken); line != "" {
			Log(LogLevel_WARNING, LogType_CORE, "VPN: ", line)
		}
	}
}

// deadRunWait is how long the file of a running VPN may stay the same.
const deadRunWait = heartbeatEvery + 5*time.Second

// uncleanExitOf reads the archived unclean exit in directory.
func uncleanExitOf(directory string) (record heartbeatRecord, found bool) {
	content, err := os.ReadFile(filepath.Join(directory, heartbeatReportName))
	return record, err == nil && json.Unmarshal(content, &record) == nil
}

// pruneReports keeps the newest keep report directories in directory.
func pruneReports(directory string, keep int) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for len(names) > keep {
		os.RemoveAll(filepath.Join(directory, names[0]))
		names = names[1:]
	}
}
