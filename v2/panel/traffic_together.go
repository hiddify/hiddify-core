package panel

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"strings"

	"github.com/sagernet/bbolt"
)

// The VPN's core may be another program than the app's, with a store of its own (keys.go), and each counts what went through
// it. The app's core has the whole count: it adds what another one counted since the last time, and remembers how far that
// was. So a count goes on as the user changes between the modes, is there while the other core is not, and a reset is the
// app's core's alone: the other one only ever counts on.

var (
	// seenBucket has how much of another store's count is in this one's, by store and user
	seenBucket = []byte("seen")
	storeKey   = []byte("id")
	aboutStore = []byte("store")
)

func encodeTraffic(traffic Traffic) []byte {
	value := binary.BigEndian.AppendUint64(nil, uint64(traffic.Upload))
	return binary.BigEndian.AppendUint64(value, uint64(traffic.Download))
}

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
	// what is new, in users that are here: a deleted one stays away
	news := func(tx *bbolt.Tx) map[string]Traffic {
		users, seen := tx.Bucket(usersBucket), tx.Bucket(seenBucket)
		result := make(map[string]Traffic)
		for id, count := range counted {
			if users == nil || users.Get([]byte(id)) == nil {
				continue
			}
			var before Traffic
			if seen != nil {
				before = decodeTraffic(seen.Get(seenKey(store, id)))
			}
			more := Traffic{max(0, count.Upload-before.Upload), max(0, count.Download-before.Download)}
			if more != (Traffic{}) {
				result[id] = more
			}
		}
		return result
	}
	var found bool
	if err := read(func(tx *bbolt.Tx) error { found = len(news(tx)) > 0; return nil }); err != nil || !found {
		return err
	}
	return open(func(tx *bbolt.Tx) error {
		seen, err := tx.CreateBucketIfNotExists(seenBucket)
		if err != nil {
			return err
		}
		traffic := tx.Bucket(trafficBucket)
		for id, more := range news(tx) {
			for _, add := range []struct {
				bucket *bbolt.Bucket
				key    []byte
			}{{traffic, []byte(id)}, {seen, seenKey(store, id)}} {
				total := decodeTraffic(add.bucket.Get(add.key))
				if err := add.bucket.Put(add.key, encodeTraffic(Traffic{total.Upload + more.Upload, total.Download + more.Download})); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// forgetSeen removes what is known of the user in other stores.
func forgetSeen(tx *bbolt.Tx, id string) error {
	bucket := tx.Bucket(seenBucket)
	if bucket == nil {
		return nil
	}
	var keys [][]byte
	if err := bucket.ForEach(func(key, _ []byte) error {
		if strings.HasSuffix(string(key), "/"+id) {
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
	return nil
}
