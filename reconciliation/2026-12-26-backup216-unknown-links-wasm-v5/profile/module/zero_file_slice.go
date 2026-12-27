package main

import "os"

func zeroFile(path string, want os.FileInfo) {
	f, err := os.OpenFile(path, os.O_WRONLY|overwriteOpenFlags, 0) // #nosec G304 G703 -- path was inspected with Lstat by the caller; identity is re-checked on the open handle below.
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	got, err := f.Stat()
	if err != nil || !got.Mode().IsRegular() || !os.SameFile(want, got) || !confirmedSingleLinkFile(f, got) {
		return
	}
	zero := make([]byte, 64<<10)
	for left := want.Size(); left > 0; {
		n := int64(len(zero))
		if left < n {
			n = left
		}
		if _, err := f.Write(zero[:n]); err != nil {
			break
		}
		left -= n
	}
	_ = f.Sync()
}
