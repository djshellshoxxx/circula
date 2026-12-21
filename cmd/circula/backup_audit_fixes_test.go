package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A restore with no previous database file does not move a leftover SQLite log
// aside. SQLite replays a write-ahead log or hot journal into whatever file
// carries its name, so the verified backup would be altered on first open.
func TestRestoreSwapRefusesStrayLogWithoutDatabase(t *testing.T) {
	for _, suffix := range []string{"-wal", "-journal"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "circula.db")
			stray := []byte("committed pages of a deleted database")
			if err := os.WriteFile(path+suffix, stray, 0o600); err != nil {
				t.Fatal(err)
			}
			incoming := seedDatabase(t, t.TempDir())
			candidate, err := os.ReadFile(incoming)
			if err != nil {
				t.Fatal(err)
			}
			called := false
			err = swapDatabase(context.Background(), path, incoming, false, func(context.Context) error {
				called = true
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), path+suffix) {
				t.Fatalf("restore over a stray %s log was accepted: %v", suffix, err)
			}
			if called {
				t.Fatal("candidate was installed and validated beside a stray log")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("database installed despite refusal: %v", err)
			}
			if _, err := os.Stat(path + restoreMarkerSuffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refusal left a restore marker: %v", err)
			}
			if got, err := os.ReadFile(path + suffix); err != nil || !bytes.Equal(got, stray) {
				t.Fatalf("refusal changed the stray log: %v", err)
			}
			if got, err := os.ReadFile(incoming); err != nil || !bytes.Equal(got, candidate) {
				t.Fatalf("refusal changed the staged file: %v", err)
			}
		})
	}
}

// Empty sidecars carry no pages and must not block a first restore.
func TestRestoreSwapAcceptsEmptySidecarsWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "circula.db")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.WriteFile(path+suffix, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	incoming := seedDatabase(t, t.TempDir())
	if err := swapDatabase(context.Background(), path, incoming, false, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("empty sidecars blocked the restore: %v", err)
	}
}

// The swap renames only the main file, so a log left beside the staged copy
// would be dropped, losing committed pages such as the credential invalidation.
func TestRestoreSwapRefusesUnflushedLogBesideStagedFile(t *testing.T) {
	dir := t.TempDir()
	path := seedDatabase(t, dir)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	incoming := seedDatabase(t, t.TempDir())
	if err := os.WriteFile(incoming+"-wal", []byte("invalidation frames"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = swapDatabase(context.Background(), path, incoming, true, func(context.Context) error { return nil })
	if err == nil || !strings.Contains(err.Error(), incoming+"-wal") {
		t.Fatalf("swap left a staged log behind: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, before) {
		t.Fatalf("refused swap touched the current database: %v", err)
	}
	if _, err := os.Stat(path + restoreMarkerSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refusal left a restore marker: %v", err)
	}
}

// failingOnce fails its first write after the header and then recovers, like a
// transient I/O error.
type failingOnce struct {
	bytes.Buffer
	armed bool
	fired bool
}

func (f *failingOnce) Write(p []byte) (int, error) {
	if f.armed && !f.fired {
		f.fired = true
		return 0, errors.New("transient write failure")
	}
	return f.Buffer.Write(p)
}

// After a failed chunk write, Close used to seal the same chunk index again
// with the final flag set: one nonce under two different AADs, which exposes
// the GCM authentication key.
func TestEncryptWriterNeverSealsAfterFailedWrite(t *testing.T) {
	sink := &failingOnce{}
	w, err := newEncryptWriter(sink, testKey(t), testChunk)
	if err != nil {
		t.Fatal(err)
	}
	headerOnly := sink.Len()
	if headerOnly != backupHeaderLen {
		t.Fatalf("header = %d bytes", headerOnly)
	}
	sink.armed = true
	if _, err := w.Write(bytes.Repeat([]byte{'a'}, testChunk)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte{'b'}); err == nil {
		t.Fatal("flush failure not reported")
	}
	if _, err := w.Write([]byte{'c'}); err == nil {
		t.Fatal("write after a failed flush succeeded")
	}
	if err := w.Close(); err == nil {
		t.Fatal("Close succeeded after a failed flush")
	}
	if sink.Len() != headerOnly {
		t.Fatalf("%d ciphertext bytes were written after the failed chunk", sink.Len()-headerOnly)
	}
}

// A secret of only whitespace is trimmed to nothing and would derive the key
// from the empty passphrase.
func TestEncryptRefusesBlankSecret(t *testing.T) {
	for _, secret := range []string{strings.Repeat(" ", 16), "\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t", "     \n "} {
		var out bytes.Buffer
		w, err := newEncryptWriter(&out, []byte(secret), 0)
		if !errors.Is(err, errBlankBackupSecret) || w != nil || out.Len() != 0 {
			t.Fatalf("blank secret %q accepted: w=%v err=%v wrote %d bytes", secret, w, err, out.Len())
		}
		src := filepath.Join(t.TempDir(), "src")
		dst := filepath.Join(filepath.Dir(src), "dst")
		if err := os.WriteFile(src, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := encryptFile(src, dst, []byte(secret)); !errors.Is(err, errBlankBackupSecret) {
			t.Fatalf("encryptFile accepted blank secret %q: %v", secret, err)
		}
		if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("blank-secret encryption left %s: %v", dst, err)
		}
	}
	// A real passphrase still works and round-trips.
	var out bytes.Buffer
	w, err := newEncryptWriter(&out, []byte("a real passphrase, 16+ chars"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "data"); err != nil || w.Close() != nil {
		t.Fatal("write failed")
	}
}

// Opening a missing SQLite path creates an empty file, which restore would
// then see as a database to replace.
func TestAuditAnchorRefusesMissingDatabase(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "typo.db")
	anchor := filepath.Join(dir, "anchor.json")
	for _, args := range [][]string{{"write", anchor}, {"verify", anchor}} {
		code, out := runAnchor(t, db, args...)
		if code != exitFailure || !strings.Contains(out, "does not exist") {
			t.Fatalf("audit-anchor %s on a missing database = %d %s", args[0], code, out)
		}
	}
	for _, p := range []string{db, anchor} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s was created: %v", p, err)
		}
	}
}

// filepath.Glob read glob metacharacters in the directory name, so stale
// archives in "spool[1]" were never removed and "spool[" failed to start.
func TestPrepareExportSpoolDirNameWithGlobMetacharacters(t *testing.T) {
	if isWindows() {
		t.Skip("[ and * are not valid in Windows file names")
	}
	base := t.TempDir()
	for _, name := range []string{"spool[1]", "spool[", "spool*"} {
		dir := filepath.Join(base, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		stale := filepath.Join(dir, "circula-export-123.zip")
		keep := filepath.Join(dir, "other.zip")
		for _, p := range []string{stale, keep} {
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := prepareExportSpool(dir); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: stale archive survived: %v", name, err)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s: unrelated file removed: %v", name, err)
		}
	}
	// "spool*" must not reach into a sibling directory.
	sibling := filepath.Join(base, "spool-other")
	if err := os.Mkdir(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(sibling, "circula-export-9.zip")
	if err := os.WriteFile(victim, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareExportSpool(filepath.Join(base, "spool*")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Errorf("spool* cleanup removed a file in a sibling directory: %v", err)
	}
}
