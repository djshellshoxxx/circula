//go:build unix

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// acquireLock takes an exclusive, non-blocking advisory lock on path. The
// lock is released when the process exits or Release is called.
func acquireLock(path string) (*dbLock, error) {
	// O_NOFOLLOW: newDBLock truncates the file, so a symbolic link planted at
	// <database>.lock in a directory others can write to must not redirect
	// that truncation to another file.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G703: operator-supplied database path
	if err != nil {
		return nil, fmt.Errorf("open lock file %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return newDBLock(f)
}

// probeLockFileHeld performs a non-blocking, read-only advisory flock probe on
// an existing regular lock file without creating, truncating, or modifying it.
func probeLockFileHeld(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // G703: operator-supplied lock path verified non-symlink in probeLockHeld
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("open lock file %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("stat lock file %s: %w", filepath.Base(path), err)
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("lock file %s is not a regular file", filepath.Base(path))
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return true, nil
		}
		return false, fmt.Errorf("probe lock %s: %w", filepath.Base(path), err)
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false, nil
}

func unlockFile(f *os.File) error {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return nil
}
