//go:build unix

package main

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// OPS-007 / RB-012: named-pipe (FIFO) audit-mirror targets must still pass
// serve -check-config without blocking or creating the database, and
// openAuditMirror (which sets O_NOFOLLOW without O_NONBLOCK) must still open
// and deliver lines to a FIFO once a reader attaches.
func TestAuditMirrorFIFOPassesCheckConfigAndDelivers(t *testing.T) {
	dir := t.TempDir()
	fifoPath := filepath.Join(dir, "audit.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}

	// serve -check-config must accept the FIFO without blocking or touching the DB.
	dbPath := filepath.Join(t.TempDir(), "never.db")
	args := append([]string{"serve", "-check-config", "-public-base-url", "https://circula.example.test",
		"-audit-mirror-file", fifoPath}, opsReadinessFlags(t, dbPath)...)
	code, stdout, stderr := runOpsSplit(args...)
	if code != exitOK {
		t.Fatalf("check-config on FIFO: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if _, err := os.Lstat(dbPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("check-config created database: %v", err)
	}

	// openAuditMirror must open the FIFO cleanly with a concurrent reader and deliver a JSON line.
	readLine := make(chan string, 1)
	readErr := make(chan error, 1)
	go func() {
		rf, err := os.OpenFile(fifoPath, os.O_RDONLY, 0)
		if err != nil {
			readErr <- err
			return
		}
		defer func() { _ = rf.Close() }()
		line, err := bufio.NewReader(rf).ReadString('\n')
		if err != nil {
			readErr <- err
			return
		}
		readLine <- line
	}()

	m, err := openAuditMirror(fifoPath, discardLogger())
	if err != nil {
		t.Fatalf("openAuditMirror on FIFO: %v", err)
	}
	m.write(mirrorEvent(7))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m.close(ctx); err != nil {
		t.Fatalf("close FIFO mirror: %v", err)
	}

	select {
	case err := <-readErr:
		t.Fatalf("FIFO reader error: %v", err)
	case line := <-readLine:
		if !strings.Contains(line, `"id":"event-7"`) {
			t.Fatalf("unexpected FIFO payload: %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for FIFO mirror line")
	}
}

// OPS-007: checkDirWritable uses effective OS access checks on Unix so
// owner/group-restricted directories (like 0755 root:root) and read-only
// directories (like /proc or 0555) are rejected, while user-writable dirs pass.
func TestCheckConfigCheckDirWritableUnix(t *testing.T) {
	writable := t.TempDir()
	wFi, err := os.Stat(writable)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkDirWritable(writable, wFi); err != nil {
		t.Fatalf("checkDirWritable refused writable TempDir: %v", err)
	}

	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses Unix DAC write checks")
	}
	// /proc (0555) and / (0755 root:root) must both fail checkDirWritable for non-root.
	for _, dir := range []string{"/", "/proc"} {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			continue
		}
		if err := checkDirWritable(dir, fi); err == nil {
			t.Errorf("checkDirWritable accepted non-writable dir %s (mode %o)", dir, fi.Mode().Perm())
		}
	}
	// A symlinked path with a trailing slash must still be caught after Clean.
	linkDir := t.TempDir()
	target := filepath.Join(linkDir, "real-mirror.jsonl")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(linkDir, "trailing-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{AuditMirrorFile: link + string(os.PathSeparator)}
	if err := checkServeFiles(cfg); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error for trailing-slash symlink, got: %v", err)
	}
}
