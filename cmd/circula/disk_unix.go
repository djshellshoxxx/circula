//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// diskSpace returns available bytes for non-privileged users and total bytes
// for the filesystem holding path (walking up to the nearest existing
// directory if path does not exist yet).
func diskSpace(path string) (freeBytes, totalBytes uint64, ok bool) {
	if path == "" {
		return 0, 0, false
	}
	p := path
	for {
		var st syscall.Statfs_t
		if err := syscall.Statfs(p, &st); err == nil {
			if st.Bsize <= 0 {
				return 0, 0, false
			}
			bsize := uint64(st.Bsize) //nolint:gosec // G115: checked > 0 above
			return st.Bavail * bsize, st.Blocks * bsize, true
		} else if !errors.Is(err, os.ErrNotExist) {
			return 0, 0, false
		}
		parent := filepath.Dir(p)
		if parent == p {
			return 0, 0, false
		}
		p = parent
	}
}
