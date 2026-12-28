package confenc

import (
	"crypto/ecdh"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/hiddify/secret"
	E "github.com/sagernet/sing/common/exceptions"
)

// Each install has an X25519 key pair of its own. An envelope sealed for its public key opens on that
// device alone, so the public key and the envelope may go through the same channel, unlike the HWID,
// which is a password. Whoever can change the messages can still put their own key in place of the
// receiver's: the key has to be compared another way to rule that out.

// DeviceKeyPrefix starts the text form of a device's public key: it tells the key from an HWID and
// from the app key. After it comes base64url(public key (32) | check (2)), 50 characters in all.
const DeviceKeyPrefix = "hdk_"

const (
	publicKeyLen   = 32
	deviceCheckLen = 2
)

var (
	// ErrBadDeviceKey means a text starts as a device key but is none.
	ErrBadDeviceKey = errors.New("this device key is not complete or has a typo: copy it again")
	// ErrDeviceKeyMode means a device key was given to a mode that only the app key can open.
	ErrDeviceKeyMode = errors.New("a device key works only with the mode open: the app opens the other modes with its own key each time it connects")
)

var deviceKey struct {
	sync.Mutex
	file string
}

// SetDeviceKeyFile sets where this device's private key is kept. Without it there is no device key.
func SetDeviceKeyFile(path string) {
	deviceKey.Lock()
	defer deviceKey.Unlock()
	deviceKey.file = path
}

// DevicePublicKey is this device's public key as text. The key pair is made when there is none.
func DevicePublicKey() (string, error) {
	deviceKey.Lock()
	defer deviceKey.Unlock()
	key, err := readDeviceKey()
	if err != nil {
		return "", err
	}
	if key == nil {
		return makeDeviceKey()
	}
	return formatDeviceKey(key.PublicKey().Bytes()), nil
}

// RenewDeviceKey puts a new key pair in the place of this device's: what was encrypted for the old
// one can not be opened any more.
func RenewDeviceKey() (string, error) {
	deviceKey.Lock()
	defer deviceKey.Unlock()
	return makeDeviceKey()
}

// devicePrivateKeys is this device's private key, none when it was not made yet: then nothing was
// encrypted for it.
func devicePrivateKeys() ([]*ecdh.PrivateKey, error) {
	deviceKey.Lock()
	defer deviceKey.Unlock()
	key, err := readDeviceKey()
	if err != nil || key == nil {
		return nil, err
	}
	return []*ecdh.PrivateKey{key}, nil
}

func readDeviceKey() (*ecdh.PrivateKey, error) {
	if deviceKey.file == "" {
		return nil, nil
	}
	text, err := os.ReadFile(deviceKey.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, E.Cause(err, "read the device key")
	}
	raw, err := secret.DecodeB64(string(text))
	if err != nil {
		return nil, errors.New("the device key file is damaged: make a new device key")
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return nil, errors.New("the device key file is damaged: make a new device key")
	}
	return key, nil
}

func makeDeviceKey() (string, error) {
	if deviceKey.file == "" {
		return "", errors.New("there is no place to keep a device key")
	}
	private, public, err := secret.GenerateKeyPair()
	if err != nil {
		return "", err
	}
	folder := filepath.Dir(deviceKey.file)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", E.Cause(err, "save the device key")
	}
	// written whole and then renamed: a write that is cut short leaves the old key. The temporary
	// file is made readable by its owner alone.
	file, err := os.CreateTemp(folder, "device-*.key")
	if err != nil {
		return "", E.Cause(err, "save the device key")
	}
	_, err = file.WriteString(private + "\n")
	err = errors.Join(err, file.Sync(), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), deviceKey.file)
	}
	if err != nil {
		os.Remove(file.Name())
		return "", E.Cause(err, "save the device key")
	}
	raw, err := secret.DecodeB64(public)
	if err != nil {
		return "", err
	}
	return formatDeviceKey(raw), nil
}

func formatDeviceKey(public []byte) string {
	return DeviceKeyPrefix + encode(append(append([]byte{}, public...), deviceKeyCheck(public)...))
}

func deviceKeyCheck(public []byte) []byte {
	sum := sha256.Sum256(append([]byte("hiddify-device-key-1"), public...))
	return sum[:deviceCheckLen]
}

// recipientKey is the plain public key of key, which may be a device key, and whether it is one. A
// damaged device key is an error: it is never taken for another key.
func recipientKey(key string) (string, bool, error) {
	text, isDevice := strings.CutPrefix(strings.TrimSpace(key), DeviceKeyPrefix)
	if !isDevice {
		return key, false, nil
	}
	raw, err := decodeB64(text)
	if err != nil || len(raw) != publicKeyLen+deviceCheckLen {
		return "", true, ErrBadDeviceKey
	}
	public := raw[:publicKeyLen]
	if string(deviceKeyCheck(public)) != string(raw[publicKeyLen:]) {
		return "", true, ErrBadDeviceKey
	}
	return encode(public), true, nil
}

// checkKey refuses a device key where the config stays encrypted on the device: it is opened there on
// each connection, by an engine that has the app key alone.
func (o Options) checkKey() error {
	if _, isDevice, err := recipientKey(o.PublicKey); err != nil {
		return err
	} else if isDevice {
		return ErrDeviceKeyMode
	}
	return nil
}
