//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestZeroFileLeavesWindowsHardLinkedDataIntact(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "original")
	alias := filepath.Join(dir, "alias")
	wantBytes := []byte("synthetic Windows hardlink fixture")
	if err := os.WriteFile(original, wantBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, alias); err != nil {
		t.Fatal(err)
	}
	originalInfo, err := os.Lstat(original)
	if err != nil {
		t.Fatal(err)
	}
	aliasInfo, err := os.Lstat(alias)
	if err != nil {
		t.Fatal(err)
	}
	if !originalInfo.Mode().IsRegular() || !aliasInfo.Mode().IsRegular() || !os.SameFile(originalInfo, aliasInfo) {
		t.Fatal("fixture names do not identify the same regular file")
	}

	zeroFile(alias, aliasInfo)
	for _, path := range []string{original, alias} {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, wantBytes) {
			t.Fatalf("hardlink fixture changed at %s: %q %v", filepath.Base(path), got, err)
		}
		gotInfo, err := os.Lstat(path)
		if err != nil || !os.SameFile(originalInfo, gotInfo) {
			t.Fatalf("hardlink fixture identity changed at %s: %v", filepath.Base(path), err)
		}
	}
}
