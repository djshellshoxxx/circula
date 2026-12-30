package disclosure

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupThreeWitnesses(t *testing.T) ([]*Ed25519WitnessCosigner, *QuorumWitnessCoordinator) {
	t.Helper()
	w1, err := NewEd25519WitnessCosigner("witness-alpha-01", detSalt("witness-seed-1"))
	if err != nil {
		t.Fatalf("w1: %v", err)
	}
	w2, err := NewEd25519WitnessCosigner("witness-beta-02", detSalt("witness-seed-2"))
	if err != nil {
		t.Fatalf("w2: %v", err)
	}
	w3, err := NewEd25519WitnessCosigner("witness-gamma-03", detSalt("witness-seed-3"))
	if err != nil {
		t.Fatalf("w3: %v", err)
	}
	coord, err := NewQuorumWitnessCoordinator(2, []TrustedWitness{
		{WitnessID: w1.WitnessID(), PublicKey: w1.PublicKey()},
		{WitnessID: w2.WitnessID(), PublicKey: w2.PublicKey()},
		{WitnessID: w3.WitnessID(), PublicKey: w3.PublicKey()},
	})
	if err != nil {
		t.Fatalf("NewQuorumWitnessCoordinator: %v", err)
	}
	return []*Ed25519WitnessCosigner{w1, w2, w3}, coord
}

func makeSummary(scopeID string, auditSeq, ledgerSeq, backupSeq int64, auditLabel, stateLabel string) WitnessCheckpointSummary {
	auditHash := ""
	if auditSeq > 0 {
		auditHash = detHex64(auditLabel)
	}
	return WitnessCheckpointSummary{
		SchemaVersion:  WitnessAnchorSchemaV1,
		BlindedScopeID: scopeID,
		AuditSeq:       auditSeq,
		AuditHash:      auditHash,
		LedgerSeq:      ledgerSeq,
		BackupSeq:      backupSeq,
		StateRoot:      detHex64(stateLabel),
		CreatedAtMs:    1765886400000 + auditSeq*1000,
	}
}

func TestBlindedScopeID(t *testing.T) {
	netID := "01950000-0000-7000-8000-000000000010"
	salt1 := detSalt("scope-salt-1")
	salt2 := detSalt("scope-salt-2")

	id1, err := BlindedScopeID(netID, salt1)
	if err != nil {
		t.Fatalf("BlindedScopeID: %v", err)
	}
	// Independently verify exact formula.
	var pre []byte
	pre = append(pre, "circula.witness.scope.v1\n"...)
	pre = binary.BigEndian.AppendUint64(pre, uint64(len(salt1)))
	pre = append(pre, salt1...)
	pre = binary.BigEndian.AppendUint64(pre, uint64(len(netID)))
	pre = append(pre, netID...)
	want := sha256.Sum256(pre)
	if id1 != hex.EncodeToString(want[:]) {
		t.Fatalf("BlindedScopeID mismatch: got %s want %x", id1, want)
	}

	id2, err := BlindedScopeID(netID, salt2)
	if err != nil {
		t.Fatalf("BlindedScopeID 2: %v", err)
	}
	if id1 == id2 {
		t.Fatalf("different scope salts must unlink the same networkID")
	}

	if _, err := BlindedScopeID("", salt1); err == nil {
		t.Fatalf("expected error for empty networkID")
	}
	if _, err := BlindedScopeID(netID, salt1[:16]); !errors.Is(err, ErrInvalidSaltLength) {
		t.Fatalf("expected ErrInvalidSaltLength, got %v", err)
	}
	if _, err := BlindedScopeID(netID, make([]byte, 32)); !errors.Is(err, ErrWeakSalt) {
		t.Fatalf("expected ErrWeakSalt, got %v", err)
	}
}

func TestEd25519WitnessCosignerCloseAndRedaction(t *testing.T) {
	seed := detSalt("witness-zeroize")
	w, err := NewEd25519WitnessCosigner("witness-close-01", seed)
	if err != nil {
		t.Fatalf("NewEd25519WitnessCosigner: %v", err)
	}
	if !strings.Contains(w.String(), "[REDACTED]") || strings.Contains(w.String(), hex.EncodeToString(seed)) {
		t.Fatalf("String() must redact private key: %s", w.String())
	}
	if !strings.Contains(w.GoString(), "[REDACTED]") || strings.Contains(w.GoString(), hex.EncodeToString(seed)) {
		t.Fatalf("GoString() must redact private key: %s", w.GoString())
	}
	backing := w.priv
	w.Close()
	for i, b := range backing {
		if b != 0 {
			t.Fatalf("witness key byte %d not zeroized", i)
		}
	}
	scope, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("s"))
	if _, err := w.Cosign(makeSummary(scope, 1, 1, 1, "a1", "s1")); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("expected ErrSignerClosed, got %v", err)
	}
}

func TestQuorumWitnessCoordinatorPolicies(t *testing.T) {
	ws, coord := setupThreeWitnesses(t)
	defer func() {
		for _, w := range ws {
			w.Close()
		}
	}()
	scope, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("q-salt"))
	sum := makeSummary(scope, 10, 5, 2, "a10", "s5")

	// Valid 2-of-3 quorum.
	rec, err := coord.Collect(sum, []WitnessCosigner{ws[2], ws[0]})
	if err != nil {
		t.Fatalf("Collect 2-of-3: %v", err)
	}
	if len(rec.Attestations) != 2 || rec.Attestations[0].WitnessID != "witness-alpha-01" {
		t.Fatalf("expected sorted attestations, got %+v", rec.Attestations)
	}
	if err := coord.VerifyRecord(rec); err != nil {
		t.Fatalf("VerifyRecord: %v", err)
	}

	// Reject duplicate witness ID in config.
	if _, err := NewQuorumWitnessCoordinator(1, []TrustedWitness{
		{WitnessID: "dup", PublicKey: ws[0].PublicKey()},
		{WitnessID: "dup", PublicKey: ws[1].PublicKey()},
	}); !errors.Is(err, ErrInvalidQuorumConfig) {
		t.Fatalf("duplicate witness ID should fail: %v", err)
	}

	// Reject duplicate public key across distinct witness IDs (key aliasing).
	if _, err := NewQuorumWitnessCoordinator(2, []TrustedWitness{
		{WitnessID: "w-a", PublicKey: ws[0].PublicKey()},
		{WitnessID: "w-b", PublicKey: ws[0].PublicKey()},
	}); !errors.Is(err, ErrInvalidQuorumConfig) {
		t.Fatalf("duplicate public key should fail: %v", err)
	}

	// Reject invalid thresholds and weak torsion public key.
	if _, err := NewQuorumWitnessCoordinator(0, []TrustedWitness{{WitnessID: "w-a", PublicKey: ws[0].PublicKey()}}); !errors.Is(err, ErrInvalidQuorumConfig) {
		t.Fatalf("threshold 0 should fail: %v", err)
	}
	if _, err := NewQuorumWitnessCoordinator(2, []TrustedWitness{{WitnessID: "w-a", PublicKey: ws[0].PublicKey()}}); !errors.Is(err, ErrInvalidQuorumConfig) {
		t.Fatalf("threshold > N should fail: %v", err)
	}
	if _, err := NewQuorumWitnessCoordinator(1, []TrustedWitness{{WitnessID: "w-weak", PublicKey: testEd25519SmallOrderAndNonCanonicalZeroPoints[0]}}); !errors.Is(err, ErrInvalidQuorumConfig) {
		t.Fatalf("torsion key should fail: %v", err)
	}

	// Reject duplicate attestation in WitnessRecord.
	dupRec := cloneWitnessRecord(rec)
	dupRec.Attestations = append(dupRec.Attestations, dupRec.Attestations[0])
	if err := coord.VerifyRecord(dupRec); !errors.Is(err, ErrDuplicateWitness) {
		t.Fatalf("duplicate attestation should fail with ErrDuplicateWitness, got %v", err)
	}

	// Reject unknown witness attestation.
	rogue, _ := NewEd25519WitnessCosigner("witness-rogue", detSalt("rogue"))
	defer rogue.Close()
	rogueAtt, _ := rogue.Cosign(sum)
	unkRec := cloneWitnessRecord(rec)
	unkRec.Attestations = append(unkRec.Attestations, rogueAtt)
	if err := coord.VerifyRecord(unkRec); !errors.Is(err, ErrUnknownWitness) {
		t.Fatalf("unknown witness should fail with ErrUnknownWitness, got %v", err)
	}

	// Reject ANY invalid signature even when M=2 other signatures are valid!
	badThird := WitnessAttestation{
		WitnessID:    ws[1].WitnessID(),
		SignatureHex: strings.Repeat("aa", 64),
	}
	mixedRec := cloneWitnessRecord(rec)
	mixedRec.Attestations = append(mixedRec.Attestations, badThird)
	if err := coord.VerifyRecord(mixedRec); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("forged extra attestation must fail with ErrInvalidSignature, got %v", err)
	}

	// Reject insufficient quorum (1 of 2 required).
	shortRec := cloneWitnessRecord(rec)
	shortRec.Attestations = shortRec.Attestations[:1]
	if err := coord.VerifyRecord(shortRec); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("insufficient quorum should fail with ErrInsufficientQuorum, got %v", err)
	}
}

func TestWitnessRollbackAndEquivocation(t *testing.T) {
	ws, coord := setupThreeWitnesses(t)
	defer func() {
		for _, w := range ws {
			w.Close()
		}
	}()
	scopeA, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("scope-a"))
	scopeB, _ := BlindedScopeID("01950000-0000-7000-8000-000000000020", detSalt("scope-b"))

	r1, err := coord.Collect(makeSummary(scopeA, 10, 5, 2, "a10", "s5"), []WitnessCosigner{ws[0], ws[1]})
	if err != nil {
		t.Fatalf("r1: %v", err)
	}
	r2, err := coord.Collect(makeSummary(scopeA, 12, 6, 3, "a12", "s6"), []WitnessCosigner{ws[1], ws[2]})
	if err != nil {
		t.Fatalf("r2: %v", err)
	}
	if err := coord.VerifyProgression(r1, r2); err != nil {
		t.Fatalf("valid progression failed: %v", err)
	}

	// Rollback on audit_seq, ledger_seq, backup_seq.
	rbAudit, _ := coord.Collect(makeSummary(scopeA, 9, 6, 3, "a9", "s6"), []WitnessCosigner{ws[0], ws[1]})
	if err := coord.VerifyProgression(r1, rbAudit); !errors.Is(err, ErrRollbackDetected) {
		t.Fatalf("audit_seq rollback: got %v", err)
	}
	rbLedger, _ := coord.Collect(makeSummary(scopeA, 12, 4, 3, "a12", "s4"), []WitnessCosigner{ws[0], ws[1]})
	if err := coord.VerifyProgression(r1, rbLedger); !errors.Is(err, ErrRollbackDetected) {
		t.Fatalf("ledger_seq rollback: got %v", err)
	}
	rbBackup, _ := coord.Collect(makeSummary(scopeA, 12, 6, 1, "a12", "s6"), []WitnessCosigner{ws[0], ws[1]})
	if err := coord.VerifyProgression(r1, rbBackup); !errors.Is(err, ErrRollbackDetected) {
		t.Fatalf("backup_seq rollback: got %v", err)
	}

	// Split-view equivocation on audit_hash at equal audit_seq.
	eqAudit, _ := coord.Collect(makeSummary(scopeA, 10, 5, 3, "a10-forked", "s5"), []WitnessCosigner{ws[0], ws[2]})
	if err := coord.VerifyProgression(r1, eqAudit); !errors.Is(err, ErrEquivocationDetected) {
		t.Fatalf("audit_hash equivocation: got %v", err)
	}

	// Split-view equivocation on state_root at equal ledger_seq.
	eqState, _ := coord.Collect(makeSummary(scopeA, 11, 5, 3, "a11", "s5-forked"), []WitnessCosigner{ws[0], ws[2]})
	if err := coord.VerifyProgression(r1, eqState); !errors.Is(err, ErrEquivocationDetected) {
		t.Fatalf("state_root equivocation: got %v", err)
	}

	// Different blinded scope.
	otherScope, _ := coord.Collect(makeSummary(scopeB, 11, 6, 3, "a11", "s6"), []WitnessCosigner{ws[0], ws[1]})
	if err := coord.VerifyProgression(r1, otherScope); !errors.Is(err, ErrScopeMismatch) {
		t.Fatalf("scope mismatch: got %v", err)
	}
}

func TestAnchorStoresMemoryAndFile(t *testing.T) {
	ws, coord := setupThreeWitnesses(t)
	defer func() {
		for _, w := range ws {
			w.Close()
		}
	}()
	scopeA, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("store-a"))
	scopeB, _ := BlindedScopeID("01950000-0000-7000-8000-000000000020", detSalt("store-b"))

	r1, _ := coord.Collect(makeSummary(scopeA, 1, 1, 1, "a1", "s1"), []WitnessCosigner{ws[0], ws[1]})
	r2, _ := coord.Collect(makeSummary(scopeA, 2, 2, 1, "a2", "s2"), []WitnessCosigner{ws[1], ws[2]})
	rb, _ := coord.Collect(makeSummary(scopeA, 1, 2, 1, "a1", "s2"), []WitnessCosigner{ws[0], ws[2]})
	eq, _ := coord.Collect(makeSummary(scopeA, 2, 2, 2, "a2-equiv", "s2"), []WitnessCosigner{ws[0], ws[2]})
	rB, _ := coord.Collect(makeSummary(scopeB, 1, 0, 1, "b1", "sb0"), []WitnessCosigner{ws[0], ws[2]})

	runContract := func(t *testing.T, store CheckpointAnchorStore) {
		t.Helper()
		ctx := context.Background()
		if got, err := store.Latest(ctx, scopeA); err != nil || got != nil {
			t.Fatalf("empty Latest: got=%+v err=%v", got, err)
		}
		if err := store.Publish(ctx, r1); err != nil {
			t.Fatalf("Publish r1: %v", err)
		}
		if err := store.Publish(ctx, rB); err != nil {
			t.Fatalf("Publish rB: %v", err)
		}
		if err := store.Publish(ctx, r2); err != nil {
			t.Fatalf("Publish r2: %v", err)
		}
		if err := store.Publish(ctx, r2); !errors.Is(err, ErrDuplicateCheckpoint) {
			t.Fatalf("duplicate replay should fail: %v", err)
		}
		if err := store.Publish(ctx, rb); !errors.Is(err, ErrRollbackDetected) {
			t.Fatalf("rollback publish should fail: %v", err)
		}
		if err := store.Publish(ctx, eq); !errors.Is(err, ErrEquivocationDetected) {
			t.Fatalf("equivocation publish should fail: %v", err)
		}
		latest, err := store.Latest(ctx, scopeA)
		if err != nil || latest == nil || latest.Summary.AuditSeq != 2 {
			t.Fatalf("unexpected Latest: %+v err=%v", latest, err)
		}
		hist, err := store.History(ctx, scopeA)
		if err != nil || len(hist) != 2 || hist[0].Summary.AuditSeq != 1 || hist[1].Summary.AuditSeq != 2 {
			t.Fatalf("unexpected History: %+v err=%v", hist, err)
		}
		histB, err := store.History(ctx, scopeB)
		if err != nil || len(histB) != 1 || histB[0].Summary.BlindedScopeID != scopeB {
			t.Fatalf("unexpected scopeB History: %+v err=%v", histB, err)
		}
	}

	t.Run("MemoryAnchorStore", func(t *testing.T) {
		mem, err := NewMemoryAnchorStore(coord)
		if err != nil {
			t.Fatalf("NewMemoryAnchorStore: %v", err)
		}
		runContract(t, mem)
	})

	t.Run("FileAnchorStore", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "anchors.jsonl")
		fs, err := NewFileAnchorStore(p, coord, 0)
		if err != nil {
			t.Fatalf("NewFileAnchorStore: %v", err)
		}
		runContract(t, fs)

		// Verify 0600 permissions and fresh reopen reads identical history.
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatalf("Lstat: %v", err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 permissions, got %o", fi.Mode().Perm())
		}
		fs2, err := NewFileAnchorStore(p, coord, 0)
		if err != nil {
			t.Fatalf("reopen FileAnchorStore: %v", err)
		}
		hist, err := fs2.History(context.Background(), scopeA)
		if err != nil || len(hist) != 2 {
			t.Fatalf("reopened History mismatch: %+v err=%v", hist, err)
		}
	})
}

func TestFileAnchorStoreHardening(t *testing.T) {
	ws, coord := setupThreeWitnesses(t)
	defer func() {
		for _, w := range ws {
			w.Close()
		}
	}()
	scope, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("hard-salt"))
	rec, _ := coord.Collect(makeSummary(scope, 1, 1, 1, "a1", "s1"), []WitnessCosigner{ws[0], ws[1]})
	ctx := context.Background()

	// 1. Symlink to regular file rejected on Publish and Latest.
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.jsonl")
	if err := os.WriteFile(realFile, nil, 0o600); err != nil {
		t.Fatalf("write real: %v", err)
	}
	linkPath := filepath.Join(dir, "link.jsonl")
	if err := os.Symlink(realFile, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	symStore, err := NewFileAnchorStore(linkPath, coord, 0)
	if err != nil {
		t.Fatalf("NewFileAnchorStore: %v", err)
	}
	if err := symStore.Publish(ctx, rec); !errors.Is(err, ErrSymlinkRejected) {
		t.Fatalf("Publish through symlink should fail with ErrSymlinkRejected, got %v", err)
	}
	if _, err := symStore.Latest(ctx, scope); !errors.Is(err, ErrSymlinkRejected) {
		t.Fatalf("Latest through symlink should fail with ErrSymlinkRejected, got %v", err)
	}

	// 2. Dangling symlink rejected on Publish.
	dangling := filepath.Join(dir, "dangling.jsonl")
	if err := os.Symlink(filepath.Join(dir, "does-not-exist"), dangling); err != nil {
		t.Fatalf("dangling symlink: %v", err)
	}
	dangStore, _ := NewFileAnchorStore(dangling, coord, 0)
	if err := dangStore.Publish(ctx, rec); !errors.Is(err, ErrSymlinkRejected) {
		t.Fatalf("Publish through dangling symlink should fail with ErrSymlinkRejected, got %v", err)
	}

	// 3. Directory (non-regular file) rejected.
	subDir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dirStore, _ := NewFileAnchorStore(subDir, coord, 0)
	if err := dirStore.Publish(ctx, rec); !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("Publish onto directory should fail with ErrNotRegularFile, got %v", err)
	}

	// 4. Bounded file size cap enforced.
	tinyPath := filepath.Join(dir, "tiny.jsonl")
	tinyStore, _ := NewFileAnchorStore(tinyPath, coord, 128)
	if err := tinyStore.Publish(ctx, rec); !errors.Is(err, ErrAnchorStoreOversized) {
		t.Fatalf("expected ErrAnchorStoreOversized, got %v", err)
	}

	// 5. Tampered on-disk file detected on read.
	tamperPath := filepath.Join(dir, "tamper.jsonl")
	if err := os.WriteFile(tamperPath, []byte(`{"summary":{},"attestations":[],"unknown_field":true}`+"\n"), 0o600); err != nil {
		t.Fatalf("write tamper: %v", err)
	}
	tamperStore, _ := NewFileAnchorStore(tamperPath, coord, 0)
	if _, err := tamperStore.Latest(ctx, scope); err == nil {
		t.Fatalf("expected corrupt/unknown-field on-disk anchor to fail verification")
	}
}

func TestAnchorStoreConcurrentRace(t *testing.T) {
	ws, coord := setupThreeWitnesses(t)
	defer func() {
		for _, w := range ws {
			w.Close()
		}
	}()
	scope, _ := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("race-salt"))
	mem, err := NewMemoryAnchorStore(coord)
	if err != nil {
		t.Fatalf("NewMemoryAnchorStore: %v", err)
	}
	ctx := context.Background()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := int64(1); i <= 10; i++ {
			rec, err := coord.Collect(makeSummary(scope, i, i, i, "ra-"+string(rune('a'+i)), "rs-"+string(rune('a'+i))), []WitnessCosigner{ws[0], ws[1]})
			if err != nil {
				t.Errorf("Collect %d: %v", i, err)
				return
			}
			if err := mem.Publish(ctx, rec); err != nil {
				t.Errorf("Publish %d: %v", i, err)
				return
			}
		}
	}()

	for i := 0; i < 20; i++ {
		if _, err := mem.Latest(ctx, scope); err != nil {
			t.Fatalf("Latest: %v", err)
		}
		if _, err := mem.History(ctx, scope); err != nil {
			t.Fatalf("History: %v", err)
		}
	}
	<-done
	latest, err := mem.Latest(ctx, scope)
	if err != nil || latest == nil || latest.Summary.AuditSeq != 10 {
		t.Fatalf("expected final AuditSeq 10, got %+v err=%v", latest, err)
	}
}
