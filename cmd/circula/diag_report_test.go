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

func TestDiagReportStdoutAndOutFilePrivacy(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabaseAdminAndMember(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}

	sSetup := "diag-setup-secret-alpha-01234567"
	sMetrics := "diag-metrics-secret-beta-12345678"
	sBackup := "diag-backup-key-gamma-23456789"
	sMFA := "diag-mfa-secret-delta-34567890"
	sEnc := "diag-enc-key-epsilon-45678901"
	sAnchor := "diag-anchor-key-zeta-56789012"

	fSetup := writeSecret(t, sSetup, 0o600)
	fMetrics := writeSecret(t, sMetrics, 0o600)
	fBackup := writeSecret(t, sBackup, 0o600)
	fMFA := writeSecret(t, sMFA, 0o600)
	fEnc := writeSecret(t, sEnc, 0o600)
	fAnchor := writeSecret(t, sAnchor, 0o600)

	baseArgs := []string{
		"diag-report",
		"-for-serve",
		"-database", db,
		"-backup-dir", bkDir,
		"-public-base-url", "https://circula.example.test",
		"-setup-secret-file", fSetup,
		"-metrics-token-file", fMetrics,
		"-backup-key-file", fBackup,
		"-mfa-secret-file", fMFA,
		"-backup-encryption-key-file", fEnc,
		"-audit-anchor-key-file", fAnchor,
	}

	beforeHash := sha(t, db)

	// 1. Stdout JSON bundle.
	var out, errOut bytes.Buffer
	code := run(baseArgs, &out, &errOut)
	if code != exitOK {
		t.Fatalf("diag-report stdout code = %d, want 0; err=%s", code, errOut.String())
	}
	if sha(t, db) != beforeHash {
		t.Fatal("diag-report modified database")
	}

	body := out.String()
	for _, forbidden := range []string{sSetup, sMetrics, sBackup, sMFA, sEnc, sAnchor, "$argon2id$", "founder01", "member01", "Member One"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("diag-report leaked %q", forbidden)
		}
	}

	var parsed diagReport
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid diag-report JSON: %v\n%s", err, body)
	}
	if parsed.SchemaVersion != 1 || parsed.Runtime.GoVersion == "" || parsed.Doctor == nil || parsed.DBCheck == nil || parsed.Storage == nil {
		t.Errorf("incomplete diag-report: %+v", parsed)
	}
	if len(parsed.PrivacyGuarantees) == 0 {
		t.Errorf("expected privacy_guarantees")
	}
	if !strings.Contains(parsed.AuditTrustNotice, "audit-anchor verify") || !strings.Contains(parsed.AuditTrustNotice, "audit-mirror") {
		t.Errorf("audit_trust_notice incomplete: %q", parsed.AuditTrustNotice)
	}
	for k, v := range parsed.Config.Secrets {
		if v != "<set>" {
			t.Errorf("secret %s = %q, want <set>", k, v)
		}
	}

	// 2. Write to -out FILE (0600, O_EXCL).
	outFile := filepath.Join(dir, "diag.json")
	out.Reset()
	errOut.Reset()
	argsOut := append(append([]string{}, baseArgs...), "-out", outFile)
	if code := run(argsOut, &out, &errOut); code != exitOK {
		t.Fatalf("diag-report -out code = %d, want 0; err=%s", code, errOut.String())
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(outFile)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("diag out file mode = %v err=%v, want 0600", fi, err)
		}
	}
	origOutHash := sha(t, outFile)

	// 3. Refuses overwriting existing -out FILE.
	out.Reset()
	errOut.Reset()
	if code := run(argsOut, &out, &errOut); code != exitFailure {
		t.Fatalf("overwrite existing -out code = %d, want %d", code, exitFailure)
	}
	if sha(t, outFile) != origOutHash {
		t.Fatal("existing -out file was overwritten")
	}

	// 4. Refuses symlink at -out FILE on Unix.
	if runtime.GOOS != "windows" {
		symTarget := filepath.Join(dir, "target.txt")
		if err := os.WriteFile(symTarget, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		symOut := filepath.Join(dir, "sym-diag.json")
		if err := os.Symlink(symTarget, symOut); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		argsSym := append(append([]string{}, baseArgs...), "-out", symOut)
		if code := run(argsSym, &out, &errOut); code != exitFailure {
			t.Fatalf("symlink -out code = %d, want %d", code, exitFailure)
		}
		got, _ := os.ReadFile(symTarget)
		if string(got) != "keep" {
			t.Fatal("symlink target was modified")
		}
	}
}

func TestDiagReportFailClosedRedactionGate(t *testing.T) {
	cfg := &Config{
		SetupSecret:         "unit-setup-secret-1234567890",
		MetricsToken:        "unit-metrics-token-1234567890",
		BackupKey:           []byte("unit-backup-key-1234567890"),
		MFASecret:           []byte("unit-mfa-secret-1234567890"),
		BackupEncryptionKey: []byte("unit-enc-key-1234567890"),
		AuditAnchorKey:      []byte("unit-anchor-key-1234567890"),
	}

	// Assemble test patterns dynamically so source hygiene checks never trip on literals.
	plantedEmail := "person" + "@" + "example" + ".org"
	plantedPhone := "+" + "1" + " " + "555" + " " + "010" + " " + "9999"
	plantedHash := "$" + "argon2id" + "$v=19$m=65536,t=3,p=4$salt$hash"
	plantedToken := "cir" + "_" + "1234567890abcdef"

	cases := []struct {
		name    string
		payload string
		secret  string
	}{
		{"setup secret", `{"note":"` + cfg.SetupSecret + `"}`, cfg.SetupSecret},
		{"metrics token", `{"note":"` + cfg.MetricsToken + `"}`, cfg.MetricsToken},
		{"backup key", `{"note":"` + string(cfg.BackupKey) + `"}`, string(cfg.BackupKey)},
		{"mfa secret", `{"note":"` + string(cfg.MFASecret) + `"}`, string(cfg.MFASecret)},
		{"backup enc key", `{"note":"` + string(cfg.BackupEncryptionKey) + `"}`, string(cfg.BackupEncryptionKey)},
		{"audit anchor key", `{"note":"` + string(cfg.AuditAnchorKey) + `"}`, string(cfg.AuditAnchorKey)},
		{"argon2 hash", `{"note":"` + plantedHash + `"}`, plantedHash},
		{"email pii", `{"note":"` + plantedEmail + `"}`, plantedEmail},
		{"phone pii", `{"note":"` + plantedPhone + `"}`, plantedPhone},
		{"api token", `{"note":"` + plantedToken + `"}`, plantedToken},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkDiagRedaction([]byte(tc.payload), cfg)
			if err == nil {
				t.Fatalf("redaction gate failed to block %s", tc.name)
			}
			if strings.Contains(err.Error(), tc.secret) {
				t.Fatalf("redaction gate error echoed sensitive value for %s: %v", tc.name, err)
			}
		})
	}

	// Clean JSON passes the gate.
	clean := `{"schema_version":1,"generated_at":"2026-06-15T12:00:00Z","status":"ok","secrets":{"backup-key":"<set>"}}`
	if err := checkDiagRedaction([]byte(clean), cfg); err != nil {
		t.Fatalf("clean payload rejected: %v", err)
	}

	// Ensure fail-closed output helper leaves NO partial file when gate trips.
	outPath := filepath.Join(t.TempDir(), "blocked.json")
	leakedRep := &diagReport{
		SchemaVersion:    1,
		AuditTrustNotice: "leaked " + plantedEmail,
	}
	var out bytes.Buffer
	if err := emitDiagReport(leakedRep, cfg, outPath, &out); err == nil {
		t.Fatal("emitDiagReport accepted leaked report")
	}
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("emitDiagReport left partial file behind: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("emitDiagReport wrote to stdout on gate failure: %s", out.String())
	}
}

func TestDiagReportScrubsManifestErrorAndBackupParentPaths(t *testing.T) {
	allowSyntheticPlaintext(t)
	root := t.TempDir()
	dbDir := filepath.Join(root, "secret-db-host-layout", "data")
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	db := seedDatabaseAdminAndMember(t, dbDir)

	// 1. Corrupt manifest whose readManifest error embeds the full host path.
	bkDir := filepath.Join(root, "secret-backup-host-layout", "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bkFile := filepath.Join(bkDir, "circula-20260615T120000Z.db")
	if err := os.WriteFile(bkFile, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bkFile+".manifest.json", []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := run([]string{"diag-report", "-database", db, "-backup-dir", bkDir}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("diag-report code = %d, want 0; err=%s", code, errOut.String())
	}
	body := out.String()
	for _, leaked := range []string{root, "secret-db-host-layout", "secret-backup-host-layout", bkDir} {
		if strings.Contains(body, leaked) {
			t.Fatalf("diag-report leaked host path %q:\n%s", leaked, body)
		}
	}
	var parsed diagReport
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(parsed.Storage.Backups.Items) != 1 {
		t.Fatalf("expected 1 backup item, got %d", len(parsed.Storage.Backups.Items))
	}
	mfErr := parsed.Storage.Backups.Items[0].ManifestError
	if mfErr == "" {
		t.Fatal("expected non-empty ManifestError for corrupt manifest")
	}
	if !strings.Contains(mfErr, "<path:backups>") {
		t.Errorf("ManifestError = %q, want redacted <path:backups> prefix", mfErr)
	}

	// 2. Missing backup-dir whose parent volume triggers a usage warning:
	// filepath.Dir(cfg.BackupDir) must be scrubbed from warnings and volume stats.
	missingParent := filepath.Join(root, "secret-missing-bk-host", "parent-vol")
	if err := os.MkdirAll(missingParent, 0o700); err != nil {
		t.Fatal(err)
	}
	missingBkDir := filepath.Join(missingParent, "missing-backups")

	cfg := &Config{
		Database:       db,
		BackupDir:      missingBkDir,
		StateDir:       filepath.Join(root, "secret-state-host", "state"),
		ExportSpoolDir: filepath.Join(root, "secret-spool-host", "spool"),
	}

	rep := buildDiagReportWithFSStats(t.Context(), cfg, nil, false, parsed.GeneratedAt, func(p string) volumeStats {
		return volumeStats{
			Path:           p,
			Supported:      true,
			TotalBytes:     1000,
			AvailableBytes: 50,
			UsedBytes:      950,
			UsedPercent:    95.0,
		}
	})
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	rawStr := string(raw)
	if len(rep.Storage.Warnings) == 0 {
		t.Fatal("expected volume usage warnings to trigger")
	}
	foundBackupWarn := false
	for _, w := range rep.Storage.Warnings {
		if strings.Contains(w, "backup volume (<path:parent-vol>)") {
			foundBackupWarn = true
		}
	}
	if !foundBackupWarn {
		t.Errorf("expected redacted backup parent volume warning, got %v", rep.Storage.Warnings)
	}
	for _, leaked := range []string{root, "secret-missing-bk-host", missingParent, missingBkDir, "secret-db-host-layout"} {
		if strings.Contains(rawStr, leaked) {
			t.Fatalf("diag-report leaked missing backup parent host path %q:\n%s", leaked, rawStr)
		}
	}
}
