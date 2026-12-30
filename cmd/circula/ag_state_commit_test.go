package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

func seedTestDB(t *testing.T) (dbPath string, netSlug string, netID string) {
	t.Helper()
	ctx := context.Background()
	dbPath = filepath.Join(t.TempDir(), "circula.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	clk := &testutil.Clock{}
	clk.Advance(time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC).Sub(time.Time{}))
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &testutil.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatalf("service.New: %v", err)
	}
	adminP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 10000
	net, _, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name:               "CLI State Net",
		Slug:               "cli-net",
		Policy:             &pol,
		CreatorDisplayName: "Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	net, err = svc.ActivateNetwork(ctx, admin, net.ID)
	if err != nil {
		t.Fatal(err)
	}
	mkMember := func(login string) (domain.Actor, *domain.Member) {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"})
		if err != nil {
			t.Fatal(err)
		}
		a := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		tok, _, err := svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{})
		if err != nil {
			t.Fatal(err)
		}
		m, err := svc.RedeemInvitation(ctx, a, tok, login)
		if err != nil {
			t.Fatal(err)
		}
		return a, m
	}
	alice, _ := mkMember("alice")
	bob, bobM := mkMember("bob")

	tx1, err := svc.ProposeTransaction(ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         750,
		IdempotencyKey: "cli-k1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AcceptTransaction(ctx, bob, net.ID, service.TxRef{TxID: tx1.ID, IdempotencyKey: "cli-k2"}); err != nil {
		t.Fatal(err)
	}
	return dbPath, net.Slug, net.ID
}

func writeSyntheticSignerFiles(t *testing.T, dir, signerID string, fill byte) (seedPath, pubkeysPath string, signer *statecommit.Ed25519CheckpointSigner) {
	t.Helper()
	var seed [ed25519.SeedSize]byte
	for i := range seed {
		seed[i] = fill + byte(i)
	}
	var err error
	signer, err = statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed, signerID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(signer.Close)

	seedPath = filepath.Join(dir, signerID+".seed")
	if err := os.WriteFile(seedPath, []byte(hex.EncodeToString(seed[:])+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pubkeysPath = filepath.Join(dir, signerID+".pubkeys.json")
	pubJSON, err := json.Marshal(map[string]string{
		"signer_id":      signerID,
		"public_key_hex": signer.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pubkeysPath, pubJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	return seedPath, pubkeysPath, signer
}

func TestAGStateCLIHelp(t *testing.T) {
	missingDB := filepath.Join(t.TempDir(), "does-not-exist.db")
	t.Setenv(envName("database"), missingDB)

	cmds := []string{"state-commit", "state-reconcile", "evidence-export", "state-verify-offline"}
	for _, cmd := range cmds {
		for _, flag := range []string{"-h", "--help"} {
			var out, errBuf bytes.Buffer
			code := run([]string{cmd, flag}, &out, &errBuf)
			if code != exitOK {
				t.Fatalf("circula %s %s: exit=%d want=%d stderr=%s", cmd, flag, code, exitOK, errBuf.String())
			}
			if out.Len() == 0 && errBuf.Len() == 0 {
				t.Fatalf("circula %s %s produced no output", cmd, flag)
			}
			if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
				t.Fatalf("circula %s %s touched database %s", cmd, flag, missingDB)
			}
		}
	}
}

func TestAGStateCommitReconcileAndOfflineExportCLI(t *testing.T) {
	dbPath, netSlug, _ := seedTestDB(t)
	work := t.TempDir()
	seedPath, pubkeysPath, _ := writeSyntheticSignerFiles(t, work, "witness-cli", 0x25)
	cpLogPath := filepath.Join(work, "checkpoints.jsonl")
	commitOutPath := filepath.Join(work, "commit.json")
	bundlePath := filepath.Join(work, "bundle.json")
	snapPath := filepath.Join(work, "snapshot.json")
	stateCPPath := filepath.Join(work, "state-checkpoint.json")

	// Clear env DB to prove flags work explicitly and offline command uses zero DB.
	t.Setenv(envName("database"), "")
	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")

	// 1. state-commit + sign + append checkpoint log.
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"state-commit",
		"-database", dbPath,
		"-network", netSlug,
		"-instance-id", "inst-cli",
		"-sign-key-file", seedPath,
		"-signer-id", "witness-cli",
		"-backup-seq", "1",
		"-append-checkpoints", cpLogPath,
		"-out", commitOutPath,
		"-json",
	}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("state-commit exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var commitOut stateCommitCLIOutput
	if err := json.Unmarshal(stdout.Bytes(), &commitOut); err != nil {
		t.Fatalf("decode state-commit JSON: %v", err)
	}
	if len(commitOut.Reports) != 1 || !commitOut.Reports[0].VerificationResult.OK || commitOut.SignedCheckpoint == nil {
		t.Fatalf("unexpected state-commit output: %+v", commitOut)
	}

	// 2. state-reconcile against external checkpoint log.
	stdout.Reset()
	stderr.Reset()
	code = run([]string{
		"state-reconcile",
		"-database", dbPath,
		"-checkpoints", cpLogPath,
		"-pubkeys", pubkeysPath,
		"-network", netSlug,
		"-instance-id", "inst-cli",
		"-json",
	}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("state-reconcile exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var recRep statebridge.CheckpointReconcileReport
	if err := json.Unmarshal(stdout.Bytes(), &recRep); err != nil {
		t.Fatalf("decode state-reconcile JSON: %v", err)
	}
	if !recRep.VerificationResult.OK || recRep.VerificationResult.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("unexpected reconcile result: %+v", recRep.VerificationResult)
	}
	if len(recRep.GuaranteeBoundary.Prevention) == 0 || len(recRep.GuaranteeBoundary.Detection) == 0 || len(recRep.GuaranteeBoundary.Recovery) == 0 {
		t.Fatalf("missing guarantee boundaries: %+v", recRep.GuaranteeBoundary)
	}

	// 3. evidence-export in all 3 formats (bundle, snapshot, state-checkpoint).
	for _, tc := range []struct {
		format string
		out    string
		sign   bool
	}{
		{"bundle", bundlePath, true},
		{"snapshot", snapPath, false},
		{"state-checkpoint", stateCPPath, true},
	} {
		args := []string{
			"evidence-export",
			"-database", dbPath,
			"-network", netSlug,
			"-instance-id", "inst-cli",
			"-format", tc.format,
			"-out", tc.out,
		}
		if tc.sign {
			args = append(args, "-sign-key-file", seedPath, "-signer-id", "witness-cli", "-backup-seq", "1")
		}
		stdout.Reset()
		stderr.Reset()
		if code := run(args, &stdout, &stderr); code != exitOK {
			t.Fatalf("evidence-export %s exit=%d stderr=%s", tc.format, code, stderr.String())
		}
	}

	// 4. state-verify-offline with ZERO database access.
	stdout.Reset()
	stderr.Reset()
	code = run([]string{
		"state-verify-offline",
		"-in", bundlePath,
		"-pubkeys", pubkeysPath,
		"-json",
	}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("state-verify-offline exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var offRes verifyevidence.VerificationResult
	if err := json.Unmarshal(stdout.Bytes(), &offRes); err != nil {
		t.Fatalf("decode offline result: %v", err)
	}
	if !offRes.OK || offRes.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("unexpected offline result: %+v", offRes)
	}

	// 5. Verify snapshot and state-checkpoint outputs directly with cmd/circula-verify-proto.
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	cmdSnap := exec.Command("go", "run", "./cmd/circula-verify-proto", "snapshot", snapPath)
	cmdSnap.Dir = repoRoot
	if out, err := cmdSnap.CombinedOutput(); err != nil {
		t.Fatalf("circula-verify-proto snapshot failed: %v\n%s", err, string(out))
	}
	cmdCP := exec.Command("go", "run", "./cmd/circula-verify-proto", "state-checkpoint", "-checkpoint-keys", pubkeysPath, stateCPPath)
	cmdCP.Dir = repoRoot
	if out, err := cmdCP.CombinedOutput(); err != nil {
		t.Fatalf("circula-verify-proto state-checkpoint failed: %v\n%s", err, string(out))
	}

	// 6. Tampered export fails closed with non-zero exitLedgerFailed.
	rawBundle, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	var exp statebridge.AuthenticatedStateExport
	if err := json.Unmarshal(rawBundle, &exp); err != nil {
		t.Fatal(err)
	}
	exp.Snapshot.Accounts[0].Balance += 99
	tamperedBundle := filepath.Join(work, "tampered.json")
	tb, _ := json.Marshal(exp)
	if err := os.WriteFile(tamperedBundle, tb, 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"state-verify-offline", "-in", tamperedBundle, "-pubkeys", pubkeysPath}, &stdout, &stderr); code != exitLedgerFailed {
		t.Fatalf("tampered state-verify-offline exit=%d want=%d stdout=%s stderr=%s", code, exitLedgerFailed, stdout.String(), stderr.String())
	}

	// 7. Unknown field in bundle fails closed.
	unknownFieldBundle := filepath.Join(work, "unknown.json")
	if err := os.WriteFile(unknownFieldBundle, []byte(strings.Replace(string(rawBundle), "{", `{"evil":true,`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"state-verify-offline", "-in", unknownFieldBundle}, &stdout, &stderr); code != exitFailure {
		t.Fatalf("unknown field state-verify-offline exit=%d want=%d", code, exitFailure)
	}

	// 8. Tampered SQLite causes non-zero exitLedgerFailed for state-commit and state-reconcile.
	rawDB, err := store.OpenRaw(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rawDB.Close() }()
	if _, err := rawDB.Exec(`UPDATE accounts SET balance = balance + 42 WHERE id = (SELECT id FROM accounts WHERE is_system = 0 ORDER BY id LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"state-commit", "-database", dbPath, "-network", netSlug, "-instance-id", "inst-cli"}, &stdout, &stderr); code != exitLedgerFailed {
		t.Fatalf("tampered state-commit exit=%d want=%d stdout=%s stderr=%s", code, exitLedgerFailed, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{
		"state-reconcile",
		"-database", dbPath,
		"-checkpoints", cpLogPath,
		"-pubkeys", pubkeysPath,
		"-network", netSlug,
		"-instance-id", "inst-cli",
	}, &stdout, &stderr); code != exitLedgerFailed {
		t.Fatalf("tampered state-reconcile exit=%d want=%d stdout=%s stderr=%s", code, exitLedgerFailed, stdout.String(), stderr.String())
	}
}

func TestAGStateQuorumOverrideCannotWeakenPolicy(t *testing.T) {
	dir := t.TempDir()
	_, _, w1 := writeSyntheticSignerFiles(t, dir, "w1", 0x11)
	_, _, w2 := writeSyntheticSignerFiles(t, dir, "w2", 0x22)
	_, _, w3 := writeSyntheticSignerFiles(t, dir, "w3", 0x33)
	qPath := filepath.Join(dir, "quorum.json")
	b, _ := json.Marshal(map[string]any{
		"threshold": 2,
		"signers": map[string]string{
			"w1": w1.PublicKey().Hex(),
			"w2": w2.PublicKey().Hex(),
			"w3": w3.PublicKey().Hex(),
		},
	})
	if err := os.WriteFile(qPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTrustedKeysWithQuorum(qPath, 1); err == nil {
		t.Fatal("expected -quorum=1 to be rejected when pubkeys policy requires threshold 2")
	}
	k, err := loadTrustedKeysWithQuorum(qPath, 3)
	if err != nil || k.Threshold != 3 {
		t.Fatalf("expected strengthening to 3 to succeed, got k=%+v err=%v", k, err)
	}
}
