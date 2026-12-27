//go:build !unix && !windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Expectations follow the supported platform set, never the predicate under test.
const testHasNativeLinkCount = false

// Any metadata inspection would admit an unsupported guess about link count.
type unknownPlatformLinkInfo struct{}

func (unknownPlatformLinkInfo) Name() string       { panic("unexpected metadata inspection") }
func (unknownPlatformLinkInfo) Size() int64        { panic("unexpected metadata inspection") }
func (unknownPlatformLinkInfo) Mode() os.FileMode  { panic("unexpected metadata inspection") }
func (unknownPlatformLinkInfo) ModTime() time.Time { panic("unexpected metadata inspection") }
func (unknownPlatformLinkInfo) IsDir() bool        { panic("unexpected metadata inspection") }
func (unknownPlatformLinkInfo) Sys() any           { panic("unexpected metadata inspection") }

func TestUnknownPlatformLinkCountRefusesOverwriteAdmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ordinary-backup")
	if err := os.WriteFile(path, []byte("private fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		info os.FileInfo
	}{
		{"nil_info", nil},
		{"uninspectable_info", unknownPlatformLinkInfo{}},
		{"regular_file_info", fi},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if confirmedSingleLink(path, tc.info) {
				t.Fatal("path predicate admitted overwrite without a supported link-count check")
			}
			if confirmedSingleLinkFile(f, tc.info) {
				t.Fatal("open-file predicate admitted overwrite without a supported link-count check")
			}
			if confirmedSingleLinkFile(nil, tc.info) {
				t.Fatal("nil-file predicate admitted overwrite")
			}
		})
	}
}

func TestUnknownPlatformZeroFilePreservesBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ordinary-backup")
	want := bytes.Repeat([]byte("private backup contents"), 8192)
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.Mode().IsRegular() {
		t.Fatal("fixture is not a regular file")
	}
	zeroFile(path, fi)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("unsupported link-count check allowed the backup to be overwritten")
	}
	if after, err := os.Lstat(path); err != nil {
		t.Fatal(err)
	} else if !after.Mode().IsRegular() || after.Size() != fi.Size() {
		t.Fatal("overwrite refusal changed the regular fixture")
	}
}
