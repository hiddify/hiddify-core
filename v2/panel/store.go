// Package panel is the small panel: users of this device's proxy servers on the local network.
// It keeps them, their traffic and the servers' certificates in data/panel.db.
package panel

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/bbolt"
	bolterrors "github.com/sagernet/bbolt/errors"
)

// User is one account of the panel: the same name and password for every server.
type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// Traffic is the bytes a user sent (Upload) and received (Download).
type Traffic struct {
	Upload   int64
	Download int64
}

// ErrNoUser is the error of saving a user that was deleted meanwhile.
var ErrNoUser = errors.New("panel: no such user")

var (
	usersBucket   = []byte("users")
	trafficBucket = []byte("traffic") // by user ID
	certsBucket   = []byte("certs")

	// path is relative to the core's working directory, as every store of the core is
	path = "data/panel.db"
	// access has one open at a time in this process: the file lock keeps other processes out, and
	// the store is closed after each call so that they get their turn
	access sync.Mutex
)

// openStore opens the store. One that is damaged is put aside and a new one made: it would else keep the VPN from starting
// for good, in a service whose folder the user can not even see. The app's core sends the users and keys again.
func openStore() (*bbolt.DB, error) {
	try := func() (*bbolt.DB, error) { return bbolt.Open(path, 0o600, &bbolt.Options{Timeout: 5 * time.Second}) }
	store, err := try()
	if errors.Is(err, bolterrors.ErrInvalid) || errors.Is(err, bolterrors.ErrChecksum) || errors.Is(err, bolterrors.ErrVersionMismatch) {
		if renamed := os.Rename(path, path+".damaged"); renamed == nil {
			store, err = try()
		}
	}
	if err != nil {
		return nil, fmt.Errorf("panel: open %s: %w", path, err)
	}
	return store, nil
}

func open(run func(tx *bbolt.Tx) error) error {
	access.Lock()
	defer access.Unlock()
	if err := os.MkdirAll("data", 0o700); err != nil {
		return err
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	return store.Update(func(tx *bbolt.Tx) error {
		for _, name := range [][]byte{usersBucket, trafficBucket, certsBucket} {
			if _, err := tx.CreateBucketIfNotExists(name); err != nil {
				return err
			}
		}
		return run(tx)
	})
}

// read is open for a look: it writes nothing, as the app asks every few seconds. A bucket is nil as long as nothing was
// saved.
func read(run func(tx *bbolt.Tx) error) error {
	access.Lock()
	defer access.Unlock()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	defer store.Close()
	return store.View(run)
}

func readUsers(tx *bbolt.Tx) ([]User, error) {
	var users []User
	bucket := tx.Bucket(usersBucket)
	if bucket == nil {
		return nil, nil
	}
	err := bucket.ForEach(func(_, value []byte) error {
		var user User
		if err := json.Unmarshal(value, &user); err != nil {
			return err
		}
		users = append(users, user)
		return nil
	})
	sort.Slice(users, func(i, j int) bool { return users[i].Name < users[j].Name })
	return users, err
}

// Users lists the users by name.
func Users() (users []User, err error) {
	err = read(func(tx *bbolt.Tx) error {
		users, err = readUsers(tx)
		return err
	})
	return users, err
}

// Validate says why the users can not be served. A Hysteria2 client sends its password only, so
// passwords name the users and have to differ, as the names do.
func Validate(users []User) error {
	names := make(map[string]bool, len(users))
	passwords := make(map[string]bool, len(users))
	for _, user := range users {
		switch {
		case user.Name == "" || user.Password == "":
			return errors.New("panel: a user needs a name and a password")
		case weak(user):
			return fmt.Errorf("panel: the password of %q is weak: use at least %d characters, not only a few different ones, and not the name", user.Name, minPassword)
		case strings.EqualFold(user.Name, ReservedName):
			return fmt.Errorf("panel: the name %q is taken by the shared password", user.Name)
		case strings.ContainsAny(user.Name, ":@/ \t\r\n"):
			return fmt.Errorf("panel: the name %q has a space or one of : @ /", user.Name)
		case len(user.Name) > 64 || len(user.Password) > 128:
			return errors.New("panel: the name or the password is too long")
		case names[user.Name]:
			return fmt.Errorf("panel: two users are named %q", user.Name)
		case passwords[user.Password]:
			return errors.New("panel: two users have the same password")
		}
		names[user.Name] = true
		passwords[user.Password] = true
	}
	return nil
}

// Save adds the user (with an empty ID) or changes it, and returns all users.
func Save(user User) (users []User, err error) {
	err = open(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(usersBucket)
		if user.ID == "" {
			id := make([]byte, 8)
			if _, err := rand.Read(id); err != nil {
				return err
			}
			user.ID = hex.EncodeToString(id)
		} else if bucket.Get([]byte(user.ID)) == nil {
			return ErrNoUser
		}
		value, err := json.Marshal(user)
		if err != nil {
			return err
		}
		if err := bucket.Put([]byte(user.ID), value); err != nil {
			return err
		}
		if users, err = readUsers(tx); err != nil {
			return err
		}
		return Validate(users) // an error rolls the change back
	})
	if err != nil {
		return nil, err
	}
	return users, nil
}

// Delete removes the user and its traffic, and returns the users left.
func Delete(id string) (users []User, err error) {
	flushAccess.Lock()
	defer flushAccess.Unlock()
	defer forget(id) // else what is still counted would bring the traffic back
	err = open(func(tx *bbolt.Tx) error {
		if err := tx.Bucket(usersBucket).Delete([]byte(id)); err != nil {
			return err
		}
		if err := tx.Bucket(trafficBucket).Delete([]byte(id)); err != nil {
			return err
		}
		if err := forgetSeen(tx, id); err != nil {
			return err
		}
		users, err = readUsers(tx)
		return err
	})
	return users, err
}

func decodeTraffic(value []byte) Traffic {
	if len(value) != 16 {
		return Traffic{}
	}
	return Traffic{
		Upload:   int64(binary.BigEndian.Uint64(value)),
		Download: int64(binary.BigEndian.Uint64(value[8:])),
	}
}

func addTraffic(add map[string]Traffic) error {
	return open(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(trafficBucket)
		for id, more := range add {
			total := decodeTraffic(bucket.Get([]byte(id)))
			if err := bucket.Put([]byte(id), encodeTraffic(Traffic{total.Upload + more.Upload, total.Download + more.Download})); err != nil {
				return err
			}
		}
		return nil
	})
}

func storedTraffic() (map[string]Traffic, error) {
	traffic := make(map[string]Traffic)
	err := read(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(trafficBucket)
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(id, value []byte) error {
			traffic[string(id)] = decodeTraffic(value)
			return nil
		})
	})
	return traffic, err
}

// minPassword is the shortest password a user may have. A client can try one password after another:
// nothing slows it down.
const minPassword = 12

func weak(user User) bool {
	different := make(map[rune]bool)
	for _, r := range user.Password {
		different[r] = true
	}
	return len(user.Password) < minPassword || len(different) < 5 ||
		// a shorter name is in many a good password by chance
		len(user.Name) > 3 && strings.Contains(strings.ToLower(user.Password), strings.ToLower(user.Name))
}

// ReservedName is the user of the one password everyone may share (the LAN sharing secret).
const ReservedName = "hiddify"
