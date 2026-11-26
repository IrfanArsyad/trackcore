//go:build !(linux || darwin || freebsd || netbsd || openbsd)

package admin

import (
	"errors"
	"os"
)

func statPath(p string) (os.FileInfo, error) { return os.Stat(p) }

func diskUsage(string) (free, total uint64, err error) {
	return 0, 0, errors.New("disk usage not supported on this platform")
}
