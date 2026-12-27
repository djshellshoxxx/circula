//go:build !unix && !windows

package main

import (
	"errors"
	"os"
)

// acquireLock is unsupported on this platform; serve refuses to run without
// the single-writer guarantee (ARC-011).
func acquireLock(path string) (*dbLock, error) {
	return nil, errors.New("single-process locking is not implemented on this platform")
}

func unlockFile(f *os.File) error { return nil }

// Unknown platforms cannot establish that an existing lock is unlocked.
func probeExistingLock(path string, expected os.FileInfo) (bool, error) {
	return false, errors.New("read-only lock probing is not implemented on this platform")
}
