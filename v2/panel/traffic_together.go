package panel

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/sagernet/bbolt"
)

// The VPN's core may be another program than the app's, with a store of its own (keys.go), and each counts what went through
// it. The app's core has the whole count: it adds what another one counted since the last time, and remembers how far that
// was. So a count goes on as the user changes between the modes, is there while the other core is not, and a reset is the
// app's core's alone: the other one only ever counts on.

var (
	// resetBucket has how many times a user's count was set to zero. What another store counted until the first look after
	// that is from before it, or can not be told from that: the app looks as a connection starts and ends.
	resetBucket = []byte("reset")
	// seenBucket has how much of another store's count is in this one's, by store and user
	seenBucket = []byte("seen")
	storeKey   = []byte("id")
	aboutStore = []byte("store")
)

func encodeTraffic(traffic Traffic) []byte {
	value := binary.BigEndian.AppendUint64(nil, uint64(traffic.Upload))
	return binary.BigEndian.AppendUint64(value, uint64(traffic.Download))
}

// markReset notes that the user's count was set to zero.
func markReset(tx *bbolt.Tx, id string) error {
	bucket, err := tx.CreateBucketIfNotExists(resetBucket)
	if err != nil {
		return err
	}
	return bucket.Put([]byte(id), binary.BigEndian.AppendUint64(nil, resets(tx, id)+1))
}

func resets(tx *bbolt.Tx, id string) uint64 {
	if bucket := tx.Bucket(resetBucket); bucket != nil {
		if value := bucket.Get([]byte(id)); len(value) == 8 {
			return binary.BigEndian.Uint64(value)
		}
	}
	return 0
}

// seenReset is which of the resets was the last when the store was looked at.
func seenReset(tx *bbolt.Tx, store, id string) uint64 { return resets(tx, store+"/"+id) }

func seenKey(store, id string) []byte { return []byte(store + "/" + id) }

// StoreID tells this store from another core's. Two cores that share one have the same.
func StoreID() (id string, err error) {
	if err = read(func(tx *bbolt.Tx) error {
		if bucket := tx.Bucket(aboutStore); bucket != nil {
			id = string(bucket.Get(storeKey))
		}
		return nil
	}); err != nil || id != "" {
		return id, err
	}
	err = open(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists(aboutStore)
		if err != nil {
			return err
		}
		if id = string(bucket.Get(storeKey)); id != "" {
			return nil
		}
		random := make([]byte, 16)
		if _, err := rand.Read(random); err != nil {
			return err
		}
		id = hex.EncodeToString(random)
		return bucket.Put(storeKey, []byte(id))
	})
	return id, err
}

// WrittenTraffic is every user's traffic in the store, with what was counted until now: a core that is killed never comes
// back with less than it told, which would be counted again.
func WrittenTraffic() (map[string]Traffic, error) {
	if err := Flush(); err != nil {
		return nil, err
	}
	return storedTraffic()
}

// MergeTraffic adds to the users' traffic what the core with the other store counted since the last time. counted is its
// whole count by user ID. Its own store, or none, adds nothing.
func MergeTraffic(store string, counted map[string]Traffic) error {
	own, err := StoreID()
	if err != nil || store == "" || store == own {
		return err
	}
	type news struct{ count, more Traffic }
	// what is new, in users that are here: a deleted one stays away
	look := func(tx *bbolt.Tx) map[string]news {
		users, seen := tx.Bucket(usersBucket), tx.Bucket(seenBucket)
		result := make(map[string]news)
		for id, count := range counted {
			if users == nil || users.Get([]byte(id)) == nil {
				continue
			}
			var before Traffic
			if seen != nil {
				before = decodeTraffic(seen.Get(seenKey(store, id)))
			}
			more := Traffic{max(0, count.Upload-before.Upload), max(0, count.Download-before.Download)}
			if resets(tx, id) != seenReset(tx, store, id) {
				result[id] = news{count: count} // from before the reset
			} else if more != (Traffic{}) {
				result[id] = news{Traffic{before.Upload + more.Upload, before.Download + more.Download}, more}
			}
		}
		return result
	}
	var found bool
	if err := read(func(tx *bbolt.Tx) error { found = len(look(tx)) > 0; return nil }); err != nil || !found {
		return err
	}
	return open(func(tx *bbolt.Tx) error {
		seen, err := tx.CreateBucketIfNotExists(seenBucket)
		if err != nil {
			return err
		}
		reset, err := tx.CreateBucketIfNotExists(resetBucket)
		if err != nil {
			return err
		}
		traffic := tx.Bucket(trafficBucket)
		for id, item := range look(tx) {
			if item.more != (Traffic{}) {
				total := decodeTraffic(traffic.Get([]byte(id)))
				if err := traffic.Put([]byte(id), encodeTraffic(Traffic{total.Upload + item.more.Upload, total.Download + item.more.Download})); err != nil {
					return err
				}
			}
			if err := errors.Join(
				seen.Put(seenKey(store, id), encodeTraffic(item.count)),
				reset.Put(seenKey(store, id), binary.BigEndian.AppendUint64(nil, resets(tx, id))),
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// forgetSeen removes what is known of the user in other stores.
func forgetSeen(tx *bbolt.Tx, id string) error {
	for _, name := range [][]byte{seenBucket, resetBucket} {
		bucket := tx.Bucket(name)
		if bucket == nil {
			continue
		}
		var keys [][]byte
		if err := bucket.ForEach(func(key, _ []byte) error {
			if string(key) == id || strings.HasSuffix(string(key), "/"+id) {
				keys = append(keys, append([]byte(nil), key...))
			}
			return nil
		}); err != nil {
			return err
		}
		for _, key := range keys {
			if err := bucket.Delete(key); err != nil {
				return err
			}
		}
	}
	return nil
}
