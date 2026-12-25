package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/store"
)

var agFixedTime = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func agMakeKeyFile(t *testing.T, dir, label string, seedByte byte) (pubHex, keyFile string) {
	t.Helper()
	var seed [ed25519.SeedSize]byte
	for i := range seed {
		seed[i] = seedByte + byte(i*5)
	}
	priv := ed25519.NewKeyFromSeed(seed[:])
	pubHex = hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	keyFile = filepath.Join(dir, label+".seed")
	if err := os.WriteFile(keyFile, []byte(hex.EncodeToString(seed[:])), 0o600); err != nil {
		t.Fatal(err)
	}
	return pubHex, keyFile
}

func TestAGRecoveryCLIHelpWithoutDB(t *testing.T) {
	missingDB := filepath.Join(t.TempDir(), "does-not-exist.db")
	t.Setenv(envName("database"), missingDB)
	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")

	cases := [][]string{
		{"recovery-quorum", "-h"},
		{"recovery-quorum", "--help"},
		{"recovery-quorum", "register-key", "-h"},
		{"recovery-quorum", "propose", "--help"},
		{"recovery-restore", "-h"},
		{"recovery-restore", "--help"},
		{"recovery-resume", "-h"},
		{"recovery-resume", "--help"},
		{"incident-investigate", "-h"},
		{"incident-investigate", "--help"},
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		code := run(args, &out, &errOut)
		if code != exitOK {
			t.Errorf("circula %s: exit=%d want %d (stderr=%q)", strings.Join(args, " "), code, exitOK, errOut.String())
		}
		if out.Len() == 0 && errOut.Len() == 0 {
			t.Errorf("circula %s: expected help text", strings.Join(args, " "))
		}
		if _, err := os.Stat(missingDB); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("circula %s touched database path %s", strings.Join(args, " "), missingDB)
		}
	}
}

func TestAGRecoveryQuorumAndRestoreCLIEndToEnd(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")
	backupPath := filepath.Join(dir, "backup.db")
	keysPath := filepath.Join(dir, "keys.json")
	cerPath := filepath.Join(dir, "ceremony.json")
	receiptPath := filepath.Join(dir, "receipt.json")

	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")

	// Create valid migrated DB and backup copy.
	st, err := store.Open(context.Background(), backupPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if err := os.WriteFile(dbPath, []byte("corrupted bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	pubA, keyA := agMakeKeyFile(t, dir, "op-a", 7)
	pubB, keyB := agMakeKeyFile(t, dir, "op-b", 37)
	pubC, _ := agMakeKeyFile(t, dir, "op-c", 67)

	keys := []recoveryapp.OperatorSigningKey{
		{ID: "k-a", OperatorLabel: "op-a", PubKeyHex: pubA, Status: recoveryapp.KeyStatusActive, RegisteredAt: agFixedTime},
		{ID: "k-b", OperatorLabel: "op-b", PubKeyHex: pubB, Status: recoveryapp.KeyStatusActive, RegisteredAt: agFixedTime},
		{ID: "k-c", OperatorLabel: "op-c", PubKeyHex: pubC, Status: recoveryapp.KeyStatusActive, RegisteredAt: agFixedTime},
	}
	if err := recoveryapp.SaveOperatorKeysFile(keysPath, keys); err != nil {
		t.Fatal(err)
	}

	// Propose offline ceremony.
	var out, errOut bytes.Buffer
	if code := run([]string{
		"recovery-quorum", "propose",
		"-offline",
		"-operation", "tamper_recovery",
		"-target-db-id", "db-cli-1",
		"-backup", backupPath,
		"-reason", "cli tamper recovery",
		"-operator", "op-a",
		"-ceremony-file", cerPath,
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("propose exit=%d stderr=%s", code, errOut.String())
	}

	// Approve by op-a only -> verify and restore must both fail!
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-quorum", "approve",
		"-ceremony-file", cerPath,
		"-operator", "op-a",
		"-key-file", keyA,
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("approve op-a exit=%d stderr=%s", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-quorum", "verify",
		"-ceremony-file", cerPath,
		"-keys-file", keysPath,
		"-backup", backupPath,
		"-target-db-id", "db-cli-1",
	}, &out, &errOut); code == exitOK {
		t.Fatal("verify should fail with only 1-of-3 approvals")
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-restore",
		"-backup", backupPath,
		"-ceremony-file", cerPath,
		"-keys-file", keysPath,
		"-target-db-id", "db-cli-1",
		"-instance-id", "cli-inst",
		"-operator", "op-a",
		"-target", dbPath,
	}, &out, &errOut); code == exitOK {
		t.Fatal("recovery-restore should refuse 1-of-3 approvals")
	}

	// Approve by op-b -> 2-of-3 quorum reached (op-c unavailable).
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-quorum", "approve",
		"-ceremony-file", cerPath,
		"-operator", "op-b",
		"-key-file", keyB,
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("approve op-b exit=%d stderr=%s", code, errOut.String())
	}

	// Verify offline succeeds.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-quorum", "verify",
		"-ceremony-file", cerPath,
		"-keys-file", keysPath,
		"-backup", backupPath,
		"-target-db-id", "db-cli-1",
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("verify 2-of-3 exit=%d stderr=%s", code, errOut.String())
	}

	// Execute authorized restore!
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-restore",
		"-backup", backupPath,
		"-ceremony-file", cerPath,
		"-keys-file", keysPath,
		"-target-db-id", "db-cli-1",
		"-instance-id", "cli-inst",
		"-operator", "op-a",
		"-target", dbPath,
		"-receipt-out", receiptPath,
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("recovery-restore 2-of-3 exit=%d stderr=%s", code, errOut.String())
	}
	var receipt recoveryapp.RestoreReceipt
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatalf("parse receipt: %v (%s)", err, out.String())
	}
	if !receipt.LiveDBTamperedDetected || receipt.RestoredCommitmentsRoot == "" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}

	// Run incident-investigate read-only with -check-migrations.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"incident-investigate",
		"-database", dbPath,
		"-instance-id", "cli-inst",
		"-check-migrations",
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("incident-investigate exit=%d stderr=%s", code, errOut.String())
	}
	var inc recoveryapp.IncidentReport
	if err := json.Unmarshal(out.Bytes(), &inc); err != nil {
		t.Fatalf("parse incident report: %v (%s)", err, out.String())
	}
	if !inc.Clean || !inc.IntegrityOK || inc.MigrationReport == nil || !inc.MigrationReport.Compatible {
		t.Fatalf("unexpected incident report: %+v", inc)
	}

	// Simulate interrupted restore and inspect with recovery-resume.
	if err := os.WriteFile(dbPath+".restore-in-progress", []byte(`{"version":1,"database":"`+dbPath+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"recovery-resume",
		"-database", dbPath,
		"-inspect",
		"-instance-id", "cli-inst",
		"-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("recovery-resume -inspect exit=%d stderr=%s", code, errOut.String())
	}
	var resumeRep recoveryapp.InterruptedRestoreReport
	if err := json.Unmarshal(out.Bytes(), &resumeRep); err != nil {
		t.Fatalf("parse resume report: %v", err)
	}
	if !resumeRep.Interrupted || !resumeRep.Live.AllOK {
		t.Fatalf("unexpected resume report: %+v", resumeRep)
	}
}
