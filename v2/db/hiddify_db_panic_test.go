package db

import (
	"fmt"
	"strings"
	"testing"

	"github.com/syndtr/goleveldb/leveldb/opt"
	tmdb "github.com/tendermint/tm-db"
)

// A panic in the store came back as a nil store with a nil error: callers reported "failed to
// open database X, error: <nil>", and the panic went to stdout only. It is an error now, with the
// panic and its stack, and it is logged through the core's logger.
func TestGetReportsAPanicOfTheStore(t *testing.T) {
	t.Chdir(t.TempDir())
	previous := openStore
	openStore = func(string, string, *opt.Options) (*tmdb.GoLevelDB, error) {
		panic("damaged journal")
	}
	t.Cleanup(func() { openStore = previous })
	var logged []string
	SetLogger(func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) })
	t.Cleanup(func() { logger.Store(nil) })

	_, err := GetTable[testItem]().Get("k")
	if err == nil {
		t.Fatal("a panic of the store gave no error")
	}
	if !strings.Contains(err.Error(), "panic: damaged journal") || !strings.Contains(err.Error(), "goroutine") {
		t.Fatalf("the error does not say what panicked, with its stack: %v", err)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "damaged journal") {
		t.Fatalf("the panic was not logged through the logger: %q", logged)
	}
}
