package main

import (
	"os"
	"path/filepath"
	"testing"
)

// This qualification-only witness establishes the filesystem identity path used
// by the original refusal test. It makes no native link-count capability claim.
func TestQualificationFilesystemIdentityWitness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ordinary-identity-fixture")
	if err := os.WriteFile(path, []byte("private identity witness"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !before.Mode().IsRegular() {
		t.Fatal("identity witness Lstat is not regular")
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	after, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		t.Fatal("identity witness regular open/fstat/SameFile unavailable")
	}
}
