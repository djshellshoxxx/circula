package recoveryapp_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
)

var fixedBaseTime = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { return c.t }

type seqIDs struct{ n int }

func (g *seqIDs) New() string {
	g.n++
	return fmt.Sprintf("01900000-0000-7000-8000-%012d", g.n)
}

type opKeyPair struct {
	label  string
	pub    ed25519.PublicKey
	priv   ed25519.PrivateKey
	pubHex string
}

func makeOperatorKey(t *testing.T, label string, seedByte byte) opKeyPair {
	t.Helper()
	var seed [ed25519.SeedSize]byte
	for i := range seed {
		seed[i] = seedByte + byte(i*3)
	}
	priv := ed25519.NewKeyFromSeed(seed[:])
	pub := priv.Public().(ed25519.PublicKey)
	return opKeyPair{
		label:  label,
		pub:    pub,
		priv:   priv,
		pubHex: hex.EncodeToString(pub),
	}
}

func buildPopulatedDB(t *testing.T, dbPath string, withTrade bool) (netID string, st *store.SQLite) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	clk := &fixedClock{t: fixedBaseTime}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &seqIDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("new service: %v", err)
	}
	adminP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "admin-acct@example.test", Password: "synthetic pass phrase one"})
	if err != nil {
		_ = st.Close()
		t.Fatalf("register admin: %v", err)
	}
	adminActor := domain.Actor{PersonID: adminP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 10000
	pol.ResponsePeriodDays = 0
	net, _, err := svc.CreateNetwork(ctx, adminActor, service.CreateNetworkInput{
		Name:               "Recovery Net",
		Slug:               "recovery-net",
		Policy:             &pol,
		CreatorDisplayName: "Private Founder Name",
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("create network: %v", err)
	}
	net, err = svc.ActivateNetwork(ctx, adminActor, net.ID)
	if err != nil {
		_ = st.Close()
		t.Fatalf("activate network: %v", err)
	}
	aliceP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "alice-private@example.test", Password: "synthetic pass phrase two"})
	if err != nil {
		_ = st.Close()
		t.Fatalf("register alice: %v", err)
	}
	aliceActor := domain.Actor{PersonID: aliceP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	inv1, _, err := svc.CreateInvitation(ctx, adminActor, net.ID, service.InviteInput{})
	if err != nil {
		_ = st.Close()
		t.Fatalf("invite alice: %v", err)
	}
	aliceM, err := svc.RedeemInvitation(ctx, aliceActor, inv1, "Alice Secret Display")
	if err != nil {
		_ = st.Close()
		t.Fatalf("redeem alice: %v", err)
	}
	bobP, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "bob-private@example.test", Password: "synthetic pass phrase three"})
	if err != nil {
		_ = st.Close()
		t.Fatalf("register bob: %v", err)
	}
	bobActor := domain.Actor{PersonID: bobP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	inv2, _, err := svc.CreateInvitation(ctx, adminActor, net.ID, service.InviteInput{})
	if err != nil {
		_ = st.Close()
		t.Fatalf("invite bob: %v", err)
	}
	bobM, err := svc.RedeemInvitation(ctx, bobActor, inv2, "Bob Secret Display")
	if err != nil {
		_ = st.Close()
		t.Fatalf("redeem bob: %v", err)
	}
	if withTrade {
		clk.t = fixedBaseTime.Add(5 * time.Minute)
		tx, err := svc.ProposeTransaction(ctx, aliceActor, net.ID, service.ProposeInput{
			CounterpartyID: bobM.ID,
			Direction:      service.ProposerPays,
			Amount:         250,
			Note:           "first trade",
			IdempotencyKey: "idem-trade-1",
		})
		if err != nil {
			_ = st.Close()
			t.Fatalf("propose trade: %v", err)
		}
		if _, err := svc.AcceptTransaction(ctx, bobActor, net.ID, service.TxRef{
			TxID:           tx.ID,
			IdempotencyKey: "idem-accept-1",
		}); err != nil {
			_ = st.Close()
			t.Fatalf("accept trade: %v", err)
		}
		_ = aliceM
	}
	return net.ID, st
}

func snapshotDBCopy(t *testing.T, st *store.SQLite, dst string) {
	t.Helper()
	if err := store.VacuumInto(context.Background(), st.DB(), dst); err != nil {
		t.Fatalf("VACUUM INTO %s: %v", dst, err)
	}
}

func encryptTestCIRCBK1(t *testing.T, src, dst string, secret []byte) {
	t.Helper()
	pt, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read src: %v", err)
	}
	ikm, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(secret)))
	if err != nil || len(ikm) != 32 {
		t.Fatalf("bad test secret: %v", err)
	}
	const chunkSize = 64 << 10
	header := make([]byte, 7+1+4+16+8)
	copy(header, "CIRCBK1")
	header[7] = 1
	binary.BigEndian.PutUint32(header[8:], chunkSize)
	if _, err := io.ReadFull(rand.Reader, header[12:36]); err != nil {
		t.Fatalf("rand header: %v", err)
	}
	key, err := hkdf.Key(sha256.New, ikm, header[12:28], "circula backup encryption v1", 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	out := append([]byte(nil), header...)
	var idx uint32
	for off := 0; ; off += chunkSize {
		end := off + chunkSize
		final := false
		if end >= len(pt) {
			end = len(pt)
			final = true
		}
		nonce := make([]byte, 12)
		copy(nonce, header[28:36])
		binary.BigEndian.PutUint32(nonce[8:], idx)
		aad := append(append([]byte(nil), header...), binary.BigEndian.AppendUint64(nil, uint64(idx))...)
		if final {
			aad = append(aad, 1)
		} else {
			aad = append(aad, 0)
		}
		out = append(out, aead.Seal(nil, nonce, pt[off:end], aad)...)
		idx++
		if final {
			break
		}
	}
	if err := os.WriteFile(dst, out, 0o600); err != nil {
		t.Fatalf("write encrypted backup: %v", err)
	}
}

func sha256FileForTest(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestQuorumCeremonyLifecycleAndKeyValidation(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "quorum.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	// Reject weak small-order torsion point (identity point) and non-canonical encoding.
	identityHex := "0100000000000000000000000000000000000000000000000000000000000000"
	if _, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), "bad-op", identityHex, fixedBaseTime); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
		t.Fatalf("expected ErrInvalidPublicKey for torsion key, got %v", err)
	}

	opA := makeOperatorKey(t, "op-a", 11)
	opB := makeOperatorKey(t, "op-b", 41)
	opC := makeOperatorKey(t, "op-c", 71)
	opD := makeOperatorKey(t, "op-d", 101)

	kA, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), opA.label, opA.pubHex, fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}
	kB, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), opB.label, opB.pubHex, fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}
	kC, err := recoveryapp.RegisterOperatorKey(ctx, st.DB(), opC.label, opC.pubHex, fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}

	backupHash := strings.Repeat("a", 64)
	// Reject quorum < 2.
	if _, err := recoveryapp.ProposeRecoveryCeremony(ctx, st.DB(), recoveryapp.ProposeCeremonyInput{
		Operation:      recoveryapp.OpBackupRestore,
		BackupSHA256:   backupHash,
		TargetDBID:     "prod-db-1",
		RequiredQuorum: 1,
		Reason:         "must fail",
		ProposedBy:     opA.label,
	}, fixedBaseTime); !errors.Is(err, recoveryapp.ErrInvalidQuorum) {
		t.Fatalf("expected ErrInvalidQuorum for quorum=1, got %v", err)
	}

	cer, err := recoveryapp.ProposeRecoveryCeremony(ctx, st.DB(), recoveryapp.ProposeCeremonyInput{
		Operation:      recoveryapp.OpBackupRestore,
		BackupSHA256:   backupHash,
		TargetDBID:     "prod-db-1",
		RequiredQuorum: 2,
		Reason:         "restore test",
		ProposedBy:     opA.label,
		TTL:            time.Hour,
	}, fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}

	// 1-of-3 approval must fail quorum verification.
	appA, err := recoveryapp.SignRecoveryApproval(*cer, opA.label, opA.priv, fixedBaseTime.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	cerAfter1, err := recoveryapp.VerifyAndRecordApproval(ctx, st.DB(), cer.ID, *appA, fixedBaseTime.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if cerAfter1.Status != recoveryapp.CeremonyPending {
		t.Fatalf("expected pending after 1 approval, got %s", cerAfter1.Status)
	}
	keys, err := recoveryapp.ListOperatorKeys(ctx, st.DB(), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recoveryapp.VerifyCeremonyQuorum(&recoveryapp.PortableRecoveryCeremony{
		Version:   1,
		Ceremony:  *cerAfter1,
		Approvals: []recoveryapp.RecoveryApproval{*appA},
	}, keys, recoveryapp.VerifyCeremonyExpectation{
		AllowedOperations: []string{recoveryapp.OpBackupRestore},
		BackupSHA256:      backupHash,
		TargetDBID:        "prod-db-1",
	}, fixedBaseTime.Add(2*time.Minute)); !errors.Is(err, recoveryapp.ErrInsufficientQuorum) {
		t.Fatalf("expected ErrInsufficientQuorum for 1-of-3, got %v", err)
	}

	// Duplicate operator approval refused.
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, st.DB(), cer.ID, *appA, fixedBaseTime.Add(2*time.Minute)); !errors.Is(err, recoveryapp.ErrDuplicateApproval) {
		t.Fatalf("expected ErrDuplicateApproval, got %v", err)
	}

	// Forged signature refused.
	forged := *appA
	forged.OperatorLabel = opB.label
	forged.PubKeyHex = opB.pubHex
	forged.ID = "apr-forged"
	if _, err := recoveryapp.VerifyAndRecordApproval(ctx, st.DB(), cer.ID, forged, fixedBaseTime.Add(2*time.Minute)); !errors.Is(err, statecommit.ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for forged signature, got %v", err)
	}

	// 2-of-3 succeeds even with opC unavailable!
	appB, err := recoveryapp.SignRecoveryApproval(*cer, opB.label, opB.priv, fixedBaseTime.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	cerAfter2, err := recoveryapp.VerifyAndRecordApproval(ctx, st.DB(), cer.ID, *appB, fixedBaseTime.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if cerAfter2.Status != recoveryapp.CeremonyApproved {
		t.Fatalf("expected approved after 2 approvals, got %s", cerAfter2.Status)
	}

	// Expired ceremony refused.
	bundle, err := recoveryapp.GetPortableCeremony(ctx, st.DB(), cer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recoveryapp.VerifyCeremonyQuorum(bundle, keys, recoveryapp.VerifyCeremonyExpectation{
		BackupSHA256: backupHash,
		TargetDBID:   "prod-db-1",
	}, fixedBaseTime.Add(2*time.Hour)); !errors.Is(err, recoveryapp.ErrCeremonyExpired) {
		t.Fatalf("expected ErrCeremonyExpired, got %v", err)
	}

	// Valid before expiry, then MarkCeremonyExecuted transitions status.
	if err := recoveryapp.MarkCeremonyExecuted(ctx, st.DB(), cer.ID, opA.label, fixedBaseTime.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}

	// Rotate unavailable opC key to opD using 2-of-3 surviving operators (opA + opB).
	rotBinding := recoveryapp.KeyRotationBinding(kC.ID, opD.pubHex)
	rotCer, err := recoveryapp.ProposeRecoveryCeremony(ctx, nil, recoveryapp.ProposeCeremonyInput{
		Operation:    recoveryapp.OpOperatorKeyRotate,
		BackupSHA256: rotBinding,
		TargetDBID:   "prod-db-1",
		Reason:       "opC unavailable",
		ProposedBy:   opA.label,
	}, fixedBaseTime.Add(15*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rotAppC, _ := recoveryapp.SignRecoveryApproval(*rotCer, opC.label, opC.priv, fixedBaseTime.Add(16*time.Minute))
	rotAppA, _ := recoveryapp.SignRecoveryApproval(*rotCer, opA.label, opA.priv, fixedBaseTime.Add(16*time.Minute))
	rotAppB, _ := recoveryapp.SignRecoveryApproval(*rotCer, opB.label, opB.priv, fixedBaseTime.Add(16*time.Minute))

	// Compromised/target key opC cannot approve its own rotation.
	if _, err := recoveryapp.RotateOperatorKey(ctx, st.DB(), kC.ID, opD.label, opD.pubHex, "self approve blocked",
		&recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *rotCer, Approvals: []recoveryapp.RecoveryApproval{*rotAppA, *rotAppC}},
		fixedBaseTime.Add(17*time.Minute)); !errors.Is(err, recoveryapp.ErrExcludedOperatorKey) {
		t.Fatalf("expected ErrExcludedOperatorKey, got %v", err)
	}

	kD, err := recoveryapp.RotateOperatorKey(ctx, st.DB(), kC.ID, opD.label, opD.pubHex, "rotate unavailable opC",
		&recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *rotCer, Approvals: []recoveryapp.RecoveryApproval{*rotAppA, *rotAppB}},
		fixedBaseTime.Add(17*time.Minute))
	if err != nil {
		t.Fatalf("rotate opC -> opD failed: %v", err)
	}
	if kD.RotatedFromID != kC.ID {
		t.Fatalf("expected rotated_from_id=%s, got %s", kC.ID, kD.RotatedFromID)
	}

	// Revoked key opC MUST be rejected on future ceremonies.
	cer2, err := recoveryapp.ProposeRecoveryCeremony(ctx, nil, recoveryapp.ProposeCeremonyInput{
		Operation:    recoveryapp.OpBackupRestore,
		BackupSHA256: backupHash,
		TargetDBID:   "prod-db-1",
		Reason:       "post-rotation test",
		ProposedBy:   opA.label,
	}, fixedBaseTime.Add(20*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	c2A, _ := recoveryapp.SignRecoveryApproval(*cer2, opA.label, opA.priv, fixedBaseTime.Add(21*time.Minute))
	c2C, _ := recoveryapp.SignRecoveryApproval(*cer2, opC.label, opC.priv, fixedBaseTime.Add(21*time.Minute))
	keysAfterRot, _ := recoveryapp.ListOperatorKeys(ctx, st.DB(), false)
	if _, err := recoveryapp.VerifyCeremonyQuorum(&recoveryapp.PortableRecoveryCeremony{
		Version:   1,
		Ceremony:  *cer2,
		Approvals: []recoveryapp.RecoveryApproval{*c2A, *c2C},
	}, keysAfterRot, recoveryapp.VerifyCeremonyExpectation{BackupSHA256: backupHash, TargetDBID: "prod-db-1"},
		fixedBaseTime.Add(22*time.Minute)); !errors.Is(err, recoveryapp.ErrRevokedOperatorKey) {
		t.Fatalf("expected ErrRevokedOperatorKey, got %v", err)
	}

	// Revoke opB using 2 surviving operators (opA + opD).
	revBinding := recoveryapp.KeyRevocationBinding(kB.ID)
	revCer, _ := recoveryapp.ProposeRecoveryCeremony(ctx, nil, recoveryapp.ProposeCeremonyInput{
		Operation:    recoveryapp.OpOperatorKeyRevoke,
		BackupSHA256: revBinding,
		TargetDBID:   "prod-db-1",
		Reason:       "revoke opB",
		ProposedBy:   opA.label,
	}, fixedBaseTime.Add(25*time.Minute))
	revAppA, _ := recoveryapp.SignRecoveryApproval(*revCer, opA.label, opA.priv, fixedBaseTime.Add(26*time.Minute))
	revAppD, _ := recoveryapp.SignRecoveryApproval(*revCer, opD.label, opD.priv, fixedBaseTime.Add(26*time.Minute))
	if err := recoveryapp.RevokeOperatorKey(ctx, st.DB(), kB.ID, "offboarded",
		&recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *revCer, Approvals: []recoveryapp.RecoveryApproval{*revAppA, *revAppD}},
		fixedBaseTime.Add(26*time.Minute)); err != nil {
		t.Fatalf("revoke opB failed: %v", err)
	}

	// Verify platform audit hash chain stays unbroken after all key/ceremony ops.
	report, err := recoveryapp.ComputeDBStateCommitments(ctx, dbPath, "test-inst")
	if err != nil {
		t.Fatal(err)
	}
	if !report.PlatformAuditOK {
		t.Fatalf("platform audit chain broken: %v", report.PlatformFindings)
	}
	if kA == nil {
		t.Fatal("expected kA non-nil")
	}
}

func TestVerifiedRestoreTamperRecoveryAndRollbackRefusal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	liveDB := filepath.Join(dir, "live.db")
	plainBackup := filepath.Join(dir, "backup-v1.db")
	encBackup := filepath.Join(dir, "backup-v1.db.enc")
	olderBackup := filepath.Join(dir, "backup-v0.db")
	ceremonyDB := filepath.Join(dir, "ceremonies.db")

	const instanceID = "inst-prod-1"
	const targetDBID = "db-primary"

	// Build v0 (no trades) snapshot, then v1 (with trade) snapshot + encrypted CIRCBK1 backup.
	netID, st := buildPopulatedDB(t, liveDB, false)
	snapshotDBCopy(t, st, olderBackup)
	_ = st.Close()

	// Build fresh v1 DB with trade (easier than reopening service).
	v1DB := filepath.Join(dir, "v1.db")
	netIDv1, stV1 := buildPopulatedDB(t, v1DB, true)
	snapshotDBCopy(t, stV1, plainBackup)
	_ = stV1.Close()

	encSecret := []byte(base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	encryptTestCIRCBK1(t, plainBackup, encBackup, encSecret)
	encSHA := sha256FileForTest(t, encBackup)

	// Compute external SignedStateCheckpoint over v1 backup.
	v1State, err := recoveryapp.ComputeDBStateCommitments(ctx, plainBackup, instanceID)
	if err != nil || !v1State.AllOK {
		t.Fatalf("compute v1 state: err=%v ok=%v", err, v1State.AllOK)
	}
	var netCommit *statecommit.StateCommitment
	for _, n := range v1State.Networks {
		if n.NetworkID == netIDv1 {
			netCommit = n.Commitment
		}
	}
	if netCommit == nil {
		t.Fatalf("missing commitment for network %s", netIDv1)
	}
	cpSigner, err := statecommit.GenerateEd25519CheckpointSigner(nil, "witness-1")
	if err != nil {
		t.Fatal(err)
	}
	cpPayload, err := statecommit.NewStateCheckpointPayload(netCommit, 1, fixedBaseTime.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	signedCP, err := cpSigner.SignStateCheckpoint(cpPayload)
	if err != nil {
		t.Fatal(err)
	}
	cpPubKeys := []statecommit.QuorumSigner{{SignerID: "witness-1", PublicKey: cpSigner.PublicKey()}}

	// Register 3 operators.
	opA := makeOperatorKey(t, "op-a", 1)
	opB := makeOperatorKey(t, "op-b", 21)
	opC := makeOperatorKey(t, "op-c", 41)
	opKeys := []recoveryapp.OperatorSigningKey{
		{ID: "k-a", OperatorLabel: opA.label, PubKeyHex: opA.pubHex, Status: recoveryapp.KeyStatusActive, RegisteredAt: fixedBaseTime},
		{ID: "k-b", OperatorLabel: opB.label, PubKeyHex: opB.pubHex, Status: recoveryapp.KeyStatusActive, RegisteredAt: fixedBaseTime},
		{ID: "k-c", OperatorLabel: opC.label, PubKeyHex: opC.pubHex, Status: recoveryapp.KeyStatusActive, RegisteredAt: fixedBaseTime},
	}

	// Copy v1 into liveDB and tamper directly with an account balance (unauthorized SQLite edit).
	v1Bytes, _ := os.ReadFile(plainBackup)
	if err := os.WriteFile(liveDB, v1Bytes, 0o600); err != nil {
		t.Fatal(err)
	}
	tamperSt, err := store.Open(ctx, liveDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tamperSt.DB().ExecContext(ctx, `UPDATE accounts SET balance = balance + 777 WHERE is_system = 0`); err != nil {
		t.Fatal(err)
	}
	_ = tamperSt.Close()

	// 1. Refuse restoring olderBackup (v0) behind v1 checkpoint without rollback_override ceremony.
	if _, err := recoveryapp.VerifyBackupCandidateAgainstCheckpoints(ctx, olderBackup, recoveryapp.VerifyRestoreOptions{
		InstanceID: instanceID,
		TargetDBID: targetDBID,
		SingleCheckpoints: []statecommit.SignedStateCheckpoint{{Payload: statecommit.StateCheckpointPayload{
			Context:        statecommit.DomainContext{ProtocolVersion: statecommit.ProtocolVersionV1, InstanceID: instanceID, NetworkID: netID},
			LedgerSeq:      cpPayload.LedgerSeq,
			AuditSeq:       cpPayload.AuditSeq,
			AuditHash:      cpPayload.AuditHash,
			BackupSeq:      cpPayload.BackupSeq,
			AccountCount:   cpPayload.AccountCount,
			EntryCount:     cpPayload.EntryCount,
			AccountsRoot:   cpPayload.AccountsRoot,
			EntriesRoot:    cpPayload.EntriesRoot,
			AuditRoot:      cpPayload.AuditRoot,
			CommitmentHash: cpPayload.CommitmentHash,
		}, SignerID: "witness-1", SignatureHex: signedCP.SignatureHex}},
		CheckpointPubKeys: cpPubKeys,
	}); err == nil {
		t.Fatal("expected rollback refusal for mismatched/regressed backup")
	}

	// Build rollback refusal check specifically with matching network ID.
	olderState, _ := recoveryapp.ComputeDBStateCommitments(ctx, olderBackup, instanceID)
	olderCommit := olderState.Networks[0].Commitment
	fakeV1FromV0Payload := cpPayload
	fakeV1FromV0Payload.Context.NetworkID = olderCommit.NetworkID
	fakeV1FromV0Payload.LedgerSeq = olderCommit.LedgerSeq + 1
	fakeV1FromV0Payload.AuditSeq = olderCommit.AuditSeq + 1
	fakeV1FromV0Payload.EntryCount = olderCommit.EntryCount + 2
	fakeV1FromV0Payload.CommitmentHash = statecommit.ComputeCommitmentHash(*fakeV1FromV0Payload.StateCommitment())
	regressedCP, err := cpSigner.SignStateCheckpoint(fakeV1FromV0Payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recoveryapp.VerifyBackupCandidateAgainstCheckpoints(ctx, olderBackup, recoveryapp.VerifyRestoreOptions{
		InstanceID:        instanceID,
		TargetDBID:        targetDBID,
		SingleCheckpoints: []statecommit.SignedStateCheckpoint{regressedCP},
		CheckpointPubKeys: cpPubKeys,
	}); !errors.Is(err, recoveryapp.ErrHistoryRollbackRefused) {
		t.Fatalf("expected ErrHistoryRollbackRefused without override ceremony, got %v", err)
	}

	// With explicit 2-of-3 rollback_override ceremony, olderBackup is permitted and flagged.
	olderSHA := sha256FileForTest(t, olderBackup)
	rbCer, _ := recoveryapp.ProposeRecoveryCeremony(ctx, nil, recoveryapp.ProposeCeremonyInput{
		Operation:    recoveryapp.OpRollbackOverride,
		BackupSHA256: olderSHA,
		TargetDBID:   targetDBID,
		Reason:       "explicit owner rollback",
		ProposedBy:   opA.label,
	}, fixedBaseTime)
	rbA, _ := recoveryapp.SignRecoveryApproval(*rbCer, opA.label, opA.priv, fixedBaseTime)
	rbC, _ := recoveryapp.SignRecoveryApproval(*rbCer, opC.label, opC.priv, fixedBaseTime)
	rbRes, err := recoveryapp.VerifyBackupCandidateAgainstCheckpoints(ctx, olderBackup, recoveryapp.VerifyRestoreOptions{
		InstanceID:        instanceID,
		TargetDBID:        targetDBID,
		BackupSHA256:      olderSHA,
		SingleCheckpoints: []statecommit.SignedStateCheckpoint{regressedCP},
		CheckpointPubKeys: cpPubKeys,
		AllowRollback:     true,
		OverrideCeremony:  &recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *rbCer, Approvals: []recoveryapp.RecoveryApproval{*rbA, *rbC}},
		OperatorKeys:      opKeys,
		Now:               fixedBaseTime.Add(time.Minute),
	})
	if err != nil || !rbRes.RollbackOverrideApplied {
		t.Fatalf("expected rollback override success, got res=%+v err=%v", rbRes, err)
	}

	// 2. Recover tampered liveDB from encrypted CIRCBK1 backup with 2-of-3 tamper_recovery ceremony!
	tCer, err := recoveryapp.ProposeRecoveryCeremony(ctx, nil, recoveryapp.ProposeCeremonyInput{
		Operation:              recoveryapp.OpTamperRecovery,
		BackupSHA256:           encSHA,
		TargetDBID:             targetDBID,
		ExpectedCheckpointRoot: v1State.CommitmentsRoot,
		Reason:                 "recover from unauthorized SQLite balance tamper",
		ProposedBy:             opA.label,
	}, fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}
	tAppA, _ := recoveryapp.SignRecoveryApproval(*tCer, opA.label, opA.priv, fixedBaseTime)
	tAppB, _ := recoveryapp.SignRecoveryApproval(*tCer, opB.label, opB.priv, fixedBaseTime)
	receiptPath := filepath.Join(dir, "receipt.json")
	receipt, err := recoveryapp.ExecuteAuthorizedRestore(ctx, recoveryapp.AuthorizedRestoreOptions{
		BackupPath:          encBackup,
		BackupEncryptionKey: encSecret,
		TargetDBPath:        liveDB,
		TargetDBID:          targetDBID,
		InstanceID:          instanceID,
		Ceremony:            &recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *tCer, Approvals: []recoveryapp.RecoveryApproval{*tAppA, *tAppB}},
		CeremonyDBPath:      ceremonyDB,
		OperatorKeys:        opKeys,
		SingleCheckpoints:   []statecommit.SignedStateCheckpoint{signedCP},
		CheckpointPubKeys:   cpPubKeys,
		OperatorExecutor:    opA.label,
		ReceiptPath:         receiptPath,
		Now:                 fixedBaseTime.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ExecuteAuthorizedRestore failed: %v", err)
	}
	if !receipt.EncryptedBackup || !receipt.LiveDBTamperedDetected || !receipt.CheckpointVerified {
		t.Fatalf("unexpected receipt flags: %+v", receipt)
	}
	if receipt.RestoredCommitmentsRoot != v1State.CommitmentsRoot {
		t.Fatalf("restored root mismatch: got %s want %s", receipt.RestoredCommitmentsRoot, v1State.CommitmentsRoot)
	}

	// Replaying the same ceremony nonce against ceremonyDB MUST be refused.
	if _, err := recoveryapp.ExecuteAuthorizedRestore(ctx, recoveryapp.AuthorizedRestoreOptions{
		BackupPath:          encBackup,
		BackupEncryptionKey: encSecret,
		TargetDBPath:        liveDB,
		TargetDBID:          targetDBID,
		InstanceID:          instanceID,
		Ceremony:            &recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *tCer, Approvals: []recoveryapp.RecoveryApproval{*tAppA, *tAppB}},
		CeremonyDBPath:      ceremonyDB,
		OperatorKeys:        opKeys,
		OperatorExecutor:    opA.label,
		Now:                 fixedBaseTime.Add(3 * time.Minute),
	}); err == nil {
		t.Fatal("expected ceremony nonce replay to fail")
	}
}

func TestInterruptedRestoreInspectAndRecover(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "circula.db")
	_, st := buildPopulatedDB(t, dbPath, true)
	snapshotDBCopy(t, st, dbPath+".pre-restore-swap")
	_ = st.Close()

	// Corrupt the live DB to simulate a crash mid-swap leaving good .pre-restore-swap.
	if err := os.WriteFile(dbPath, []byte("not a valid sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath+".restore-in-progress", []byte(`{"version":1,"database":"`+dbPath+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath+".restore-partial", []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := recoveryapp.InspectInterruptedRestore(ctx, dbPath, "inst-1", fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Interrupted || !rep.MarkerPresent || !rep.MarkerValid {
		t.Fatalf("expected interrupted valid marker, got %+v", rep)
	}
	if rep.Live.AllOK {
		t.Fatal("expected corrupted live DB to report AllOK=false")
	}
	if !rep.Previous.AllOK {
		t.Fatalf("expected previous DB to be healthy, got %+v", rep.Previous)
	}

	// Recover choosing rollback_to_previous with 2-of-3 ceremony.
	opA := makeOperatorKey(t, "op-a", 3)
	opB := makeOperatorKey(t, "op-b", 33)
	keys := []recoveryapp.OperatorSigningKey{
		{ID: "k-a", OperatorLabel: opA.label, PubKeyHex: opA.pubHex, Status: recoveryapp.KeyStatusActive, RegisteredAt: fixedBaseTime},
		{ID: "k-b", OperatorLabel: opB.label, PubKeyHex: opB.pubHex, Status: recoveryapp.KeyStatusActive, RegisteredAt: fixedBaseTime},
	}
	cer, _ := recoveryapp.ProposeRecoveryCeremony(ctx, nil, recoveryapp.ProposeCeremonyInput{
		Operation:    recoveryapp.OpBackupRestore,
		BackupSHA256: rep.Previous.SHA256,
		TargetDBID:   "db-1",
		Reason:       "recover interrupted restore",
		ProposedBy:   opA.label,
	}, fixedBaseTime)
	aA, _ := recoveryapp.SignRecoveryApproval(*cer, opA.label, opA.priv, fixedBaseTime)
	aB, _ := recoveryapp.SignRecoveryApproval(*cer, opB.label, opB.priv, fixedBaseTime)

	rec, err := recoveryapp.RecoverInterruptedRestore(ctx, dbPath, recoveryapp.RestoreRecoveryPlan{
		Choice:     recoveryapp.ChoiceRollbackToPrevious,
		TargetDBID: "db-1",
		InstanceID: "inst-1",
		Executor:   opA.label,
	}, &recoveryapp.PortableRecoveryCeremony{Version: 1, Ceremony: *cer, Approvals: []recoveryapp.RecoveryApproval{*aA, *aB}}, keys, fixedBaseTime.Add(time.Minute))
	if err != nil {
		t.Fatalf("RecoverInterruptedRestore failed: %v", err)
	}
	if rec.CommitmentsRoot != rep.Previous.CommitmentsRoot {
		t.Fatalf("root mismatch after recovery: %s != %s", rec.CommitmentsRoot, rep.Previous.CommitmentsRoot)
	}
	for _, artifact := range []string{dbPath + ".restore-in-progress", dbPath + ".pre-restore-swap", dbPath + ".restore-partial"} {
		if _, err := os.Lstat(artifact); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("artifact %s was not cleared: err=%v", artifact, err)
		}
	}
	postState, err := recoveryapp.ComputeDBStateCommitments(ctx, dbPath, "inst-1")
	if err != nil || !postState.AllOK {
		t.Fatalf("recovered db failed verification: err=%v state=%+v", err, postState)
	}
}

func TestInvestigateIncidentPrivacyAndMigrationCompatibility(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "incident.db")
	netID, st := buildPopulatedDB(t, dbPath, true)

	// Insert an overdue closed break-glass session without an accountability report.
	opened := fixedBaseTime.Add(-48 * time.Hour).UnixMilli()
	expires := fixedBaseTime.Add(-47 * time.Hour).UnixMilli()
	closed := fixedBaseTime.Add(-47*time.Hour - 10*time.Minute).UnixMilli()
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at,closed_at,closed_reason)
		VALUES ('bg-1',?,'op-a','contains alice-private@example.test',?,?,?,'done')`, netID, opened, expires, closed); err != nil {
		t.Fatal(err)
	}
	// Query stored password hash to verify it never leaks in output.
	var pwHash string
	if err := st.DB().QueryRowContext(ctx, `SELECT password_hash FROM persons LIMIT 1`).Scan(&pwHash); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	rep, err := recoveryapp.InvestigateIncident(ctx, dbPath, recoveryapp.InvestigateOptions{
		InstanceID:      "inst-inc",
		CheckMigrations: true,
		Now:             fixedBaseTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Clean {
		t.Fatal("expected Clean=false due to overdue break-glass report")
	}
	if rep.BreakGlass.OverdueReports != 1 {
		t.Fatalf("expected 1 overdue break-glass report, got %d", rep.BreakGlass.OverdueReports)
	}
	if rep.MigrationReport == nil || !rep.MigrationReport.Compatible || !rep.MigrationReport.DryRunOK {
		t.Fatalf("expected compatible migration report, got %+v", rep.MigrationReport)
	}

	raw, _ := json.Marshal(rep)
	text := string(raw)
	for _, forbidden := range []string{pwHash, "alice-private@example.test", "bob-private@example.test", "admin-acct@example.test", "Alice Secret Display", "Bob Secret Display", "Private Founder Name"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("privacy leak in IncidentReport JSON: found %q", forbidden)
		}
	}

	// Newer-than-binary schema version must be refused by VerifyMigrationCompatibility.
	newerDB := filepath.Join(dir, "newer.db")
	stNew, err := store.Open(ctx, newerDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stNew.DB().ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES (?,?,?)`,
		store.SchemaVersion()+1, "future_migration", fixedBaseTime.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	_ = stNew.Close()
	migNew, err := recoveryapp.VerifyMigrationCompatibilityAt(ctx, newerDB, fixedBaseTime)
	if err != nil {
		t.Fatal(err)
	}
	if migNew.Compatible || !migNew.NewerThanBinary {
		t.Fatalf("expected NewerThanBinary=true and Compatible=false, got %+v", migNew)
	}

	// Ensure unused integrity import stays covered by checking AuditHash non-empty.
	if integrity.AuditHash(&domain.AuditEvent{ID: "x"}) == "" {
		t.Fatal("unexpected empty hash")
	}
}

func TestRecoveryAppAtReadOnlyWrappersNoDeadlock(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "quorum_ro.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	pubHex := hex.EncodeToString(ed25519.NewKeyFromSeed([]byte(strings.Repeat("k", ed25519.SeedSize))).Public().(ed25519.PublicKey))
	k, err := recoveryapp.RegisterOperatorKeyAt(ctx, dbPath, "op-ro-1", pubHex, fixedBaseTime)
	if err != nil {
		t.Fatalf("RegisterOperatorKeyAt: %v", err)
	}
	cer, err := recoveryapp.ProposeRecoveryCeremonyAt(ctx, dbPath, recoveryapp.ProposeCeremonyInput{
		Operation:              recoveryapp.OpBackupRestore,
		BackupSHA256:           strings.Repeat("a", 64),
		TargetDBID:             "ro-target",
		ExpectedCheckpointRoot: strings.Repeat("b", 64),
		RequiredQuorum:         2,
		ProposedBy:             "op-ro-1",
		Reason:                 "regression check for read-only *At pool release",
		TTL:                    2 * time.Hour,
	}, fixedBaseTime)
	if err != nil {
		t.Fatalf("ProposeRecoveryCeremonyAt: %v", err)
	}

	roCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	keys, err := recoveryapp.ListOperatorKeysAt(roCtx, dbPath, true)
	if err != nil {
		t.Fatalf("ListOperatorKeysAt: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != k.ID {
		t.Fatalf("unexpected keys: %+v", keys)
	}
	cers, err := recoveryapp.ListRecoveryCeremoniesAt(roCtx, dbPath, "", 20)
	if err != nil {
		t.Fatalf("ListRecoveryCeremoniesAt: %v", err)
	}
	if len(cers) != 1 || cers[0].Ceremony.ID != cer.ID {
		t.Fatalf("unexpected ceremonies: %+v", cers)
	}
	got, err := recoveryapp.GetPortableCeremonyAt(roCtx, dbPath, cer.ID)
	if err != nil {
		t.Fatalf("GetPortableCeremonyAt: %v", err)
	}
	if got.Ceremony.ID != cer.ID {
		t.Fatalf("unexpected ceremony ID %q", got.Ceremony.ID)
	}
}
