package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// readBoundedRegularFile reads a regular, non-symlink file capped at maxBytes.
// It fails closed on symlinks (including dangling symlinks), non-regular files
// (such as FIFOs or directories), files swapped during open, and oversized
// files (including files that grow while being read).
func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	if maxBytes < 0 {
		return nil, fmt.Errorf("invalid maximum file size %d", maxBytes)
	}
	linfo, err := os.Lstat(path) // #nosec G703 -- caller validates/handles operator-supplied path; Lstat does not follow symlinks.
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s must not be a symlink", filepath.Base(path))
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	if linfo.Size() > maxBytes {
		return nil, fmt.Errorf("%s exceeds maximum size (%d bytes)", filepath.Base(path), maxBytes)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|overwriteOpenFlags, 0) // #nosec G304 G703 -- path verified as non-symlink regular file above; identity re-checked below.
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("%s changed during open or is not a regular file", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("%s exceeds maximum size (%d bytes)", filepath.Base(path), maxBytes)
	}
	return b, nil
}
