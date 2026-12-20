package db

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
)

// tables is the number of live tables of the store of testItem, and how many of them are in
// level 0, where every open's compaction reads them all. A merged table is deleted at the next
// open, so the files on disk are not counted.
func tables(t *testing.T) (all, level0 int) {
	t.Helper()
	ldb, err := leveldb.OpenFile(filepath.Join("data", "testItem.db"), &opt.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer ldb.Close()
	for level := 0; level < 7; level++ {
		v, err := ldb.GetProperty(fmt.Sprintf("leveldb.num-files-at-level%d", level))
		if err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			t.Fatal(err)
		}
		all += n
		if level == 0 {
			level0 = n
		}
	}
	return all, level0
}

// The store is opened and closed for each call. Each write left one more table, since the close
// stopped the compaction that the open started, and each open then read every table again: the
// iOS packet tunnel was ended for its memory while it changed the settings.
func TestWritesDoNotPileUpTables(t *testing.T) {
	t.Chdir(t.TempDir())
	tbl := GetTable[testItem]()
	value := strings.Repeat("x", 20_000) // about the size of the app's settings
	for i := 0; i < 50; i++ {
		if err := tbl.UpdateInsert(&testItem{Id: "settings", Value: value + string(rune('a'+i%26))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tbl.Delete("gone"); err != nil {
		t.Fatal(err)
	}
	if all, level0 := tables(t); all > 2 || level0 > 0 {
		t.Fatalf("%d tables (%d in level 0) after 50 writes, want at most 2, none in level 0", all, level0)
	}
	item, err := tbl.Get("settings")
	if err != nil {
		t.Fatal(err)
	}
	if want := value + string(rune('a'+49%26)); item.Value != want {
		t.Fatalf("Get returned an older value")
	}
}

// A store that piled up tables before is merged at its first write, and keeps what it held.
func TestWriteMergesTablesLeftBefore(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join("data", "testItem.db")
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	// how the old code left a store: opened, written once and closed before the compaction
	// ended, again and again (here no compaction starts, so the pile is the same each run)
	noCompaction := &opt.Options{CompactionL0Trigger: 1000, WriteL0SlowdownTrigger: 1000, WriteL0PauseTrigger: 1000}
	for i := 0; i < 30; i++ {
		ldb, err := leveldb.OpenFile(path, noCompaction)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Serialize(&testItem{Id: "k", Value: string(rune('a' + i%26))})
		if err != nil {
			t.Fatal(err)
		}
		if err := ldb.Put(getIdBytes("k"), b, nil); err != nil {
			t.Fatal(err)
		}
		ldb.Close()
	}
	if _, level0 := tables(t); level0 < 29 {
		t.Fatalf("the old way left %d tables in level 0, the test needs a pile of them", level0)
	}
	if err := GetTable[testItem]().UpdateInsert(&testItem{Id: "k2", Value: "v2"}); err != nil {
		t.Fatal(err)
	}
	if all, level0 := tables(t); all > 2 || level0 > 0 {
		t.Fatalf("%d tables (%d in level 0) after the first write, want them merged", all, level0)
	}
	item, err := GetTable[testItem]().Get("k")
	if err != nil {
		t.Fatal(err)
	}
	if want := string(rune('a' + 29%26)); item.Value != want {
		t.Fatalf("Get(k) = %q, want %q", item.Value, want)
	}
}

// A write and a read of a few small items take what they hold, not the buffers of a long-lived
// database: 8 MiB a write and 4 MiB a read before.
func TestWriteAndReadAllocateLittle(t *testing.T) {
	t.Chdir(t.TempDir())
	tbl := GetTable[testItem]()
	value := strings.Repeat("x", 20_000)
	allocated := func(f func()) float64 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		const n = 20
		for i := 0; i < n; i++ {
			f()
		}
		runtime.ReadMemStats(&after)
		return float64(after.TotalAlloc-before.TotalAlloc) / n
	}
	write := func() {
		if err := tbl.UpdateInsert(&testItem{Id: "settings", Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 100; i++ {
		write()
	}
	if got := allocated(write); got > 1<<20 {
		t.Errorf("a write after 100 others allocated %.2f MiB, want under 1 MiB", got/(1<<20))
	}
	if got := allocated(func() {
		if _, err := tbl.Get("settings"); err != nil {
			t.Fatal(err)
		}
	}); got > 512<<10 {
		t.Errorf("a read allocated %.2f MiB, want under 0.5 MiB", got/(1<<20))
	}
}
