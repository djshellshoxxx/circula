//go:build !unix

package main

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// fsStats reports filesystem statistics as unsupported on non-Unix platforms.
func fsStats(path string) volumeStats {
	return volumeStats{
		Path:      path,
		Supported: false,
		Error:     "filesystem usage statistics are not supported on " + runtime.GOOS,
	}
}

// probeLock performs a non-blocking, read-only check of whether path appears to
// be exclusively held by another process on non-Unix platforms.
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
	if runtime.GOOS != "windows" {
		res.State = "unsupported"
		res.Detail = "lock probing is not supported on " + runtime.GOOS
		return res
	}
	// On Windows acquireLock opens with share mode 0, so a read-only open fails
	// with a sharing violation while another process holds the lock.
	f, err := os.Open(path) // #nosec G703 -- verified regular non-symlink lock file above.
	if err != nil {
		res.Held = true
		res.State = "locked"
		res.Detail = err.Error()
		return res
	}
	b, _ := os.ReadFile(path)
	_ = f.Close()
	if pid, perr := strconv.Atoi(strings.TrimSpace(string(b))); perr == nil && pid > 0 {
		res.HolderPID = pid
	}
	res.State = "unlocked"
	return res
}
