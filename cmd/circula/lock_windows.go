//go:build windows

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// errSharingViolation is ERROR_SHARING_VIOLATION (32), which the syscall
// package does not export.
const errSharingViolation = syscall.Errno(32)

// acquireLock opens path with no sharing mode, so a second process that tries
// to open it fails with a sharing violation for as long as this process runs.
func acquireLock(path string) (*dbLock, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0,
		nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, errSharingViolation) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return newDBLock(os.NewFile(uintptr(h), path))
}

// probeLockFileHeld performs a read-only open of an existing lock file without
// creating, truncating, or modifying it. Because acquireLock opens with share
// mode 0, a held lock returns ERROR_SHARING_VIOLATION.
func probeLockFileHeld(path string) (bool, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	shareMode := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, shareMode,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, errSharingViolation) {
			return true, nil
		}
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("probe lock %s: %w", filepath.Base(path), err)
	}
	_ = syscall.CloseHandle(h)
	return false, nil
}

func unlockFile(f *os.File) error {
	return nil // closing the handle releases the lock
}
