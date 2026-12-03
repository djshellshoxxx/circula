package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// OPS-021: scripts/restore-drill.sh restores a backup into a scratch directory,
// verifies the ledger and appends a record to the drill log.
// SEC-028: the drill runs on an encrypted backup, the default, with the key
// from the environment, and an encrypted backup with a seeded ledger
// inconsistency fails the drill.
func TestRestoreDrillScript(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	// Restore authenticates the backup using the same configured signing key,
	// and decrypts it with the same encryption key, both from the environment.
	t.Setenv("CIRCULA_BACKUP_KEY", "restore-drill-fixture-signing-key-32")
	t.Setenv("CIRCULA_BACKUP_ENCRYPTION_KEY_FILE", zqKeyFile(t))
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	var out, errOut bytes.Buffer
	if code := run([]string{"backup", "-database", db, filepath.Join(dir, "drill-src.bak")}, &out, &errOut); code != exitOK {
		t.Fatalf("backup: %d %s", code, errOut.String())
	}
	src := filepath.Join(dir, "drill-src.bak")
	if !isEncryptedBackup(src) || !strings.Contains(out.String(), "encrypted: true") {
		t.Fatalf("drill source backup is not encrypted by default: %s", out.String())
	}
	bin := filepath.Join(t.TempDir(), "circula")
	build := exec.Command("go", "build", "-o", bin, ".")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	script, _ := filepath.Abs(filepath.Join("..", "..", "scripts", "restore-drill.sh"))
	logf := filepath.Join(t.TempDir(), "drills.jsonl")
	drill := func(backup string) ([]byte, error) {
		cmd := exec.Command("sh", script, backup, logf)
		cmd.Env = append(os.Environ(), "CIRCULA_BIN="+bin)
		b, err := cmd.CombinedOutput()
		if strings.Contains(string(b), "Zq81canary") {
			t.Errorf("drill output prints the encryption key:\n%s", b)
		}
		return b, err
	}
	if b, err := drill(src); err != nil {
		t.Fatalf("drill failed: %v\n%s", err, b)
	}
	rec, err := os.ReadFile(logf)
	if err != nil || !strings.Contains(string(rec), `"restore":"ok"`) || !strings.Contains(string(rec), `"ledger":"ok"`) {
		t.Fatalf("drill log = %q err=%v", rec, err)
	}
	// a corrupt backup fails the drill and is recorded as failed
	bad := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(bad, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := drill(bad); err == nil {
		t.Fatal("corrupt backup passed the drill")
	}
	rec, _ = os.ReadFile(logf)
	if !strings.Contains(string(rec), `"restore":"failed"`) {
		t.Errorf("failed drill not recorded: %q", rec)
	}

	// An encrypted backup of a database with a seeded ledger inconsistency
	// fails the drill and is recorded as failed.
	seeded := seedDatabase(t, t.TempDir())
	corruptLive(t, seeded)
	inconsistent := filepath.Join(t.TempDir(), "seeded.bak")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"backup", "-database", seeded, inconsistent}, &out, &errOut); code != exitLedgerFailed || !isEncryptedBackup(inconsistent) {
		t.Fatalf("backup of the seeded database: %d encrypted=%t %s", code, isEncryptedBackup(inconsistent), errOut.String())
	}
	if err := os.Truncate(logf, 0); err != nil {
		t.Fatal(err)
	}
	if b, err := drill(inconsistent); err == nil {
		t.Fatalf("encrypted backup with a seeded inconsistency passed the drill:\n%s", b)
	}
	rec, _ = os.ReadFile(logf)
	failed := strings.Contains(string(rec), `"restore":"failed"`) || strings.Contains(string(rec), `"ledger":"failed"`)
	if !strings.Contains(string(rec), `"backup":"seeded.bak"`) || !failed {
		t.Errorf("seeded drill not recorded as failed: %q", rec)
	}
}
