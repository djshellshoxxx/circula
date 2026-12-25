package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/store"
)

func seedCLIFixture(t *testing.T) (dbPath, netID, memberID string, fixedTime time.Time) {
	t.Helper()
	ctx := context.Background()
	fixedTime = time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	dbPath = filepath.Join(t.TempDir(), "cli-privacy.db")
	netID = "net-cli-001"
	memberID = "m-cli-alpha"

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	pol := domain.DefaultPolicy()
	pol.CurrencyName = "hours"
	pol.DefaultCreditLimit = 3000

	err = st.Update(ctx, func(tx store.Tx) error {
		if err := tx.InsertPerson(&domain.Person{ID: "p-cli-1", Login: "cli1@example.test", CreatedAt: fixedTime}, "h1"); err != nil {
			return err
		}
		if err := tx.InsertPerson(&domain.Person{ID: "p-cli-2", Login: "cli2@example.test", CreatedAt: fixedTime}, "h2"); err != nil {
			return err
		}
		if err := tx.InsertNetwork(&domain.Network{ID: netID, Name: "CLI Coop", Slug: "cli-coop", Status: domain.NetworkActive, CreatedAt: fixedTime}); err != nil {
			return err
		}
		if err := tx.AppendPolicy(netID, 1, pol, "", "", fixedTime); err != nil {
			return err
		}
		if err := tx.InsertMember(&domain.Member{
			ID: memberID, NetworkID: netID, PersonID: "p-cli-1", DisplayName: "CLI Alpha",
			Status: domain.MemberActive, JoinMethod: "founder", JoinedAt: fixedTime,
		}); err != nil {
			return err
		}
		if err := tx.InsertMember(&domain.Member{
			ID: "m-cli-beta", NetworkID: netID, PersonID: "p-cli-2", DisplayName: "CLI Beta",
			Status: domain.MemberActive, JoinMethod: "invite", JoinedAt: fixedTime,
		}); err != nil {
			return err
		}
		if err := tx.InsertAccount(&domain.Account{ID: "acc-cli-1", NetworkID: netID, MemberID: memberID}); err != nil {
			return err
		}
		if err := tx.InsertAccount(&domain.Account{ID: "acc-cli-2", NetworkID: netID, MemberID: "m-cli-beta"}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("seed cli db: %v", err)
	}
	_ = st.Close()

	rawDB, err := openRaw(dbPath)
	if err != nil {
		t.Fatalf("openRaw: %v", err)
	}
	defer func() { _ = rawDB.Close() }()

	oldMs := fixedTime.Add(-45 * 24 * time.Hour).UnixMilli()
	h1 := strings.Repeat("1", 64)
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO audit_events(id, network_id, seq, occurred_at, actor_type, actor_id, action, target_type, target_id, prev_hash, hash) VALUES ('aud-cli-1', ?, 1, ?, 'member', ?, 'member.joined', 'member', ?, '', ?)`, netID, oldMs, memberID, memberID, h1); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO audit_heads(network_id, seq, hash) VALUES (?, 1, ?)`, netID, h1); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO idempotency_keys(network_id, actor_id, operation, key, fingerprint, result_ref, created_at, expires_at) VALUES (?, ?, 'trade', 'k-exp', 'fp', 'res', ?, ?)`, netID, memberID, oldMs-1000, oldMs); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.ExecContext(ctx, `INSERT INTO idempotency_keys(network_id, actor_id, operation, key, fingerprint, result_ref, created_at, expires_at) VALUES (?, ?, 'trade', 'k-live', 'fp2', 'res2', ?, ?)`, netID, memberID, fixedTime.UnixMilli(), fixedTime.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	return dbPath, netID, memberID, fixedTime
}

func writeSeedFile(t *testing.T, dir, name string, start byte) (path string, raw []byte) {
	t.Helper()
	raw = make([]byte, 32)
	for i := range raw {
		raw[i] = start + byte(i)
	}
	path = filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(hex.EncodeToString(raw)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, raw
}

func TestAGPrivacyHelpWithoutDB(t *testing.T) {
	missingDB := filepath.Join(t.TempDir(), "must-not-exist.db")
	t.Setenv(envName("database"), missingDB)
	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")

	for _, cmd := range []string{"disclosure-export", "disclosure-verify", "witness-anchor", "retention-enforce"} {
		for _, fl := range []string{"-h", "--help"} {
			var out, errOut bytes.Buffer
			code := run([]string{cmd, fl}, &out, &errOut)
			if code != exitOK {
				t.Errorf("circula %s %s: exit=%d want=%d stderr=%q", cmd, fl, code, exitOK, errOut.String())
			}
			if _, err := os.Stat(missingDB); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("circula %s %s touched DB path %s", cmd, fl, missingDB)
			}
		}
	}
}

func TestAGPrivacyDisclosureExportAndVerifyCLI(t *testing.T) {
	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")
	dir := t.TempDir()
	dbPath, netID, memberID, fixedTime := seedCLIFixture(t)
	signKeyPath, signSeed := writeSeedFile(t, dir, "sign.key", 0x10)
	scopeKeyPath, _ := writeSeedFile(t, dir, "scope.key", 0x20)
	signer, err := disclosure.NewBundleSigner("circula-issuer", signSeed)
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()

	bundlePath := filepath.Join(dir, "bundle.json")
	atStr := fixedTime.Format(time.RFC3339)

	// Missing -subject-consent must fail closed.
	var out, errOut bytes.Buffer
	code := run([]string{
		"disclosure-export",
		"-database", dbPath,
		"-network", netID,
		"-member", memberID,
		"-purpose", "balance_attestation",
		"-audience", "cli-auditor",
		"-fields", "pseudonym,balance",
		"-sign-key-file", signKeyPath,
		"-scope-key-file", scopeKeyPath,
		"-at", atStr,
	}, &out, &errOut)
	if code == exitOK {
		t.Fatalf("expected failure without -subject-consent, got stdout=%s", out.String())
	}

	// -break-glass must fail closed unconditionally.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"disclosure-export",
		"-database", dbPath,
		"-network", netID,
		"-member", memberID,
		"-purpose", "balance_attestation",
		"-audience", "cli-auditor",
		"-fields", "pseudonym,balance",
		"-sign-key-file", signKeyPath,
		"-scope-key-file", scopeKeyPath,
		"-subject-consent",
		"-break-glass",
		"-at", atStr,
	}, &out, &errOut)
	if code == exitOK || !strings.Contains(errOut.String(), "denied_break_glass") {
		t.Fatalf("expected break-glass refusal, code=%d stderr=%q", code, errOut.String())
	}

	// Export with 2h delay embargo succeeds.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"disclosure-export",
		"-database", dbPath,
		"-network", netID,
		"-member", memberID,
		"-purpose", "balance_attestation",
		"-audience", "cli-auditor",
		"-fields", "pseudonym,balance",
		"-sign-key-file", signKeyPath,
		"-scope-key-file", scopeKeyPath,
		"-delay", "2h",
		"-subject-consent",
		"-out", bundlePath,
		"-at", atStr,
		"-json",
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("disclosure-export failed: code=%d stderr=%q", code, errOut.String())
	}

	// Verify offline with a non-existent DB path: before delay must fail, at/after delay must succeed.
	t.Setenv(envName("database"), filepath.Join(dir, "offline-no-db.db"))

	out.Reset()
	errOut.Reset()
	code = run([]string{
		"disclosure-verify",
		"-in", bundlePath,
		"-pubkey-hex", signer.PublicKeyHex(),
		"-expected-purpose", "balance_attestation",
		"-expected-audience", "cli-auditor",
		"-at", fixedTime.Add(1 * time.Hour).Format(time.RFC3339),
		"-json",
	}, &out, &errOut)
	if code == exitOK {
		t.Fatalf("expected delayed bundle verification to fail before embargo, stdout=%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{
		"disclosure-verify",
		"-in", bundlePath,
		"-pubkey-hex", signer.PublicKeyHex(),
		"-expected-purpose", "balance_attestation",
		"-expected-audience", "cli-auditor",
		"-at", fixedTime.Add(2 * time.Hour).Format(time.RFC3339),
		"-json",
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("disclosure-verify failed after embargo: code=%d stderr=%q stdout=%q", code, errOut.String(), out.String())
	}
	var vr struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(out.Bytes(), &vr); err != nil || !vr.OK {
		t.Fatalf("unexpected verify json: %s (err=%v)", out.String(), err)
	}

	// Wrong audience must fail closed.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"disclosure-verify",
		"-in", bundlePath,
		"-pubkey-hex", signer.PublicKeyHex(),
		"-expected-audience", "wrong-auditor",
		"-at", fixedTime.Add(2 * time.Hour).Format(time.RFC3339),
	}, &out, &errOut)
	if code == exitOK {
		t.Fatal("expected audience mismatch to fail")
	}
}

func TestAGPrivacyWitnessAnchorAndRetentionCLI(t *testing.T) {
	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")
	dir := t.TempDir()
	dbPath, netID, _, fixedTime := seedCLIFixture(t)
	atStr := fixedTime.Format(time.RFC3339)

	k1, _ := writeSeedFile(t, dir, "w1.key", 0x31)
	k2, _ := writeSeedFile(t, dir, "w2.key", 0x41)
	k3, _ := writeSeedFile(t, dir, "w3.key", 0x51)
	saltHex := hex.EncodeToString(bytes.Repeat([]byte{0x5a}, 32))
	storePath := filepath.Join(dir, "witness-anchors.ndjson")

	var out, errOut bytes.Buffer
	code := run([]string{
		"witness-anchor",
		"-database", dbPath,
		"-network", netID,
		"-scope-salt-hex", saltHex,
		"-witness-keys", "w1=" + k1 + ",w2=" + k2 + ",w3=" + k3,
		"-quorum", "2",
		"-store", storePath,
		"-at", atStr,
		"-json",
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("witness-anchor failed: code=%d stderr=%q", code, errOut.String())
	}
	if strings.Contains(out.String(), netID) || strings.Contains(out.String(), "CLI Coop") {
		t.Fatalf("witness-anchor JSON leaked network identity: %s", out.String())
	}

	// Verify anchor store file exists and also hides network identity.
	rawStore, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawStore), netID) || strings.Contains(string(rawStore), "CLI Alpha") {
		t.Fatalf("anchor store file leaked private identity: %s", string(rawStore))
	}

	// Second non-advancing anchor call fails cleanly (duplicate checkpoint).
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"witness-anchor",
		"-database", dbPath,
		"-network", netID,
		"-scope-salt-hex", saltHex,
		"-witness-keys", "w1=" + k1 + ",w2=" + k2 + ",w3=" + k3,
		"-quorum", "2",
		"-store", storePath,
		"-at", atStr,
	}, &out, &errOut)
	if code == exitOK {
		t.Fatal("expected duplicate non-advancing witness anchor to fail")
	}

	// retention-enforce requires -operator.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"retention-enforce",
		"-database", dbPath,
		"-class", "expired_idempotency",
		"-days", "30",
	}, &out, &errOut)
	if code != exitUsage {
		t.Fatalf("expected exitUsage without -operator, got %d stderr=%q", code, errOut.String())
	}

	// retention-enforce -dry-run reports 1 eligible row without deleting.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"retention-enforce",
		"-database", dbPath,
		"-class", "expired_idempotency",
		"-days", "30",
		"-operator", "op-cli",
		"-dry-run",
		"-at", atStr,
		"-json",
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("retention-enforce dry-run failed: code=%d stderr=%q", code, errOut.String())
	}
	var dryRep struct {
		DryRun        bool  `json:"dry_run"`
		RecordsPruned int64 `json:"records_pruned"`
	}
	if err := json.Unmarshal(out.Bytes(), &dryRep); err != nil || !dryRep.DryRun || dryRep.RecordsPruned != 1 {
		t.Fatalf("unexpected dry-run JSON: %s (err=%v)", out.String(), err)
	}

	// retention-enforce real run prunes 1 row.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"retention-enforce",
		"-database", dbPath,
		"-class", "expired_idempotency",
		"-days", "30",
		"-operator", "op-cli",
		"-at", atStr,
		"-json",
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("retention-enforce failed: code=%d stderr=%q", code, errOut.String())
	}
	var realRep struct {
		DryRun        bool  `json:"dry_run"`
		RecordsPruned int64 `json:"records_pruned"`
	}
	if err := json.Unmarshal(out.Bytes(), &realRep); err != nil || realRep.DryRun || realRep.RecordsPruned != 1 {
		t.Fatalf("unexpected retention JSON: %s (err=%v)", out.String(), err)
	}
}
