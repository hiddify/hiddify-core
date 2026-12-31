package config

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

// The lines of the core's log file tell when they were written: without it 3000 failed lookups of one night
// could not be placed between the evening and the morning (hiddify-app#3198).
func TestLogFileLinesHaveTheirTime(t *testing.T) {
	hiddifyOptions := DefaultHiddifyOptions()
	hiddifyOptions.LogFile = filepath.Join(t.TempDir(), "box.log")
	hiddifyOptions.LogLevel = "warn"
	options := new(option.Options)
	setLog(options, hiddifyOptions)

	factory, err := log.New(log.Options{Context: context.Background(), Options: *options.Log})
	if err != nil {
		t.Fatal(err)
	}
	if err = factory.Start(); err != nil {
		t.Fatal(err)
	}
	factory.NewLogger("dns").Error("exchange failed")
	if err = factory.Close(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(hiddifyOptions.LogFile)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[+-]\d{4} \d{4}-\d\d-\d\d \d\d:\d\d:\d\d ERROR dns: exchange failed\n$`).Match(content) {
		t.Fatalf("no time in %q", content)
	}
}
