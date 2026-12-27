//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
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

func unlockFile(f *os.File) error {
	return nil // closing the handle releases the lock
}

// probeExistingLock tests the existing no-sharing writer-lock contract without
// OPEN_ALWAYS, write access, or newDBLock's truncation/PID write.
func probeExistingLock(path string, expected os.FileInfo) (held bool, probeErr error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	// Win32 flags: open a reparse point itself, and reject it rather than
	// following it to another file.
	const openReparsePoint = 0x00200000
	const attributeReparsePoint = 0x00000400
	// Capture descriptor metadata, then close before SameFile's lazy file-ID
	// lookup. A writer's no-sharing handle denies this GENERIC_READ open.
	readIdentity := func() (info syscall.ByHandleFileInformation, opened os.FileInfo, identityErr error) {
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ,
			syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
			nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL|openReparsePoint, 0)
		if err != nil {
			if errors.Is(err, errSharingViolation) {
				return info, nil, ErrLocked
			}
			return info, nil, err
		}
		f := os.NewFile(uintptr(h), path)
		if f == nil {
			return info, nil, errors.Join(errors.New("invalid existing lock probe handle"), syscall.CloseHandle(h))
		}
		defer func() {
			if err := f.Close(); err != nil {
				identityErr = errors.Join(identityErr, fmt.Errorf("close lock identity handle: %w", err))
			}
		}()
		if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
			return info, nil, err
		}
		if info.FileAttributes&attributeReparsePoint != 0 {
			return info, nil, errors.New("lock file must not be a reparse point")
		}
		opened, err = f.Stat()
		return info, opened, err
	}
	before, opened, err := readIdentity()
	if err != nil {
		if errors.Is(err, ErrLocked) {
			return true, nil
		}
		return false, fmt.Errorf("inspect existing lock for probe: %w", err)
	}
	if err := checkProbedLockInfo(path, expected, opened); err != nil {
		return false, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, 0,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL|openReparsePoint, 0)
	if err != nil {
		if errors.Is(err, errSharingViolation) {
			return true, nil
		}
		return false, fmt.Errorf("open existing lock for probe: %w", err)
	}
	defer func() {
		if err := syscall.CloseHandle(h); err != nil {
			probeErr = errors.Join(probeErr, fmt.Errorf("close probed lock: %w", err))
		}
	}()
	var after syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &after); err != nil {
		return false, fmt.Errorf("inspect existing lock probe handle: %w", err)
	}
	if after.FileAttributes&(attributeReparsePoint|syscall.FILE_ATTRIBUTE_DIRECTORY) != 0 ||
		before.VolumeSerialNumber != after.VolumeSerialNumber ||
		before.FileIndexHigh != after.FileIndexHigh || before.FileIndexLow != after.FileIndexLow {
		return false, errors.New("lock file changed during probe")
	}
	return false, nil // closing the read-only handle releases the no-sharing probe
}
