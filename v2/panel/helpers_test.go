package panel

import (
	"crypto/tls"
	"net/http"

	"github.com/sagernet/bbolt"
)

func clientWith(config *tls.Config) *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: config}}
}

func readKey(name string, to *string) error {
	return read(func(tx *bbolt.Tx) error {
		*to = string(tx.Bucket(certsBucket).Get([]byte(name)))
		return nil
	})
}
