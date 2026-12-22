//go:build !unix && !windows

package adminbgservice

import "os"

func writeSecretFile(path string, secret []byte) error {
	return os.WriteFile(path, secret, 0o600)
}

func chownSecret(path, owner string) error {
	return nil
}
