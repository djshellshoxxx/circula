package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Additive regression overlay for PR217 head
// 3cf876c014c01e33fabee83490677ed7951fe46a, tree
// 7568f5f2631451a041a934134a05055b2e80024e. These tests exercise the
// real inventory -> buildDiagReport -> emitDiagReport path without a database
// fixture, application server, environment lookup, or report-struct injection.

const ops217PrivateParentMarker = "ops217-private-parent-canary"

func TestOPS217DiagMalformedManifestPrivacyStdoutAndFile(t *testing.T) {
	ops217AssertManifestPrivacy(t, "malformed-json", `{"format":`, "not valid JSON")
}

func TestOPS217DiagUnsupportedManifestPrivacyStdoutAndFile(t *testing.T) {
	ops217AssertManifestPrivacy(t, "unsupported-format", `{"format":-217}`, "unsupported format -217")
}

func ops217ManifestFixture(t *testing.T, manifest string) (*Config, string, string, time.Time) {
	t.Helper()
	root := t.TempDir()
	privateParent := filepath.Join(root, ops217PrivateParentMarker, "operator-home")
	backupDir := filepath.Join(privateParent, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatalf("OPS217_SETUP_FAILURE create private backup directory: %v", err)
	}
	now := time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)
	name := backupFileName(now.Add(-time.Hour))
	backupPath := filepath.Join(backupDir, name)
	// Inventory recognizes timestamp names and only stats the backup payload;
	// it does not open this small synthetic file as a database.
	if err := os.WriteFile(backupPath, []byte("ops217 synthetic inventory payload\n"), 0o600); err != nil {
		t.Fatalf("OPS217_SETUP_FAILURE write recognized backup: %v", err)
	}
	if err := os.WriteFile(backupPath+".manifest.json", []byte(manifest), 0o600); err != nil {
		t.Fatalf("OPS217_SETUP_FAILURE write existing manifest: %v", err)
	}
	cfg := &Config{
		Database:       filepath.Join(root, "missing.db"),
		BackupDir:      backupDir,
		StateDir:       filepath.Join(root, "state"),
		ExportSpoolDir: filepath.Join(root, "export-spool"),
	}
	return cfg, name, root, now
}

func ops217AssertManifestDiagnostic(t *testing.T, rep *diagReport, name, diagnostic string) {
	t.Helper()
	if rep == nil || rep.Doctor == nil || rep.DBCheck == nil || rep.Storage == nil {
		t.Fatal("OPS217_SETUP_FAILURE buildDiagReport omitted a subreport")
	}
	if rep.DBCheck.Exists || !strings.Contains(rep.DBCheck.Error, "does not exist") {
		t.Fatal("OPS217_SETUP_FAILURE expected bounded missing-database diagnostic")
	}
	backups := rep.Storage.Backups
	if !backups.Exists || !backups.Readable || backups.Error != "" {
		t.Fatal("OPS217_SETUP_FAILURE backup inventory did not read fixture directory")
	}
	if backups.Summary.TotalCount != 1 || len(backups.Items) != 1 {
		t.Fatalf("OPS217_SETUP_FAILURE recognized inventory count=%d items=%d, want 1 each", backups.Summary.TotalCount, len(backups.Items))
	}
	item := backups.Items[0]
	if item.Name != name || !item.ManifestPresent || item.Bytes == 0 {
		t.Fatal("OPS217_SETUP_FAILURE recognized backup or existing manifest missing from inventory")
	}
	if !strings.Contains(item.ManifestError, diagnostic) {
		t.Fatalf("OPS217_DIAGNOSTIC_LOST expected manifest diagnostic %q", diagnostic)
	}
}

func ops217AssertManifestPrivacy(t *testing.T, caseName, manifest, diagnostic string) {
	t.Helper()
	cfg, name, root, now := ops217ManifestFixture(t, manifest)
	rep := buildDiagReport(context.Background(), cfg, nil, false, now)
	ops217AssertManifestDiagnostic(t, rep, name, diagnostic)

	var stdout bytes.Buffer
	if err := emitDiagReport(rep, cfg, "", &stdout); err != nil {
		t.Fatalf("OPS217_EMISSION_FAILURE case=%s destination=stdout: %v", caseName, err)
	}
	var stdoutReport diagReport
	if err := json.Unmarshal(stdout.Bytes(), &stdoutReport); err != nil {
		t.Fatalf("OPS217_EMISSION_FAILURE case=%s stdout is not JSON: %v", caseName, err)
	}
	ops217AssertManifestDiagnostic(t, &stdoutReport, name, diagnostic)

	// The destination deliberately sits outside the distinctive private parent:
	// the documented file-output acknowledgement may contain its own path.
	outPath := filepath.Join(root, "diagnostic.json")
	var acknowledgement bytes.Buffer
	if err := emitDiagReport(rep, cfg, outPath, &acknowledgement); err != nil {
		t.Fatalf("OPS217_EMISSION_FAILURE case=%s destination=file: %v", caseName, err)
	}
	fileJSON, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("OPS217_EMISSION_FAILURE case=%s read output file: %v", caseName, err)
	}
	var fileReport diagReport
	if err := json.Unmarshal(fileJSON, &fileReport); err != nil {
		t.Fatalf("OPS217_EMISSION_FAILURE case=%s file is not JSON: %v", caseName, err)
	}
	ops217AssertManifestDiagnostic(t, &fileReport, name, diagnostic)
	if !bytes.Equal(stdout.Bytes(), fileJSON) {
		t.Fatalf("OPS217_EMISSION_FAILURE case=%s stdout and file JSON differ", caseName)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(outPath)
		if err != nil {
			t.Fatalf("OPS217_EMISSION_FAILURE case=%s stat output: %v", caseName, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("OPS217_EMISSION_FAILURE case=%s output permissions=%04o, want 0600", caseName, info.Mode().Perm())
		}
	}
	if _, err := os.Lstat(cfg.Database); !os.IsNotExist(err) {
		t.Fatalf("OPS217_SETUP_FAILURE missing database was created or inaccessible: %v", err)
	}
	// Every setup, inventory, diagnostic-retention, encoding and write check
	// above must pass before either intended regression assertion can fail.
	t.Logf("OPS217_SETUP_AND_EMISSION_OK case=%s destinations=stdout,file diagnostic-retained=true", caseName)
	if strings.Contains(stdout.String(), ops217PrivateParentMarker) {
		t.Errorf("OPS217_PRIVACY_LEAK case=%s destination=stdout private parent marker retained", caseName)
	}
	if bytes.Contains(fileJSON, []byte(ops217PrivateParentMarker)) {
		t.Errorf("OPS217_PRIVACY_LEAK case=%s destination=file private parent marker retained", caseName)
	}
	if strings.Contains(acknowledgement.String(), ops217PrivateParentMarker) {
		t.Errorf("OPS217_PRIVACY_LEAK case=%s destination=acknowledgement private parent marker retained", caseName)
	}
}

func TestOPS217DiagConfiguredSecretGateBeforeStdoutAndFile(t *testing.T) {
	cfg, name, root, now := ops217ManifestFixture(t, `{"format":`)
	// A real inventory field contains this configured secret. Using the backup
	// basename avoids synthetic report mutation and unrelated PII patterns.
	cfg.SetupSecret = name
	rep := buildDiagReport(context.Background(), cfg, nil, false, now)
	ops217AssertManifestDiagnostic(t, rep, name, "not valid JSON")
	serialized, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("OPS217_GATE_SETUP_FAILURE serialize built report: %v", err)
	}
	if !bytes.Contains(serialized, []byte(cfg.SetupSecret)) {
		t.Fatal("OPS217_GATE_SETUP_FAILURE configured secret did not reach real inventory report")
	}

	assertBlocked := func(destination string, err error, out *bytes.Buffer) {
		t.Helper()
		if err == nil {
			t.Fatalf("OPS217_GATE_FAILURE destination=%s configured secret accepted", destination)
		}
		if !strings.Contains(err.Error(), `configured secret "setup-secret"`) {
			t.Fatalf("OPS217_GATE_FAILURE destination=%s wrong refusal category: %v", destination, err)
		}
		if strings.Contains(err.Error(), cfg.SetupSecret) {
			t.Errorf("OPS217_GATE_FAILURE destination=%s refusal echoed configured secret", destination)
		}
		if out.Len() != 0 {
			t.Errorf("OPS217_GATE_FAILURE destination=%s wrote stdout before refusal", destination)
		}
	}
	var stdout bytes.Buffer
	assertBlocked("stdout", emitDiagReport(rep, cfg, "", &stdout), &stdout)
	outPath := filepath.Join(root, "blocked-diagnostic.json")
	if _, err := os.Lstat(outPath); !os.IsNotExist(err) {
		t.Fatalf("OPS217_GATE_SETUP_FAILURE output target should not exist: %v", err)
	}
	var acknowledgement bytes.Buffer
	assertBlocked("file", emitDiagReport(rep, cfg, outPath, &acknowledgement), &acknowledgement)
	if _, err := os.Lstat(outPath); !os.IsNotExist(err) {
		t.Fatalf("OPS217_GATE_FAILURE output file created before refusal: %v", err)
	}
	t.Log("OPS217_GATE_OK configured-secret blocked before stdout and file creation")
}
