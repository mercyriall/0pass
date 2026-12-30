//go:build touchid && cgo

package touchid

/*
#cgo LDFLAGS: -ltouch -L/usr/lib/swift -framework Foundation -framework Security -framework LocalAuthentication -framework CryptoKit
#include <stdint.h>
extern long touchID(int32_t, const void *, long, void *, long);
*/
import "C"
import (
	"errors"
	"unsafe"
)

func Transform(enroll bool, input []byte) (string, error) {
	if len(input) == 0 || len(input) > 1024*1024 {
		return "", errors.New("invalid Touch ID input")
	}
	var mode C.int32_t
	if enroll {
		mode = 1
	}
	out := make([]byte, len(input)*2+8192)
	defer clear(out)
	n := C.touchID(mode, unsafe.Pointer(&input[0]), C.long(len(input)), unsafe.Pointer(&out[0]), C.long(len(out)))
	if n < 0 {
		return "", errors.New("Touch ID unavailable. Check fingerprint settings")
	}
	if n == 0 {
		return "", errors.New("Touch ID cancelled or failed")
	}
	return string(out[:n]), nil
}

const Supported = true

func Available() bool { return C.touchID(2, nil, 0, nil, 0) == 1 }
