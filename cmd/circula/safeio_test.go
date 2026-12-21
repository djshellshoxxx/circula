package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadBoundedRegularFile(t *testing.T) {
	dir := t.TempDir()
	okPath := filepath.Join(dir, "ok.txt")
	if err := os.WriteFile(okPath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readBoundedRegularFile(okPath, 5)
	if err != nil || string(got) != "hello" {
		t.Fatalf("read exact cap = (%q, %v), want (\"hello\", nil)", got, err)
	}
	if _, err := readBoundedRegularFile(okPath, 4); err == nil || !strings.Contains(err.Error(), "exceeds maximum size") {
		t.Fatalf("expected oversized error, got: %v", err)
	}
	if _, err := readBoundedRegularFile(dir, 1024); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected non-regular error for dir, got: %v", err)
	}
	if runtime.GOOS != "windows" {
		linkPath := filepath.Join(dir, "link.txt")
		if err := os.Symlink(okPath, linkPath); err != nil {
			t.Fatal(err)
		}
		if _, err := readBoundedRegularFile(linkPath, 1024); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink error, got: %v", err)
		}
	}
}

func TestReadManifestRejectsSymlinkAndOversized(t *testing.T) {
	dir := t.TempDir()
	oversized := filepath.Join(dir, "big.db.manifest.json")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxManifestBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readManifest(oversized); err == nil || !strings.Contains(err.Error(), "exceeds maximum size") {
		t.Fatalf("readManifest oversized = %v, want maximum size error", err)
	}

	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "target.manifest.json")
		if err := os.WriteFile(target, []byte(`{"format":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link.db.manifest.json")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, err := readManifest(link); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("readManifest symlink = %v, want symlink error", err)
		}
	}
}

func TestAuditAnchorVerifyRejectsSymlinkAndOversized(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabase(t, dir)

	oversized := filepath.Join(dir, "big.anchor.json")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxAuditAnchorBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := run([]string{"audit-anchor", "verify", "-database", db, oversized}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "exceeds maximum size") {
		t.Fatalf("oversized anchor verify: code=%d stderr=%s", code, errOut.String())
	}

	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "real.anchor.json")
		if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link.anchor.json")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		code = run([]string{"audit-anchor", "verify", "-database", db, link}, &out, &errOut)
		if code != exitFailure || !strings.Contains(errOut.String(), "symlink") {
			t.Fatalf("symlink anchor verify: code=%d stderr=%s", code, errOut.String())
		}
	}
}
