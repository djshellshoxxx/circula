//go:build unix

package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// fsStats returns filesystem capacity and usage statistics for the directory at
// path using syscall.Statfs. It matches CirculaVolumeUsageHigh's available-byte
// usage percentage formula: (1 - avail / total) * 100.
func fsStats(path string) volumeStats {
	res := volumeStats{Path: path}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		res.Error = err.Error()
		return res
	}
	if st.Bsize <= 0 {
		res.Error = "invalid filesystem block size"
		return res
	}
	bsize := uint64(st.Bsize) //nolint:gosec // G115: checked positive above
	total := st.Blocks * bsize
	avail := st.Bavail * bsize
	if avail > total {
		avail = total
	}
	used := total - avail
	var pct float64
	if total > 0 {
		pct = (1.0 - float64(avail)/float64(total)) * 100.0
	}
	res.Supported = true
	res.TotalBytes = total
	res.AvailableBytes = avail
	res.UsedBytes = used
	res.UsedPercent = pct
	return res
}

// probeLock reports whether another process currently holds the database writer
// lock at path without blocking, creating, or modifying the lock file.
func probeLock(path string) lockProbeResult {
	res := lockProbeResult{Path: path}
	fi, err := os.Lstat(path) // #nosec G703 -- fixed <database>.lock path derived from operator configuration.
	if errors.Is(err, fs.ErrNotExist) {
		res.State = "unlocked"
		return res
	}
	if err != nil {
		res.State = "error"
		res.Detail = err.Error()
		return res
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		res.State = "invalid"
		res.Detail = "lock file must not be a symlink"
		return res
	}
	if !fi.Mode().IsRegular() {
		res.State = "invalid"
		res.Detail = "lock file is not a regular file"
		return res
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0) // #nosec G703 -- regular non-symlink lock path verified above.
	if err != nil {
		res.State = "error"
		res.Detail = err.Error()
		return res
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			res.Held = true
			res.State = "locked"
			if b, rerr := io.ReadAll(io.LimitReader(f, 64)); rerr == nil {
				if pid, perr := strconv.Atoi(strings.TrimSpace(string(b))); perr == nil && pid > 0 {
					res.HolderPID = pid
				}
			}
			return res
		}
		res.State = "error"
		res.Detail = err.Error()
		return res
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	res.State = "unlocked"
	return res
}
