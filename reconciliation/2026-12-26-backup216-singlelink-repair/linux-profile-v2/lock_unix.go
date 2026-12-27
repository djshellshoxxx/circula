//go:build unix

package main

import (
	"errors"
	"fmt"
	"os"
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

func unlockFile(f *os.File) error {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return nil
}

// probeExistingLock adapts the read-only PR217 probe primitive to the backup
// bool/error contract. Unlike acquireLock, it never creates or writes a PID.
func probeExistingLock(path string, expected os.FileInfo) (held bool, probeErr error) {
	// NONBLOCK also prevents an intervening FIFO replacement from blocking open;
	// the descriptor and path must still name the originally inspected file.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // G703: operator lock path, no-follow plus identity checks below.
	if err != nil {
		return false, fmt.Errorf("open existing lock for probe: %w", err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			probeErr = errors.Join(probeErr, fmt.Errorf("close probed lock: %w", err))
		}
	}()
	if err := checkProbedLockFile(path, expected, f); err != nil {
		return false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return true, nil
		}
		return false, fmt.Errorf("probe existing lock: %w", err)
	}
	if err := checkProbedLockFile(path, expected, f); err != nil {
		return false, err // closing f releases the acquired advisory lock
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); err != nil {
		return false, fmt.Errorf("release probed lock: %w", err)
	}
	return false, nil
}
