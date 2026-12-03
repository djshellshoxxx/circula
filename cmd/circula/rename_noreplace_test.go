package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A backup never replaces a file that appeared at its destination after the
// up-front existence check: the move fails and the existing file is intact.
func TestRenameNoReplace(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "partial"), filepath.Join(dir, "backup.db")
	if err := os.WriteFile(src, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := renameNoReplace(src, dst); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("renameNoReplace over an existing file: %v", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "existing" {
		t.Fatalf("existing destination changed to %q", b)
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if err := renameNoReplace(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new" {
		t.Fatalf("destination = %q", b)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("source still present: %v", err)
	}
}
