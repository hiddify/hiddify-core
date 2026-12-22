package db

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/syndtr/goleveldb/leveldb"
	lerrors "github.com/syndtr/goleveldb/leveldb/errors"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/util"
	tmdb "github.com/tendermint/tm-db"
)

// logger writes the store's messages: the standard logger until the core sets its own
// (SetLogger). The standard logger writes to stdout, which Android and iOS discard.
var logger atomic.Pointer[func(format string, args ...any)]

// SetLogger sends the store's messages to logf (the core's log).
func SetLogger(logf func(format string, args ...any)) {
	logger.Store(&logf)
}

func logf(format string, args ...any) {
	if f := logger.Load(); f != nil {
		(*f)(format, args...)
		return
	}
	log.Printf(format, args...)
}

// openStore opens a store (tmdb.NewGoLevelDBWithOpts); a variable for the tests.
var openStore = tmdb.NewGoLevelDBWithOpts

// getDB initializes the database with retry logic. If it fails after 100 attempts, it returns nil
// and the last error. A panic in the store (goleveldb panics on some damaged files) is returned as
// an error with its stack, and logged: it was a nil store with a nil error, and every caller
// reported "failed to open database X, error: <nil>" with the cause only on stdout.
func getDB(name string, readOnly bool) (db tmdb.DB, err error) {
	// Check if the database file exists; if not, set to readOnly
	dbPath := "data/" + name + ".db"
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		readOnly = false
	}
	const retryAttempts = 100
	const retryDelay = 50 * time.Millisecond

	defer func() {
		if r := recover(); r != nil {
			db = nil
			err = fmt.Errorf("open the database %s: panic: %v\n%s", name, r, debug.Stack())
			logf("%v", err)
		}
	}()
	repaired := false
	for i := 0; i < retryAttempts; i++ {
		// Set readOnly to true for the first 80 attempts
		db, err = openStore(name, "./data", storeOptions(readOnly && i < 80))
		if err == nil {
			return db, nil
		}
		// A store left without its manifest (the process killed while the store was first
		// written) fails every open the same way, and with it every setup that reads the gRPC
		// certificate (hiddify-app#2707): waiting does not help, it is repaired once.
		if !repaired && lerrors.IsCorrupted(err) {
			repaired = true
			if rerr := repairDB(dbPath); rerr != nil {
				logf("Failed to repair the database %s: %v", name, rerr)
			}
			continue
		}
		logf("Failed attempt %d to initialize the database: %v", i, err)
		time.Sleep(retryDelay)
	}
	return nil, err
}

// storeOptions are the options of a store opened for one call and closed again: another process
// (the app's core and the VPN's) opens the same store, and the lock is held while it is open.
//
// What goleveldb sets aside for a long-lived database is paid at each open then: two 4 MiB
// write buffers when it is written, one when it is read, a block cache and a buffer pool
// that no later read uses. A settings write took 8 MiB, and the iOS packet tunnel, which
// iOS ends at 50 MB, was ended while it changed the settings. The stores hold a few small
// items: a write buffer of 64 KiB holds them, and a bigger item makes it grow.
func storeOptions(readOnly bool) *opt.Options {
	return &opt.Options{
		ReadOnly:          readOnly,
		WriteBuffer:       64 * opt.KiB,
		BlockCacher:       opt.NoCacher,
		DisableBufferPool: true,
	}
}

// closeAfterWrite compacts the store before it closes it.
//
// An open that may write turns the previous journal into a new table and starts a compaction
// of the tables in the background. Closed right after one write, the store stopped that
// compaction each time: the tables were never merged and grew by one at each write, and each
// open after them started a compaction that read all of them again, more memory at each write.
// Compacting here merges them into one table and empties the journal, so the next open finds
// nothing to turn into a table. A store that has many tables from before is merged at its
// first write.
func closeAfterWrite(db tmdb.DB, name string) {
	if store, ok := db.(*tmdb.GoLevelDB); ok {
		// the items are written in the journal already: a failed compaction loses none of them
		if err := store.DB().CompactRange(util.Range{}); err != nil {
			logf("Failed to compact the database %s: %v", name, err)
		}
	}
	db.Close()
}

// repairDB rebuilds the manifest of the store at path from its tables and journals, which keeps
// what they hold. A store that cannot be rebuilt is moved aside, so that a new, empty one is made
// in its place: its items are lost, but every later use works again.
//
// The open that reported the corruption held the store's lock, so no other open was writing it
// then; the repair takes the lock again, and fails without changing anything when an open of
// another process holds it now.
func repairDB(path string) error {
	ldb, err := leveldb.RecoverFile(path, nil)
	if err == nil {
		return ldb.Close()
	}
	if !lerrors.IsCorrupted(err) {
		return err
	}
	aside := fmt.Sprintf("%s.corrupt-%d", path, time.Now().UnixNano())
	if rerr := os.Rename(path, aside); rerr != nil {
		return fmt.Errorf("%w; move it aside: %w", err, rerr)
	}
	logf("Moved the database %s aside to %s, it could not be repaired: %v", path, aside, err)
	return nil
}

// GetTable returns a new Table instance for the generic type T, ensuring the struct has an "Id" field.
func GetTable[T any]() *Table[T] {
	var t T
	typeName := reflect.TypeOf(t).Name()
	if !hasIdField(t) {
		panic(fmt.Sprintf("Table %s must have a field named 'Id'", typeName))
	}
	return &Table[T]{name: typeName}
}

// hasIdField checks if the struct has a field named "Id".
func hasIdField[T any](t T) bool {
	val := reflect.Indirect(reflect.ValueOf(t))

	if val.Kind() != reflect.Struct {
		return false
	}

	return val.FieldByName("Id").IsValid()
}

// getIdBytes converts an ID to its byte representation for storage in the database.
func getIdBytes(id any) []byte {
	res, err := SerializeKey(id)
	if err != nil {
		return nil
	}
	return res
}

// 	if id == nil {
// 		return nil
// 	}

// 	var buf bytes.Buffer
// 	switch v := id.(type) {
// 	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
// 		if err := binary.Write(&buf, binary.BigEndian, v); err == nil {
// 			return buf.Bytes()
// 		}
// 	case string:
// 		return []byte(v)
// 	case []byte:
// 		return v
// 	default:
// 		return []byte(fmt.Sprint(v))
// 	}
// 	return nil
// }

// getId retrieves the "Id" field from the struct T.
func getId[T any](t T) any {
	val := reflect.Indirect(reflect.ValueOf(t))

	if val.Kind() != reflect.Struct {
		return nil
	}

	field := val.FieldByName("Id")
	if field.IsValid() {
		return field.Interface()
	}
	return nil
}

// Table represents a database table for generic type T.
type Table[T any] struct {
	name string
}

// All retrieves all entries from the database and unmarshals them into a slice of T.
func (tbl *Table[T]) All() ([]*T, error) {
	db, err := getDB(tbl.name, true)
	if db == nil {
		return nil, fmt.Errorf("failed to open database %s, error: %w", tbl.name, err)
	}
	defer db.Close()

	var items []*T
	iter, err := db.Iterator(nil, nil)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	for ; iter.Valid(); iter.Next() {

		item, err := Deserialize[T](iter.Value())
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func Serialize(data any) ([]byte, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	err := enc.Encode(data)
	return buf.Bytes(), err

	// return json.Marshal(data)
}

func SerializeKey(data any) ([]byte, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	err := enc.Encode(data)
	return buf.Bytes(), err
}

func Deserialize[T any](data []byte) (*T, error) {
	var obj T
	buf := bytes.NewBuffer(data)
	dec := gob.NewDecoder(buf)
	err := dec.Decode(&obj)
	return &obj, err

	// return &obj, json.Unmarshal(data, &obj)
}

// UpdateInsert inserts or updates multiple items in the database.
func (tbl *Table[T]) UpdateInsert(items ...*T) error {
	db, err := getDB(tbl.name, false)
	if db == nil {
		return fmt.Errorf("failed to open database %s, error: %w", tbl.name, err)
	}
	defer closeAfterWrite(db, tbl.name)

	for _, item := range items {
		// b, err := json.Marshal(item)
		b, err := Serialize(item)
		if err != nil {
			return err
		}
		if err := db.Set(getIdBytes(getId(item)), b); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes entries by their IDs.
func (tbl *Table[T]) Delete(ids ...any) error {
	db, err := getDB(tbl.name, false)
	if db == nil {
		return fmt.Errorf("failed to open database %s, error: %w", tbl.name, err)
	}
	defer closeAfterWrite(db, tbl.name)

	for _, id := range ids {
		if err := db.Delete(getIdBytes(id)); err != nil {
			return err
		}
	}
	return nil
}

// ErrNotFound is the error of Get when no item has the id, and ErrInvalidValue when the stored
// item cannot be read back. Any other error of Get is the store's (it could not be opened or
// read): the item may well be there.
var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidValue = errors.New("invalid stored value")
)

// Get retrieves a single item by its ID.
func (tbl *Table[T]) Get(id any) (*T, error) {
	db, err := getDB(tbl.name, true)
	if db == nil {
		return nil, fmt.Errorf("failed to open database %s, error: %w", tbl.name, err)
	}
	defer db.Close()

	b, err := db.Get(getIdBytes(id))
	if err != nil {
		return nil, err
	}
	if b == nil { // what the store answers for a missing key
		return nil, fmt.Errorf("%s %v: %w", tbl.name, id, ErrNotFound)
	}
	item, err := Deserialize[T](b)
	if err != nil {
		return nil, fmt.Errorf("%s %v: %w: %w", tbl.name, id, ErrInvalidValue, err)
	}
	return item, nil
}
