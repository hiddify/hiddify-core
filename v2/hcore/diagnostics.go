package hcore

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/pprof"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcommon/constants"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	E "github.com/sagernet/sing/common/exceptions"
)

// Diagnostics: what the app sends the developers after a crash. Everything comes from this
// core's working directory and process, so the app asks each core (its own, and the background
// one when it runs in another process) and merges what they return.

// reportDirectories are the archives libbox keeps in the working directory: a directory per
// report, named by its time, with go.log (the crash) or the OOM/power files and metadata.json.
var reportDirectories = []string{"crash_reports", "oom_reports", "power_reports"}

// liveCrashFiles are where the cores' stderr goes while they run (data/stderr<mode>.log from
// Setup, stderr.log and stderr2.log from Android, CrashReport-.log from libbox, and the iOS
// extension's error file). A crash in them is archived at the next start of the same core; until
// then, only the file tells.
var liveCrashFiles = append(setupStderrFiles(),
	"stderr.log", "stderr2.log", "CrashReport-.log", "network_extension_error.log",
)

// setupStderrFiles are the files Setup sends stderr to, one per mode and named for it as
// grpc_server.go writes them: data/stderrGRPC_NORMAL.log, not data/stderr1.log. The name map, not
// SetupMode.String: the enum descriptor is not ready while package variables are set.
func setupStderrFiles() []string {
	modes := make([]int32, 0, len(SetupMode_name))
	for mode := range SetupMode_name {
		modes = append(modes, mode)
	}
	slices.Sort(modes)
	files := make([]string, 0, len(modes))
	for _, mode := range modes {
		files = append(files, "data/stderr"+SetupMode_name[mode]+".log")
	}
	return files
}

// crashMarker is what a Go crash writes to stderr: a panic, a fatal error or a signal, and what
// begins the report of an operation that hung (hang.go). Other stderr output (a library's
// warning) is not a crash.
var crashMarker = regexp.MustCompile(`(?m)^(panic: |fatal error: |runtime: |SIG[A-Z]+: |\[signal |hang: )|goroutine \d+ \[`)

// The goroutines that matter after a crash are the crashed run's, and a run killed by the
// system (an OOM kill, iOS ending the extension) writes nothing. So while the core is connected,
// its goroutines are written to goroutineSnapshotPath every goroutineSnapshotInterval, and the
// next Setup keeps the previous run's file aside as goroutinePreviousPath for the zip. A Go
// panic also has every goroutine in its crash report (debug.SetTraceback("all")).
const goroutineSnapshotInterval = time.Minute

// runRecordsOff: neither the goroutines nor the heartbeat (heartbeat.go) are written while the core runs.
var runRecordsOff bool

// SkipRunRecords, called before Setup, leaves out what the core writes about its run every few seconds:
// the app sends it with a report, and `run` has no app. On a router it went to the flash, all day.
func SkipRunRecords() { runRecordsOff = true }

func goroutineSnapshotPath(workingPath string, mode SetupMode) string {
	return filepath.Join(workingPath, "data", fmt.Sprintf("goroutines-%s.txt", strings.ToLower(mode.String())))
}

func goroutinePreviousPath(workingPath string, mode SetupMode) string {
	return filepath.Join(workingPath, "data", fmt.Sprintf("goroutines-%s.previous.txt", strings.ToLower(mode.String())))
}

// keepPreviousGoroutineSnapshot moves the last run's snapshot aside at Setup, before this run
// writes its own; a run that wrote none leaves the previous one in place.
func keepPreviousGoroutineSnapshot(workingPath string, mode SetupMode) {
	snapshot := goroutineSnapshotPath(workingPath, mode)
	if _, err := os.Stat(snapshot); err != nil {
		return
	}
	os.Rename(snapshot, goroutinePreviousPath(workingPath, mode))
}

// writeGoroutineSnapshots writes the snapshot every interval while the core is running, until
// ctx ends. Setup starts it once per process.
func writeGoroutineSnapshots(ctx context.Context, workingPath string, mode SetupMode) {
	ticker := time.NewTicker(goroutineSnapshotInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !slices.Contains(running, currentCoreState()) {
			continue
		}
		os.MkdirAll(filepath.Join(workingPath, "data"), 0o755)
		os.WriteFile(goroutineSnapshotPath(workingPath, mode), []byte(time.Now().UTC().Format(time.RFC3339)+"\n\n"+goroutineDump()), 0o644)
	}
}

// goroutineDump is the goroutine profile as text: each distinct stack once, with the number of
// goroutines on it.
//
// It is not runtime.Stack(all) (libbox.GoroutineDump), whose output also has each goroutine's
// state and wait time: that one prints with the runtime's crash traceback, and a goroutine it
// cannot unwind (one between Go and C, as gomobile's are) makes it hexdump the stack around the
// frame. With the frame outside the goroutine's stack the hexdump's length is negative and the
// runtime throws (go1.27.3, "unsafe.Slice: len out of range" in runtime.hexdumpWords), so the
// snapshot, taken every minute, ended the core after some hours. The profile unwinds silently
// and stops at such a frame.
func goroutineDump() string {
	var dump strings.Builder
	pprof.Lookup("goroutine").WriteTo(&dump, 1)
	return dump.String()
}

// maxDiagnosticsReports is how many reports of each kind the zip holds, newest first.
const maxDiagnosticsReports = 5

// maxDiagnosticsFileSize is the most the zip holds of any file. The whole zip stays smaller than
// maxDiagnosticsSize, small enough to attach anywhere: exportDiagnostics halves what it takes of
// each file, down to minDiagnosticsFileSize, until it is.
const (
	maxDiagnosticsFileSize = 2 << 20
	minDiagnosticsFileSize = 32 << 10
	maxDiagnosticsSize     = 10_000_000
	// a zip returned inline goes inside the report of the app's own core, which leaves out a
	// larger one (diagnostics_exporter.dart)
	maxInlineDiagnosticsSize = 1_500_000
)

func (s *CoreService) ListCrashReports(ctx context.Context, req *hcommon.Empty) (*CrashReportList, error) {
	if C.IsIos && !inNetworkExtension(C.IsIos, static.globalPlatformInterface) {
		archiveDeadRun(ctx, sWorkingPath, deadRunWait)
	}
	return &CrashReportList{Reports: listCrashReports(sWorkingPath)}, nil
}

func listCrashReports(workingPath string) []*CrashReport {
	var reports []*CrashReport
	// a run that ended while its core ran, with no stop (heartbeat.go): ended by the system or
	// crashed, which the report has to tell; one that ended as the device restarted is no crash
	var exits []heartbeatRecord
	if entries, err := os.ReadDir(filepath.Join(workingPath, uncleanExitsDirectory)); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				record, _ := uncleanExitOf(filepath.Join(workingPath, uncleanExitsDirectory, entry.Name()))
				exits = append(exits, record)
				reports = append(reports, &CrashReport{Name: entry.Name(), Source: uncleanExitsDirectory, IsCrash: !record.Rebooted && !record.Updated, CrashedAt: reportTime(entry.Name())})
			}
		}
	}
	for _, directory := range reportDirectories[:2] { // power reports are not crashes
		entries, err := os.ReadDir(filepath.Join(workingPath, directory))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			report := &CrashReport{Name: entry.Name(), Source: directory, CrashedAt: reportTime(entry.Name())}
			content, _ := os.ReadFile(filepath.Join(workingPath, directory, entry.Name(), "go.log"))
			if directory == "oom_reports" {
				// it says that memory was short in a run that ended without a stop, not that this ended
				// it: the device may have restarted. The run's unclean exit tells, when there is one
				report.IsCrash = !hasUncleanExit(exits, filepath.Join(workingPath, directory, entry.Name()))
			} else {
				report.IsCrash = crashMarker.Match(content)
			}
			reports = append(reports, report)
		}
	}
	for _, name := range liveCrashFiles {
		path := filepath.Join(workingPath, name)
		content, err := os.ReadFile(path)
		if err != nil || len(strings.TrimSpace(string(content))) == 0 {
			continue
		}
		info, _ := os.Stat(path)
		report := &CrashReport{Name: name, Source: name, IsCrash: crashMarker.Match(content)}
		if info != nil {
			report.CrashedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
		reports = append(reports, report)
	}
	sort.SliceStable(reports, func(i, j int) bool { return reports[i].CrashedAt < reports[j].CrashedAt })
	return reports
}

// hasUncleanExit reports whether one of exits is of the run the OOM report in directory is of. The recorder
// starts with the process and the heartbeat with the first service in it, which may be seconds later.
func hasUncleanExit(exits []heartbeatRecord, directory string) bool {
	var metadata struct {
		StartedAt  time.Time `json:"startedAt"`
		RecordedAt time.Time `json:"recordedAt"`
	}
	content, err := os.ReadFile(filepath.Join(directory, "metadata.json"))
	if err != nil || json.Unmarshal(content, &metadata) != nil || metadata.StartedAt.IsZero() {
		return false
	}
	return slices.ContainsFunc(exits, func(exit heartbeatRecord) bool {
		started, startErr := time.Parse(time.RFC3339, exit.StartedAt)
		seen, seenErr := time.Parse(time.RFC3339, exit.SeenAt)
		return startErr == nil && seenErr == nil && !seen.Before(metadata.StartedAt) && !started.After(metadata.RecordedAt.Add(heartbeatEvery))
	})
}

// appSummarySections are the sections of the app's app-info.json that metadata.json repeats, so
// the build, the system, the state and the settings read first: the settings come without their
// secrets, which the app leaves out (app_diagnostics.dart). The long ones (proxies, network) stay
// in sensitive/app/app-info.json only.
var appSummarySections = []string{"app", "system", "connection", "profiles", "core", "settings"}

// addAppSummary copies appSummarySections of the app's app-info.json into metadata, when the app
// sent one and it is JSON.
func addAppSummary(metadata map[string]any, appInfo []byte) {
	if len(appInfo) == 0 {
		return
	}
	var info map[string]json.RawMessage
	if json.Unmarshal(appInfo, &info) != nil {
		return
	}
	for _, section := range appSummarySections {
		if value, ok := info[section]; ok {
			if _, taken := metadata[section]; !taken {
				metadata[section] = value
			}
		}
	}
}

// readableJSON is value as indented JSON in plain UTF-8: <set> stays <set>, not \u003cset\u003e,
// which encoding/json writes by default for HTML.
func readableJSON(value any) []byte {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	encoder.Encode(value)
	return buffer.Bytes()
}

// appRelativePath is path from its first folder named for Hiddify on: the app's own folders
// without the user's name and home above them, apple.hiddify.com or app.hiddify.com/files. A path
// with no such folder gives its last element.
func appRelativePath(path string) string {
	clean := filepath.ToSlash(filepath.Clean(path))
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		if strings.Contains(strings.ToLower(part), "hiddify") {
			return strings.Join(parts[i:], "/")
		}
	}
	return filepath.Base(path)
}

// reportTime reads the time out of a report directory's name, 2006-01-02T15-04-05[-n].
func reportTime(name string) string {
	if len(name) < 19 {
		return ""
	}
	parsed, err := time.Parse("2006-01-02T15-04-05", name[:19])
	if err != nil {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339)
}

// writeGenericFiles copies what is read without a key into directory: the goroutine snapshots,
// the core's crash reports and the caller's generic files.
func writeGenericFiles(workingPath, directory string, appFiles map[string][]byte, maxSize int64) {
	copyNewestReports(filepath.Join(workingPath, "crash_reports"), filepath.Join(directory, "crash_reports"), maxSize)
	// times and memory only: nothing private
	copyNewestReports(filepath.Join(workingPath, uncleanExitsDirectory), filepath.Join(directory, uncleanExitsDirectory), maxSize)
	for _, mode := range []SetupMode{SetupMode_OLD, SetupMode_GRPC_NORMAL, SetupMode_GRPC_BACKGROUND, SetupMode_GRPC_NORMAL_INSECURE, SetupMode_GRPC_BACKGROUND_INSECURE} {
		// the previous run's goroutines of every core that shares this working directory
		copyFile(goroutinePreviousPath(workingPath, mode), filepath.Join(directory, "goroutines", filepath.Base(goroutinePreviousPath(workingPath, mode))), maxSize)
	}
	writeAppFiles(filepath.Join(directory, "app"), appFiles)
}

// writeSensitiveFiles copies what goes in the sensitive part of the zip into directory: the
// OOM and power reports, the logs, the config and the caller's other files.
func writeSensitiveFiles(workingPath, directory string, appFiles map[string][]byte, maxSize int64) {
	for _, reports := range []string{"oom_reports", "power_reports"} {
		copyNewestReports(filepath.Join(workingPath, reports), filepath.Join(directory, reports), maxSize)
	}
	for _, name := range liveCrashFiles {
		copyFile(filepath.Join(workingPath, name), filepath.Join(directory, "logs", strings.ReplaceAll(name, "/", "-")), maxSize)
	}
	copyCoreLogs(workingPath, filepath.Join(directory, "logs"), maxSize)
	os.MkdirAll(directory, 0o755)
	os.WriteFile(filepath.Join(directory, "network.json"), readableJSON(networkDiagnostics()), 0o644)
	if content, err := os.ReadFile(filepath.Join(workingPath, "data", "current-config.json")); err == nil {
		if sanitized := config.SanitizeConfigJSON(content); sanitized != nil {
			os.MkdirAll(directory, 0o755)
			os.WriteFile(filepath.Join(directory, "config.json"), sanitized, 0o644)
		}
	}
	writeAppFiles(filepath.Join(directory, "app"), appFiles)
}

// writeAppFiles writes the caller's files into directory, by their base name only.
func writeAppFiles(directory string, files map[string][]byte) {
	if len(files) == 0 {
		return
	}
	os.MkdirAll(directory, 0o755)
	for name, content := range files {
		os.WriteFile(filepath.Join(directory, filepath.Base(name)), content, 0o644)
	}
}

// A diagnostics report has two parts. The generic one is read by anyone who gets the report;
// the sensitive one is encrypted to diagnosticsPublicKey (diagnostics_key.go), so only the Hiddify
// team opens it:
//
//	diagnostics-<time>/
//	  README.txt               what is encrypted and what is not, with the encrypted files' names
//	  metadata.json            generic: the build, the system, the core's state, the list of crash
//	                           reports and, from the app (app-info.json), its version, the
//	                           connection state and the settings without secrets
//	  goroutines/              generic: the previous run's goroutine snapshots, stacks of code
//	  crash_reports/           generic: the core's panics and fatal errors with their stacks
//	  unclean_exits/           generic: runs that ended while the core ran, with no stop (ended
//	                           by the system, or a crash): their last memory use (heartbeat.go)
//	  app/                     generic: what the caller adds as GenericFiles, the app's own
//	                           exceptions with their stack traces
//	  sensitive.encrypted.age  an age-encrypted zip of what may say who the user is or where they
//	                           connect:
//	    config.json            the running config, servers and keys removed
//	    network.json           the interface the core binds its connections to and, on Windows,
//	                           every interface's routing state (diagnostics_network.go)
//	    logs/                  box.log, the logs of the runs before it and the cores' stderr
//	    oom_reports/ power_reports/
//	    app/                   what the caller adds (ExtraFiles): the app's logs and crashes, the
//	                           user's description, the full app-info.json, another core's report
//
// Asked unencrypted, or in a build without a key, sensitive/ is a plain folder instead of
// sensitive.encrypted.age. A report made by the core alone has what the core knows; the app adds
// its own files. Text in both parts is scrubbed of addresses, links and secrets as it is zipped.
const (
	sensitiveDirectory = "sensitive"
	encryptedSensitive = "sensitive.encrypted.age"
)

func (s *CoreService) ExportDiagnostics(ctx context.Context, req *ExportDiagnosticsRequest) (*ExportDiagnosticsResponse, error) {
	path, encrypted, err := exportDiagnostics(sWorkingPath, sTempPath, req)
	if err != nil {
		return nil, err
	}
	response := &ExportDiagnosticsResponse{Path: path, Encrypted: encrypted}
	if req.Inline {
		response.Content, err = os.ReadFile(path)
		if err != nil {
			return nil, E.Cause(err, "read the diagnostics zip")
		}
	}
	return response, nil
}

// exportDiagnostics writes the report (see the layout above) and answers its path and whether
// its sensitive part is encrypted.
func exportDiagnostics(workingPath, tempPath string, req *ExportDiagnosticsRequest) (string, bool, error) {
	recipient, err := diagnosticsRecipient()
	if err != nil {
		return "", false, err
	}
	stamp := time.Now().UTC().Format("2006-01-02T15-04-05")
	destination := req.DestinationPath
	if destination == "" {
		// asked in the clear in a build that encrypts: the copy of the last report, to look inside
		copyOfLast := req.Unencrypted && recipient != nil
		destination = filepath.Join(tempPath, reportName(workingPath, stamp, req.Inline, copyOfLast))
	}
	if req.Unencrypted {
		recipient = nil
	}
	maxSize := int64(maxDiagnosticsSize)
	if req.Inline {
		maxSize = maxInlineDiagnosticsSize
	}
	for maxFileSize := int64(maxDiagnosticsFileSize); ; maxFileSize /= 2 {
		if err := writeDiagnostics(workingPath, filepath.Join(tempPath, "diagnostics-"+stamp), destination, req, recipient, maxFileSize); err != nil {
			return "", false, err
		}
		info, err := os.Stat(destination)
		if err != nil {
			return "", false, E.Cause(err, "read the diagnostics zip")
		}
		if info.Size() < maxSize || maxFileSize <= minDiagnosticsFileSize {
			return destination, recipient != nil, nil
		}
	}
}

// writeDiagnostics gathers the report in staging and zips it to destination, with at most
// maxFileSize bytes of each file, its sensitive part encrypted to recipient unless that is nil.
func writeDiagnostics(workingPath, staging, destination string, req *ExportDiagnosticsRequest, recipient age.Recipient, maxFileSize int64) error {
	encrypt := recipient != nil
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return E.Cause(err, "create the diagnostics directory")
	}
	defer os.RemoveAll(staging)

	writeGenericFiles(workingPath, staging, req.GenericFiles, maxFileSize)
	sensitive := filepath.Join(staging, sensitiveDirectory)
	writeSensitiveFiles(workingPath, sensitive, req.ExtraFiles, maxFileSize)
	sensitiveFiles := listFiles(sensitive)
	if encrypt {
		if err := encryptDirectory(sensitive, filepath.Join(staging, encryptedSensitive), recipient); err != nil {
			return err
		}
	}

	metadata := map[string]any{
		"exportedAt":  time.Now().UTC().Format(time.RFC3339),
		"mode":        sSetupMode.String(),
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
		"coreVersion": constants.Version,
		"coreCommit":  constants.Commit(),
		"goVersion":   runtime.Version(),
		"coreState":   currentCoreState().String(),
		"reports":     listCrashReports(workingPath),
		"workingPath": appRelativePath(workingPath),
		"encrypted":   encrypt,
	}
	addAppSummary(metadata, req.ExtraFiles["app-info.json"])
	os.WriteFile(filepath.Join(staging, "metadata.json"), readableJSON(metadata), 0o644)
	os.WriteFile(filepath.Join(staging, "README.txt"), []byte(reportReadme(sensitiveFiles, encrypt)), 0o644)

	if err := libbox.CreateZipArchive(staging, destination, false); err != nil {
		return E.Cause(err, "zip the diagnostics")
	}
	return nil
}

// reportNumberFile keeps the number of the last report, in the working directory.
const reportNumberFile = "diagnostics-number"

// reportName names the zip the user saves and sends: hiddify-001.zip, numbered across reports so
// they are told apart in Downloads and in a chat. The unencrypted copy of a report keeps that
// report's number; a zip read back inline is never seen and takes none.
func reportName(workingPath, stamp string, inline, copyOfLast bool) string {
	if inline {
		return "hiddify-" + stamp + ".zip"
	}
	name := fmt.Sprintf("hiddify-%03d", reportNumber(workingPath, !copyOfLast))
	if copyOfLast {
		name += "-unencrypted"
	}
	return name + ".zip"
}

// reportNumber answers the last report's number, or with next (or before any report) a new one,
// which it keeps.
func reportNumber(workingPath string, next bool) int {
	path := filepath.Join(workingPath, reportNumberFile)
	last := 0
	if content, err := os.ReadFile(path); err == nil {
		last, _ = strconv.Atoi(strings.TrimSpace(string(content)))
	}
	if !next && last > 0 {
		return last
	}
	last++
	os.WriteFile(path, []byte(strconv.Itoa(last)), 0o644)
	return last
}

// copyNewestReports copies the newest maxDiagnosticsReports report directories of source.
func copyNewestReports(source, destination string, maxSize int64) {
	entries, err := os.ReadDir(source)
	if err != nil {
		return
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names) // named by time
	if len(names) > maxDiagnosticsReports {
		names = names[len(names)-maxDiagnosticsReports:]
	}
	for _, name := range names {
		copyDirectory(filepath.Join(source, name), filepath.Join(destination, name), maxSize)
	}
}

func copyDirectory(source, destination string, maxSize int64) {
	filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		relative, _ := filepath.Rel(source, path)
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			os.MkdirAll(target, 0o755)
			return nil
		}
		copyFile(path, target, maxSize)
		return nil
	})
}

// copyFile copies source, when it has any content: of a file larger than maxSize, the end, where a log
// says what led up to the problem. A crash log is the other way round, its cause comes first and
// every goroutine after it: of that, the beginning.
func copyFile(source, destination string, maxSize int64) {
	file, err := os.Open(source)
	if err != nil {
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return
	}
	writeCut(destination, file, info.Size(), maxSize, isCrashLog(source))
}

func isCrashLog(path string) bool {
	path = filepath.ToSlash(path)
	return filepath.Base(path) == "go.log" ||
		slices.ContainsFunc(liveCrashFiles, func(name string) bool { return strings.HasSuffix(path, "/"+name) })
}

// writeCut writes the size bytes of content to destination, of more than maxSize only the
// beginning or the end, with a line that says so.
func writeCut(destination string, content io.Reader, size, maxSize int64, beginning bool) {
	os.MkdirAll(filepath.Dir(destination), 0o755)
	target, err := os.Create(destination)
	if err != nil {
		return
	}
	defer target.Close()
	switch {
	case size <= maxSize:
		io.Copy(target, content)
	case beginning:
		io.CopyN(target, content, maxSize)
		fmt.Fprintf(target, "\n... the first %d bytes of %d ...\n", maxSize, size)
	default:
		fmt.Fprintf(target, "... the last %d bytes of %d ...\n", maxSize, size)
		io.CopyN(io.Discard, content, size-maxSize)
		io.Copy(target, content)
	}
}

// copyCoreLogs copies box.log and the logs of the runs before, which the core keeps zipped next to
// it (sing-box's log rotation, set in config.setLog): the run that crashed is often one of those.
// They go into the report as text, which is scrubbed as it is zipped.
func copyCoreLogs(workingPath, destination string, maxSize int64) {
	directory := filepath.Join(workingPath, "data")
	copyFile(filepath.Join(directory, "box.log"), filepath.Join(destination, "box.log"), maxSize)
	zips, _ := filepath.Glob(filepath.Join(directory, "box-*.zip"))
	for _, path := range zips {
		copyZippedLog(path, destination, maxSize)
	}
}

func copyZippedLog(path, destination string, maxSize int64) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return
	}
	defer archive.Close()
	for _, entry := range archive.File {
		content, err := entry.Open()
		if err != nil {
			continue
		}
		writeCut(filepath.Join(destination, filepath.Base(entry.Name)), content, int64(entry.UncompressedSize64), maxSize, false)
		content.Close()
	}
}
