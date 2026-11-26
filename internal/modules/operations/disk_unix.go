//go:build unix

package operations

import (
	"os"
	"syscall"
)

// statFS returns free (available to unprivileged users) and total bytes.
func statFS(path string) (free, total uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize)                                     //nolint:gosec,unconvert // block size is positive; type differs per OS
	return uint64(st.Bavail) * bs, uint64(st.Blocks) * bs, nil //nolint:unconvert // field types differ per OS
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
