package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRetentionRemovalStopsAtEveryArtifactFailure(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		name := "plaintext"
		if encrypted {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "old.sqlite")
			if encrypted {
				p += encryptedSuffix
			}
			want := []string{p, p + ".manifest.json", p + ".anchor.json"}
			if !encrypted {
				want = append([]string{p + "-wal", p + "-shm"}, want...)
			}
			for failAt := range want {
				t.Run(filepath.Base(want[failAt]), func(t *testing.T) {
					var calls []string
					removed, err := removeRetentionItems([]retentionItem{{Path: p}, {Path: p + "later"}}, func(path string, wipe bool) error {
						calls = append(calls, path)
						if len(calls)-1 == failAt {
							return &fs.PathError{Op: "remove", Path: path, Err: fs.ErrPermission}
						}
						return nil
					})
					if !errors.Is(err, fs.ErrPermission) || len(removed) != 0 || !reflect.DeepEqual(calls, want[:failAt+1]) {
						t.Fatalf("failure not propagated/stopped: removed=%v calls=%v err=%v", removed, calls, err)
					}
					if strings.Contains(err.Error(), filepath.Dir(p)) {
						t.Fatalf("parent directory exposed: %v", err)
					}
				})
			}
		})
	}
}

func TestRetentionRemovalCompletedPrefixAndOrder(t *testing.T) {
	first := filepath.Join(t.TempDir(), "first.sqlite")
	second := filepath.Join(filepath.Dir(first), "second.sqlite"+encryptedSuffix)
	var calls []string
	removed, err := removeRetentionItems([]retentionItem{{Path: first}, {Path: second}}, func(path string, wipe bool) error {
		calls = append(calls, path)
		wantWipe := path == first || path == first+"-wal" || path == first+"-shm"
		if wipe != wantWipe {
			t.Fatalf("overwrite policy changed for %s", path)
		}
		if path == second {
			return fs.ErrPermission
		}
		return nil
	})
	if !errors.Is(err, fs.ErrPermission) || !reflect.DeepEqual(removed, []string{filepath.Base(first)}) {
		t.Fatalf("completed prefix lost or failed target counted: removed=%v err=%v", removed, err)
	}
	want := []string{first + "-wal", first + "-shm", first, first + ".manifest.json", first + ".anchor.json", second}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("deletion order changed: %v", calls)
	}
}

func TestRetentionRemovalCheckedHelper(t *testing.T) {
	for _, wipe := range []bool{false, true} {
		t.Run(fmt.Sprint(wipe), func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "fixture")
			if err := os.WriteFile(p, []byte("private synthetic bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Lstat(p)
			if err != nil {
				t.Fatal(err)
			}
			overwrites := 0
			err = removeRetentionArtifactUsing(p, wipe, func(path string) error {
				return &fs.PathError{Op: "remove", Path: path, Err: fs.ErrPermission}
			}, func(path string, want os.FileInfo) {
				overwrites++
				if path != p || !os.SameFile(fi, want) {
					t.Fatal("overwrite identity changed")
				}
			})
			wantOverwrites := 0
			if wipe && testHasNativeLinkCount {
				wantOverwrites = 1
			}
			if !errors.Is(err, fs.ErrPermission) || overwrites != wantOverwrites || strings.Contains(err.Error(), filepath.Dir(p)) {
				t.Fatalf("checked helper mismatch: overwritten=%d err=%v", overwrites, err)
			}
			if _, err := os.Lstat(p); err != nil {
				t.Fatalf("fake denied removal unexpectedly deleted fixture: %v", err)
			}
			if err := removeRetentionArtifact(p, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("positive removal failed: %v", err)
			}
			if err := removeRetentionArtifactUsing(p, true, func(string) error { t.Fatal("absent path removed again"); return nil }, func(string, os.FileInfo) { t.Fatal("absent path overwritten") }); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRetentionRemovalRejectsNonregularAndHardlinkOverwrite(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("synthetic target"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "symlink")
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, link} {
		err := removeRetentionArtifactUsing(p, true, func(string) error { t.Fatal("nonregular removed"); return nil }, func(string, os.FileInfo) { t.Fatal("nonregular overwritten") })
		if err == nil {
			t.Fatal("nonregular accepted")
		}
	}
	hard := filepath.Join(dir, "hardlink")
	if err := os.Link(regular, hard); err != nil {
		t.Fatal(err)
	}
	if err := removeRetentionArtifactUsing(hard, true, os.Remove, func(string, os.FileInfo) { t.Fatal("multiply linked file overwritten") }); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(regular); err != nil || string(raw) != "synthetic target" {
		t.Fatalf("hardlink target changed: %q %v", raw, err)
	}
}

func TestRetentionRemovalFullPositiveControl(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.sqlite")
	paths := []string{p + "-wal", p + "-shm", p, p + ".manifest.json", p + ".anchor.json"}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("synthetic fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := removeRetentionItems([]retentionItem{{Path: p}}, removeRetentionArtifact)
	if err != nil || !reflect.DeepEqual(removed, []string{filepath.Base(p)}) {
		t.Fatalf("complete removal not recorded: %v %v", removed, err)
	}
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("artifact remains: %s %v", path, err)
		}
	}
}

func TestRetentionRemovalNestedReportedErrorPrivacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payload.sqlite")
	reported := retentionArtifactRemovalError(path, &fs.PathError{Op: "remove", Path: path, Err: fs.ErrPermission})
	wrapped := &fs.PathError{Op: "outer", Path: path, Err: reported}
	err := retentionArtifactRemovalError(path, wrapped)
	if !errors.Is(err, fs.ErrPermission) || strings.Contains(err.Error(), filepath.Dir(path)) || strings.Count(err.Error(), "remove retention artifact") != 1 {
		t.Fatalf("nested error privacy or errno changed: %v", err)
	}
}
