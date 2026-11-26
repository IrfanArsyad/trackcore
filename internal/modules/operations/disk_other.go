//go:build !unix

package operations

import (
	"errors"
	"os"
)

// statFS is unsupported on this platform; disk gauges are omitted.
func statFS(string) (free, total uint64, err error) {
	return 0, 0, errors.New("statfs not supported on this platform")
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
