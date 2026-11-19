//go:build !unix

package svcreg

import "errors"

func lockFile(string) (func(), error) {
	return nil, errors.New("svcreg: registry writer needs a unix host")
}
