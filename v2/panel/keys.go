package panel

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/sagernet/bbolt"
)

// The keys everything that people are given is made of: their links and passwords for each server, the key of the share
// page and the authority of IKEv2. The app's core makes them once and the app sends them with the settings, as it does the
// users: the VPN's core may be another program with a store of its own (the service of a desktop), and with keys of its own
// every link stopped working as the user changed between the VPN and the proxy mode.
const (
	secretKey        = "secret"
	vlessKey         = "vless"
	hysteria2Cert    = "hysteria2"
	hysteria2CertKey = "hysteria2-key"
	pageCert         = "page"
	pageCertKey      = "page-key"
	caKey            = "ca-key"
	caMade           = "ca-made" // Unix time
)

var (
	sharedKeys = []string{secretKey, vlessKey, hysteria2Cert, hysteria2CertKey, pageCertKey}
	ikev2Keys  = []string{caKey, caMade}
)

// makeKeys makes the keys that are missing.
func makeKeys(bucket *bbolt.Bucket, ikev2 bool) error {
	has := func(name string) bool { return len(bucket.Get([]byte(name))) > 0 }
	put := func(name string, value []byte) error { return bucket.Put([]byte(name), value) }
	for _, name := range []string{secretKey, vlessKey} {
		if has(name) {
			continue
		}
		value := make([]byte, 32)
		if _, err := rand.Read(value); err != nil {
			return err
		}
		if err := put(name, value); err != nil {
			return err
		}
	}
	if !has(hysteria2Cert) || !has(hysteria2CertKey) {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return err
		}
		cert, private, err := issue(certificate{name: "Hiddify", hosts: []string{"hiddify.panel"}, years: 10, key: key})
		if err != nil {
			return err
		}
		if err := errors.Join(put(hysteria2Cert, []byte(cert)), put(hysteria2CertKey, []byte(private))); err != nil {
			return err
		}
	}
	if !has(pageCertKey) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		private, err := encodeKey(key)
		if err != nil {
			return err
		}
		if err := put(pageCertKey, []byte(private)); err != nil {
			return err
		}
	}
	if !ikev2 {
		return nil
	}
	if !has(caKey) {
		// RSA: the IKEv2 clients built into the systems all take it
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return err
		}
		private, err := encodeKey(key)
		if err != nil {
			return err
		}
		if err := put(caKey, []byte(private)); err != nil {
			return err
		}
	}
	if !has(caMade) {
		return put(caMade, strconv.AppendInt(nil, time.Now().Unix(), 10))
	}
	return nil
}

// Keys are the keys for another core, as one text; those of IKEv2 only with ikev2. They are as secret as the passwords.
func Keys(ikev2 bool) (string, error) {
	names := sharedKeys
	if ikev2 {
		names = append(append([]string{}, names...), ikev2Keys...)
	}
	values := make(map[string][]byte, len(names))
	collect := func(bucket *bbolt.Bucket) bool {
		for _, name := range names {
			value := bucket.Get([]byte(name))
			if len(value) == 0 {
				return false
			}
			values[name] = bytes.Clone(value)
		}
		return true
	}
	complete := false
	if err := read(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(certsBucket)
		complete = bucket != nil && collect(bucket)
		return nil
	}); err != nil {
		return "", err
	}
	if !complete {
		if err := open(func(tx *bbolt.Tx) error {
			bucket := tx.Bucket(certsBucket)
			if err := makeKeys(bucket, ikev2); err != nil {
				return err
			}
			if !collect(bucket) {
				return errors.New("panel: a key is missing")
			}
			return nil
		}); err != nil {
			return "", err
		}
	}
	content, err := json.Marshal(values)
	return base64.StdEncoding.EncodeToString(content), err
}

// UseKeys puts the keys of the app's core in place of this one's.
func UseKeys(text string) error {
	content, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return fmt.Errorf("panel: the keys: %w", err)
	}
	var values map[string][]byte
	if err := json.Unmarshal(content, &values); err != nil {
		return fmt.Errorf("panel: the keys: %w", err)
	}
	if err := checkKeys(values); err != nil {
		return err
	}
	changed := true
	if err := read(func(tx *bbolt.Tx) error {
		if bucket := tx.Bucket(certsBucket); bucket != nil {
			changed = false
			for name, value := range values {
				changed = changed || !bytes.Equal(bucket.Get([]byte(name)), value)
			}
		}
		return nil
	}); err != nil || !changed {
		return err
	}
	return open(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(certsBucket)
		if !bytes.Equal(bucket.Get([]byte(pageCertKey)), values[pageCertKey]) {
			if err := bucket.Delete([]byte(pageCert)); err != nil { // of the other key
				return err
			}
		}
		for name, value := range values {
			if err := bucket.Put([]byte(name), value); err != nil {
				return err
			}
		}
		return nil
	})
}

// checkKeys refuses keys that no server could start with, before they take the place of ones that work.
func checkKeys(values map[string][]byte) error {
	names := sharedKeys
	if _, ikev2 := values[caKey]; ikev2 {
		names = append(append([]string{}, names...), ikev2Keys...)
	}
	if len(values) != len(names) {
		return errors.New("panel: the keys are not complete")
	}
	for _, name := range names {
		value := values[name]
		var err error
		switch name {
		case secretKey:
			if len(value) != 32 {
				err = errors.New("wrong length")
			}
		case vlessKey:
			_, err = ecdh.X25519().NewPrivateKey(value)
		case hysteria2Cert:
			_, err = parse(string(value))
		case caMade:
			_, err = strconv.ParseInt(string(value), 10, 64)
		default:
			_, err = parseKey(string(value))
		}
		if err != nil {
			return fmt.Errorf("panel: the key %s: %w", name, err)
		}
	}
	return nil
}
