package hcore

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// A start, stop, restart or hot reload that does not end is a bug that stops the core for good:
// the operations run one at a time, so every one after it waits behind it. In hiddify-app#2688 a
// start with the WARP unblocker never ended, the stop behind it never ran, and nothing connected
// again until the app was killed, while the app's log only showed that nothing answered.
//
// So an operation that runs too long is written down as a crash report (crash_reports/<time>-hang/go.log):
// what it is, the step it was in, how long it has run, and every goroutine, the operation's own
// first. The app offers to send it as it does a crash, and the stacks say what the operation waits
// for. One that ends after all was slow: its report stays for the diagnostics, as <time>-slow, and
// is not offered.

// startHangAfter and stopHangAfter are how long an operation runs before it counts as hung. A
// start does the network's work (registrations, scans, tests) in the background, so even a slow
// device starts in a few seconds. Variables for the tests.
var (
	startHangAfter = 15 * time.Second
	stopHangAfter  = 15 * time.Second
)

// hangPrefix begins a hang report: diagnostics.go's crashMarker and the app's crash_excerpt.dart
// know a report by it.
const hangPrefix = "hang: "

// slowPrefix begins the report of an operation that ended after it was reported: no crash.
const slowPrefix = "slow: "

// hangReportSuffix and slowReportSuffix end the name of a report's directory, after its time.
const (
	hangReportSuffix = "-hang"
	slowReportSuffix = "-slow"
)

// operationFrames are the functions that run an operation: the goroutines whose stacks have one
// of them are the operation's own, listed first in a report.
var operationFrames = []string{"/hcore.runOperation+", "/hcore.buildService+"}

// runningOperation is the operation that runs now, for its report.
var runningOperation struct {
	sync.Mutex
	name       string
	began      time.Time
	reportPath string // its report, once written
	stuck      bool   // it is left behind, not only slow: its report stays one of a hang
}

// lastStep is the last step an operation's stopwatch reported, and when.
var lastStep atomic.Pointer[timedStep]

type timedStep struct {
	message string
	at      time.Time
}

// watchOperation reports the operation as hung once it has run for after; the function it
// returns ends the watch, when the operation ends. An operation reported for its time that ends
// after all was slow, not stuck: its report is kept for the diagnostics, as slow, and is not
// offered as a crash.
func watchOperation(name string, kind operationKind) (end func()) {
	runningOperation.Lock()
	runningOperation.name, runningOperation.began = name, time.Now()
	runningOperation.reportPath, runningOperation.stuck = "", false
	runningOperation.Unlock()
	after := startHangAfter
	if kind == operationStop {
		after = stopHangAfter
	}
	timer := time.AfterFunc(after, func() {
		reportHang(fmt.Sprintf("it has run for %s", after), false)
	})
	return func() {
		timer.Stop()
		runningOperation.Lock()
		path, stuck, began := runningOperation.reportPath, runningOperation.stuck, runningOperation.began
		runningOperation.name, runningOperation.reportPath = "", ""
		runningOperation.Unlock()
		if path != "" && !stuck {
			markSlow(path, time.Since(began))
		}
	}
}

// reportHang writes the report of the operation that runs now, saying why it counts as hung, once
// per run of an operation. stuck: it is left behind, so it stays a hang even when it ends.
func reportHang(why string, stuck bool) {
	runningOperation.Lock()
	// held while the report is written: the operation's end sees it written, or not begun
	defer runningOperation.Unlock()
	if runningOperation.name == "" {
		return
	}
	runningOperation.stuck = runningOperation.stuck || stuck
	if runningOperation.reportPath != "" {
		return
	}
	report := hangReport(runningOperation.name, runningOperation.began, why, currentCoreState(), lastStep.Load(), goroutineDump())
	headline := strings.SplitN(report, "\n", 2)[0]
	Log(LogLevel_ERROR, LogType_CORE, headline)
	path, err := writeHangReport(sWorkingPath, time.Now(), report)
	if err != nil {
		reportTiming(fmt.Sprintf("%s (the report could not be written: %v)", headline, err))
		return
	}
	runningOperation.reportPath = path
	reportTiming(fmt.Sprintf("%s: goroutines written to %s", headline, path))
}

// markSlow turns the hang report at path into one of a slow operation, which ended after took: no
// longer a crash to offer (the prefix crashMarker knows is gone), still in the diagnostics.
func markSlow(path string, took time.Duration) {
	content, err := os.ReadFile(path)
	if err != nil {
		return
	}
	headline, rest, _ := strings.Cut(strings.TrimPrefix(string(content), hangPrefix), "\n")
	slow := fmt.Sprintf("%s%s\nit ended after %s: it was slow, not stuck\n%s", slowPrefix, headline, took.Round(time.Millisecond), rest)
	if os.WriteFile(path, []byte(slow), 0o644) != nil {
		return
	}
	directory := filepath.Dir(path)
	if renamed := strings.TrimSuffix(directory, hangReportSuffix) + slowReportSuffix; renamed != directory {
		os.Rename(directory, renamed)
	}
}

// hangReport is the text of a hang report: the headline, what is known of the operation, then
// the goroutines that run it and all the others.
func hangReport(name string, began time.Time, why string, state CoreStates, step *timedStep, dump string) string {
	var report strings.Builder
	fmt.Fprintf(&report, "%sthe core's %s is stuck: %s\n\n", hangPrefix, name, why)
	fmt.Fprintf(&report, "operation: %s, began %s\n", name, began.UTC().Format(time.RFC3339))
	fmt.Fprintf(&report, "core state: %s\n", state)
	if step != nil && !step.at.Before(began) {
		fmt.Fprintf(&report, "last step done: %s, %s after it began\n", step.message, step.at.Sub(began).Round(time.Millisecond))
	} else {
		report.WriteString("last step done: none\n")
	}
	own, others := splitOperationStacks(dump)
	report.WriteString("\nthe goroutines that run the operation:\n\n")
	if own == "" {
		report.WriteString("(none found)\n")
	} else {
		report.WriteString(own)
	}
	report.WriteString("\nall the other goroutines:\n\n")
	report.WriteString(others)
	return report.String()
}

// splitOperationStacks splits a goroutine profile (debug=1: its stacks, apart by an empty line)
// into the stacks that run an operation and the rest, both without the profile's header.
func splitOperationStacks(dump string) (own, others string) {
	if strings.HasPrefix(dump, "goroutine profile:") {
		_, dump, _ = strings.Cut(dump, "\n")
	}
	var ownStacks, otherStacks []string
	for _, stack := range strings.Split(dump, "\n\n") {
		stack = strings.TrimSpace(stack)
		if stack == "" {
			continue
		}
		if containsAny(stack, operationFrames) {
			ownStacks = append(ownStacks, stack)
		} else {
			otherStacks = append(otherStacks, stack)
		}
	}
	join := func(stacks []string) string {
		if len(stacks) == 0 {
			return ""
		}
		return strings.Join(stacks, "\n\n") + "\n"
	}
	return join(ownStacks), join(otherStacks)
}

func containsAny(text string, parts []string) bool {
	for _, part := range parts {
		if strings.Contains(text, part) {
			return true
		}
	}
	return false
}

// writeHangReport writes report as crash_reports/<time>-hang/go.log in workingPath, as libbox
// archives a crash, and returns the file's path.
func writeHangReport(workingPath string, at time.Time, report string) (string, error) {
	reports := filepath.Join(workingPath, "crash_reports")
	name := at.UTC().Format("2006-01-02T15-04-05") + hangReportSuffix
	directory := filepath.Join(reports, name)
	for i := 1; ; i++ {
		if _, err := os.Stat(directory); os.IsNotExist(err) {
			break
		}
		if i > 100 {
			return "", fmt.Errorf("no free name for %s", name)
		}
		directory = filepath.Join(reports, name+"-"+strconv.Itoa(i))
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(directory, "go.log")
	return path, os.WriteFile(path, []byte(report), 0o644)
}
