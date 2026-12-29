//go:build !unix

package main

import (
	"fmt"
	"os"
	"runtime"
)

// privateParent has no portable owner/mode test outside Unix; Windows
// directories are protected by ACLs, which this program does not change.
func privateParent(fi os.FileInfo) bool { return fi.IsDir() }

// checkStagingParent accepts every directory where Unix permission bits do
// not describe who may rename entries.
func checkStagingParent(string) error { return nil }

// singleLink cannot read a link count portably; the identity check in
// secureRemove still refuses a file replaced after inspection.
func singleLink(os.FileInfo) bool { return true }

// overwriteOpenFlags adds nothing where O_NOFOLLOW/O_NONBLOCK do not exist;
// the identity check in zeroFile still applies.
const overwriteOpenFlags = 0

// auditMirrorOpenFlags adds nothing where O_NOFOLLOW does not exist.
const auditMirrorOpenFlags = 0

// checkDirWritable falls back to permission bits on non-Unix, non-Windows
// targets; Windows directories use NTFS ACLs and may report 0555 on writable
// customized folders.
func checkDirWritable(dir string, fi os.FileInfo) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	if fi.Mode().Perm()&0o222 == 0 {
		return fmt.Errorf("directory %s is not writable (mode %o)", dir, fi.Mode().Perm())
	}
	return nil
}
