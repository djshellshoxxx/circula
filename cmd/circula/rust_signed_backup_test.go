package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRustSignedBackupLive verifies an actual Go snapshot and its sidecar
// through the Rust CLI. Ordinary Go-only builds need no Rust installation.
func TestRustSignedBackupLive(t *testing.T) {
	if os.Getenv("CIRCULA_RUST_BACKUP_LIVE") != "1" {
		t.Skip("enabled by scripts/run-protocol-conformance.sh --with-rust")
	}
	db := seedDatabase(t, t.TempDir())
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	cfg := testConfigFor(db)
	dir := t.TempDir()
	dest := filepath.Join(dir, "snapshot.db.enc")
	enc := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32))
	keys := snapshotKeys{Sign: rollbackTestKey, Encrypt: []byte(enc), RollbackAnchorPath: RollbackAnchorPath(dir)}
	m, err := snapshotWith(t.Context(), raw, dest, "manual", rollbackTestBaseTime, func(ctx context.Context, path string) (LedgerSummary, error) {
		return verifyFile(ctx, path, cfg)
	}, keys)
	if err != nil {
		t.Fatal(err)
	}
	if m.BackupSeq != 1 || m.HMACVersion != manifestHMACVersion || !m.Encrypted {
		t.Fatal("expected a sequenced, signed and encrypted Go snapshot")
	}
	wrongKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x43}, 32))
	keyFile := writeSecret(t, enc, 0o600)
	signerFile := writeSecret(t, string(keys.Sign), 0o600)
	manifest := dest + ".manifest.json"
	// Pass only file names to the process. Never log CLI output or key bytes.
	verify := func(name, decryptionKey, sidecar, signer, finding string, anchorArgs ...string) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "cargo", "run", "--locked", "--quiet", "-p", "circula-verify", "--",
				"verify-backup", "--file", dest, "--key-file", decryptionKey, "--manifest", sidecar, "--manifest-key-file", signer)
			cmd.Args = append(cmd.Args, anchorArgs...)
			cmd.Dir = "../../sdk/rust"
			out, err := cmd.Output()
			if cmd.ProcessState == nil || (err != nil && cmd.ProcessState.ExitCode() != 1) {
				t.Fatalf("Rust verifier failed to run: %v", err)
			}
			if bytes.Contains(out, keys.Sign) || bytes.Contains(out, keys.Encrypt) || bytes.Contains(out, rollbackOtherKey) || bytes.Contains(out, []byte(wrongKey)) {
				t.Fatal("verifier exposed key material")
			}
			var report struct {
				Kind     string
				OK       bool
				Findings []string
				Details  struct {
					RollbackChecked bool   `json:"rollback_checked"`
					Version         string `json:"hmac_version"`
					Seq             int64  `json:"backup_seq"`
					Bytes           int64
					PlaintextBytes  int64 `json:"plaintext_bytes"`
				}
			}
			if json.Unmarshal(out, &report) != nil || report.Kind != "signed-backup" {
				t.Fatal("expected a structured signed-backup report")
			}
			if finding != "" {
				if err == nil || report.OK || len(report.Findings) != 1 || report.Findings[0] != finding {
					t.Fatalf("expected rejection at %s", finding)
				}
				return
			}
			d := report.Details
			if err != nil || !report.OK || len(report.Findings) != 0 || d.Version != "v2" ||
				d.RollbackChecked != (len(anchorArgs) > 0) || d.Seq != m.BackupSeq || d.Bytes != m.Bytes || d.PlaintextBytes != m.PlaintextBytes {
				t.Fatal("Rust did not authenticate the Go snapshot with matching metadata")
			}
		})
	}
	verify("valid", keyFile, manifest, signerFile, "")
	verify("anchored", keyFile, manifest, signerFile, "", "--rollback-anchor", keys.RollbackAnchorPath)
	newer := *m
	newer.BackupSeq++
	newer.HMAC = manifestMAC(&newer, keys.Sign)
	if _, err := AdvanceRollbackAnchor(keys.RollbackAnchorPath, &newer, keys.Sign); err != nil {
		t.Fatal(err)
	}
	verify("stale-snapshot", keyFile, manifest, signerFile, "backup sequence or timestamp regressed", "--rollback-anchor", keys.RollbackAnchorPath)
	verify("wrong-decryption-key", writeSecret(t, wrongKey, 0o600), manifest, signerFile,
		"decryption failed: wrong backup-encryption-key, or the backup was altered")
	verify("wrong-signer", keyFile, manifest, writeSecret(t, string(rollbackOtherKey), 0o600), "backup manifest authentication failed")
	changed := *m
	changed.BackupSeq++
	changedPath := filepath.Join(dir, "changed-seq.json")
	if err := writeManifest(changedPath, &changed); err != nil {
		t.Fatal(err)
	}
	verify("changed-sequence", keyFile, changedPath, signerFile, "backup manifest authentication failed")

	// Use the real Go signer to isolate each digest check from signature failures.
	for _, layer := range []string{"ciphertext", "plaintext"} {
		bad := *m
		if layer == "ciphertext" {
			bad.SHA256 = strings.Repeat("0", 64)
		} else {
			bad.PlaintextSHA256 = strings.Repeat("0", 64)
		}
		bad.HMAC = manifestMAC(&bad, keys.Sign)
		sidecar := filepath.Join(dir, layer+".json")
		if err := writeManifest(sidecar, &bad); err != nil {
			t.Fatal(err)
		}
		verify(layer, keyFile, sidecar, signerFile, layer+" length or SHA-256 mismatch")
	}
}
