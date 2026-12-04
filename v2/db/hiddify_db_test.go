package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testItem struct {
	Id    string
	Value string
}

// storeWith writes one item to a new store in a temporary working directory and returns the
// store's path.
func storeWith(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := GetTable[testItem]().UpdateInsert(&testItem{Id: "k", Value: "v"}); err != nil {
		t.Fatalf("UpdateInsert: %v", err)
	}
	return filepath.Join("data", "testItem.db")
}

// A store whose CURRENT file is missing (the process killed while the store was first written)
// failed every open with "database entry point either missing or corrupted", and the app's core
// setup with it (hiddify-app#2707). It is rebuilt, and keeps what it held.
func TestGetRepairsStoreWithoutManifest(t *testing.T) {
	path := storeWith(t)
	if err := os.Remove(filepath.Join(path, "CURRENT")); err != nil {
		t.Fatal(err)
	}

	item, err := GetTable[testItem]().Get("k")
	if err != nil {
		t.Fatalf("Get after the manifest was lost: %v", err)
	}
	if item.Value != "v" {
		t.Fatalf("Get = %q, want %q", item.Value, "v")
	}
	if err := GetTable[testItem]().UpdateInsert(&testItem{Id: "k2", Value: "v2"}); err != nil {
		t.Fatalf("UpdateInsert after the repair: %v", err)
	}
}

// A store whose files are all garbage as well is rebuilt empty: what it held is lost, but it works.
func TestGetRepairsStoreWithGarbageFiles(t *testing.T) {
	path := storeWith(t)
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".ldb") || strings.HasSuffix(e.Name(), ".log") && e.Name() != "LOG" || strings.HasPrefix(e.Name(), "MANIFEST") {
			if err := os.WriteFile(filepath.Join(path, e.Name()), []byte("garbage garbage garbage garbage"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Remove(filepath.Join(path, "CURRENT")); err != nil {
		t.Fatal(err)
	}

	table := GetTable[testItem]()
	if _, err := table.Get("k"); err != nil && !strings.Contains(err.Error(), ErrNotFound.Error()) {
		t.Fatalf("Get after the store was ruined: %v", err)
	}
	if err := table.UpdateInsert(&testItem{Id: "k", Value: "new"}); err != nil {
		t.Fatalf("UpdateInsert after the repair: %v", err)
	}
	item, err := table.Get("k")
	if err != nil || item.Value != "new" {
		t.Fatalf("Get = %v, %v; want new", item, err)
	}
}
