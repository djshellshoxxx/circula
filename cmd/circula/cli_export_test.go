package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIExportValidationBreakGlassAndVerifiedZip(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabaseAdminAndMember(t, dir)
	outDir := filepath.Join(dir, "exports")
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Missing required flags or invalid scope/format -> exitUsage (2).
	for _, badArgs := range [][]string{
		{"export", "-database", db, "-scope", "ledger", "-out", filepath.Join(outDir, "a.zip"), "-operator", "Olga", "-reason", "audit 1"},
		{"export", "-database", db, "-network", "test-net", "-out", filepath.Join(outDir, "a.zip"), "-operator", "Olga", "-reason", "audit 1"},
		{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-operator", "Olga", "-reason", "audit 1"},
		{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-out", filepath.Join(outDir, "a.zip"), "-reason", "audit 1"},
		{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-out", filepath.Join(outDir, "a.zip"), "-operator", "Olga"},
		{"export", "-database", db, "-network", "test-net", "-scope", "mine", "-out", filepath.Join(outDir, "a.zip"), "-operator", "Olga", "-reason", "audit 1"},
		{"export", "-database", db, "-network", "test-net", "-scope", "*", "-out", filepath.Join(outDir, "a.zip"), "-operator", "Olga", "-reason", "audit 1"},
		{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-format", "xml", "-out", filepath.Join(outDir, "a.zip"), "-operator", "Olga", "-reason", "audit 1"},
	} {
		var out, errOut bytes.Buffer
		if code := run(badArgs, &out, &errOut); code != exitUsage {
			t.Errorf("args %v: code = %d, want %d", badArgs, code, exitUsage)
		}
	}

	// 2. Without break-glass -> fails closed (exit 1) and leaves ZERO files in outDir.
	noBGPath := filepath.Join(outDir, "no-bg.zip")
	var out, errOut bytes.Buffer
	if code := run([]string{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-out", noBGPath, "-operator", "Olga Op", "-reason", "ticket 601"}, &out, &errOut); code != exitFailure {
		t.Fatalf("export without break-glass code = %d, want %d; out=%s", code, exitFailure, out.String())
	}
	if ents, _ := os.ReadDir(outDir); len(ents) != 0 {
		t.Fatalf("failed export left files behind in outDir: %v", ents)
	}

	// 3. Open live break-glass session and export ledger (JSON) with -json CLI output.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga Op", "-second-operator", "Sam App", "-reason", "ticket 601"}, &out, &errOut); code != exitOK {
		t.Fatalf("break-glass open code = %d; err=%s", code, errOut.String())
	}

	zipJSON := filepath.Join(outDir, "ledger-json.zip")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-format", "json", "-out", zipJSON, "-operator", "Olga Op", "-reason", "ticket 601 ledger", "-json"}, &out, &errOut); code != exitOK {
		t.Fatalf("export ledger json code = %d, want 0; err=%s", code, errOut.String())
	}
	var cliRep cliExportReport
	if err := json.Unmarshal(out.Bytes(), &cliRep); err != nil {
		t.Fatalf("invalid CLI export JSON: %v\n%s", err, out.String())
	}
	if cliRep.Manifest == nil || cliRep.Manifest.Scope != "ledger" || cliRep.Manifest.Format != "json" || len(cliRep.Manifest.Files) == 0 {
		t.Errorf("manifest = %+v", cliRep.Manifest)
	}
	if !strings.Contains(cliRep.AuditTrustNotice, "audit-anchor verify") || !strings.Contains(cliRep.AuditTrustNotice, "audit-mirror") {
		t.Errorf("missing audit trust notice: %q", cliRep.AuditTrustNotice)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(zipJSON)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("export zip mode = %v err=%v, want 0600", fi, err)
		}
	}

	// Verify the generated archive with `circula verify-export`.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"verify-export", zipJSON}, &out, &errOut); code != exitOK {
		t.Fatalf("verify-export code = %d, want 0; out=%s err=%s", code, out.String(), errOut.String())
	}

	// 4. Export members as CSV (text output mode).
	zipCSV := filepath.Join(outDir, "members-csv.zip")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "-database", db, "-network", "test-net", "-scope", "members", "-format", "csv", "-out", zipCSV, "-operator", "Olga Op", "-reason", "ticket 601 members"}, &out, &errOut); code != exitOK {
		t.Fatalf("export members csv code = %d, want 0; err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "audit-anchor verify") || !strings.Contains(out.String(), "scope: members") {
		t.Errorf("text output missing expected summary:\n%s", out.String())
	}
	if problems, _, err := verifyExportPackage(zipCSV); err != nil || len(problems) != 0 {
		t.Fatalf("verifyExportPackage(csv): problems=%v err=%v", problems, err)
	}

	// Ensure no leftover temp files in outDir (only our two finished zips).
	if ents, _ := os.ReadDir(outDir); len(ents) != 2 {
		t.Fatalf("unexpected files in outDir (temp leak?): %d", len(ents))
	}

	// 5. Refuses overwriting existing -out file.
	origHash := sha(t, zipJSON)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-out", zipJSON, "-operator", "Olga Op", "-reason", "ticket 602"}, &out, &errOut); code != exitFailure {
		t.Fatalf("overwrite existing -out code = %d, want %d", code, exitFailure)
	}
	if sha(t, zipJSON) != origHash {
		t.Fatal("existing export file was overwritten")
	}

	// 6. Refuses symlink at -out and symlinked parent directory on Unix.
	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "keep.txt")
		if err := os.WriteFile(target, []byte("untouched"), 0o600); err != nil {
			t.Fatal(err)
		}
		symOut := filepath.Join(outDir, "sym.zip")
		if err := os.Symlink(target, symOut); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		if code := run([]string{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-out", symOut, "-operator", "Olga Op", "-reason", "ticket 603"}, &out, &errOut); code != exitFailure {
			t.Fatalf("symlink -out code = %d, want %d", code, exitFailure)
		}
		got, _ := os.ReadFile(target)
		if string(got) != "untouched" {
			t.Fatal("symlink target was modified")
		}
	}

	// 7. Refuses when writer lock is held.
	lock, err := acquireLock(lockPath(db))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	lockedOut := filepath.Join(outDir, "locked.zip")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export", "-database", db, "-network", "test-net", "-scope", "ledger", "-out", lockedOut, "-operator", "Olga Op", "-reason", "ticket 604"}, &out, &errOut); code != exitFailure {
		t.Fatalf("locked DB export code = %d, want %d", code, exitFailure)
	}
	if _, err := os.Stat(lockedOut); !os.IsNotExist(err) {
		t.Fatalf("locked export created output file")
	}
}
