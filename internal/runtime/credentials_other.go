//go:build !unix

package runtime

import "errors"

// readSecretFile is unavailable off unix: the permission and owner
// checks that make a local secret file safe need unix file modes.
func readSecretFile(string) ([]byte, error) {
	return nil, errors.New("local secret files need a unix host")
}
