//go:build linux || darwin || freebsd || netbsd || openbsd

package admin

import (
	"os"
	"syscall"
)

func statPath(p string) (os.FileInfo, error) { return os.Stat(p) }

// diskUsage returns free (available to unprivileged users) and total bytes.
func diskUsage(path string) (free, total uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bsize := uint64(st.Bsize) //nolint:unconvert // Bsize type differs per OS
	return uint64(st.Bavail) * bsize, uint64(st.Blocks) * bsize, nil
}
