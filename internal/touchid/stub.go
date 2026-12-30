//go:build !darwin || !touchid || !cgo

package touchid

import "errors"

const Supported = false

func Transform(bool, []byte) (string, error) {
	return "", errors.New("Touch ID unavailable in this build")
}

func Available() bool { return false }
