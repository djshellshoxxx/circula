//go:build windows

package main

import (
	"os"
	"syscall"
)

// confirmedSingleLink opens only a metadata handle to the final entry itself.
// Unknown link counts or a changed identity cannot authorize an overwrite.
func confirmedSingleLink(path string, want os.FileInfo) bool {
	if want == nil || !want.Mode().IsRegular() {
		return false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return false
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		_ = syscall.CloseHandle(h)
		return false
	}
	defer func() { _ = f.Close() }()
	return confirmedSingleLinkFile(f, want)
}

// confirmedSingleLinkFile queries the same open handle that zeroFile writes.
// It borrows the handle; its caller retains ownership and closes it.
func confirmedSingleLinkFile(f *os.File, want os.FileInfo) bool {
	if f == nil || want == nil || !want.Mode().IsRegular() {
		return false
	}
	got, err := f.Stat()
	if err != nil || !got.Mode().IsRegular() || !os.SameFile(want, got) {
		return false
	}
	raw, err := f.SyscallConn()
	if err != nil {
		return false
	}
	var info syscall.ByHandleFileInformation
	var queryErr error
	disk := false
	err = raw.Control(func(fd uintptr) {
		h := syscall.Handle(fd)
		var kind uint32
		kind, queryErr = syscall.GetFileType(h)
		if queryErr != nil || kind != syscall.FILE_TYPE_DISK {
			return
		}
		disk = true
		queryErr = syscall.GetFileInformationByHandle(h, &info)
	})
	return err == nil && queryErr == nil && disk && info.NumberOfLinks == 1 &&
		info.FileAttributes&(syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_REPARSE_POINT) == 0
}
