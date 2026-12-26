//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// newDBLock truncates the lock file and writes the pid. A symbolic link left at
// <database>.lock by another user of a shared directory must not turn that
// into truncating the file it points at.
func TestAcquireLockDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim.txt")
	if err := os.WriteFile(victim, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "circula.db.lock")
	if err := os.Symlink(victim, lock); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	l, err := acquireLock(lock)
	if err == nil {
		_ = l.Release()
		t.Fatal("acquireLock followed a symbolic link")
	}
	if b, rerr := os.ReadFile(victim); rerr != nil || string(b) != "precious" {
		t.Fatalf("symlink target was modified: %q %v", b, rerr)
	}
	// A dangling link is refused too (O_CREATE must not create the target).
	dangling := filepath.Join(dir, "other.db.lock")
	if err := os.Symlink(filepath.Join(dir, "created-by-lock"), dangling); err != nil {
		t.Fatal(err)
	}
	if l, err := acquireLock(dangling); err == nil {
		_ = l.Release()
		t.Fatal("acquireLock followed a dangling symbolic link")
	}
	if _, err := os.Lstat(filepath.Join(dir, "created-by-lock")); err == nil {
		t.Error("lock created the link target")
	}
}
