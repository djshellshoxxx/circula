package statecommit

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

func testDBID() string {
	return "7e30d24087e4cf26"
}

func makeRawSignedBundle(s *Ed25519CheckpointSigner, p CheckpointBundlePayload) *SignedCheckpointBundle {
	msg := CanonicalBundleBytes(p)
	sig := ed25519.Sign(s.priv, msg)
	return &SignedCheckpointBundle{
		Payload:      cloneBundlePayload(p),
		SignerID:     s.signerID,
		SignatureHex: hex.EncodeToString(sig),
	}
}

func baseBundlePayload() CheckpointBundlePayload {
	return CheckpointBundlePayload{
		ProtocolVersion: ProtocolVersionV1,
		DBID:            testDBID(),
		CheckpointSeq:   2,
		PrevBundleHash:  strings.Repeat("1", 64),
		BackupSeq:       5,
		CreatedAtMs:     1700000001000,
		Scopes: []BundleScopeCommitment{
			{
				ScopeID:   "",
				AuditSeq:  3,
				AuditHash: testAuditHash("plat-3"),
				LedgerSeq: 0,
			},
			{
				ScopeID:             "01950000-0000-7000-8000-000000000010",
				AuditSeq:            10,
				AuditHash:           testAuditHash("net10-10"),
				LedgerSeq:           4,
				StateCommitmentHash: testAuditHash("commit-net10-4"),
			},
			{
				ScopeID:   "01950000-0000-7000-8000-000000000020",
				AuditSeq:  2,
				AuditHash: testAuditHash("net20-2"),
				LedgerSeq: 1,
			},
		},
	}
}

func TestBundleDomainSeparationAndHex16(t *testing.T) {
	if DomainCheckpointBundleV1 != "circula.checkpoint.bundle.v1\n" {
		t.Fatalf("DomainCheckpointBundleV1 = %q", DomainCheckpointBundleV1)
	}
	domains := []string{DomainCheckpointV1, DomainCheckpointBundleV1, DomainStateCheckpointV1}
	for i := range domains {
		for j := range domains {
			if i == j {
				continue
			}
			if domains[i] == domains[j] || strings.HasPrefix(domains[i], domains[j]) {
				t.Fatalf("domains %q and %q overlap", domains[i], domains[j])
			}
		}
	}

	valid16 := []string{"0123456789abcdef", "0000000000000000", "fedcba9876543210"}
	for _, s := range valid16 {
		if !IsLowerHex16(s) {
			t.Fatalf("IsLowerHex16(%q) = false, want true", s)
		}
	}
	invalid16 := []string{"", "0123456789abcde", "0123456789abcdef0", "0123456789ABCDEf", "0123456789abcdeg"}
	for _, s := range invalid16 {
		if IsLowerHex16(s) {
			t.Fatalf("IsLowerHex16(%q) = true, want false", s)
		}
	}
}

func TestValidateBundlePayloadInvariants(t *testing.T) {
	// Valid genesis empty DB (empty scopes and zero-valued scopes).
	genEmpty := CheckpointBundlePayload{
		ProtocolVersion: ProtocolVersionV1,
		DBID:            "",
		CheckpointSeq:   1,
		PrevBundleHash:  "",
		BackupSeq:       0,
		CreatedAtMs:     1700000000000,
	}
	if err := ValidateBundlePayload(genEmpty); err != nil {
		t.Fatalf("valid genesis empty bundle rejected: %v", err)
	}
	genZeroScopes := genEmpty
	genZeroScopes.Scopes = []BundleScopeCommitment{
		{ScopeID: "", AuditSeq: 0, AuditHash: "", LedgerSeq: 0},
		{ScopeID: "01950000-0000-7000-8000-000000000010", AuditSeq: 0, AuditHash: "", LedgerSeq: 0},
	}
	if err := ValidateBundlePayload(genZeroScopes); err != nil {
		t.Fatalf("valid genesis zero-scope bundle rejected: %v", err)
	}

	// Valid non-genesis multi-scope bundle.
	if err := ValidateBundlePayload(baseBundlePayload()); err != nil {
		t.Fatalf("valid base bundle rejected: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(*CheckpointBundlePayload)
		wantErr error
	}{
		{
			name:    "empty_protocol_version",
			mutate:  func(p *CheckpointBundlePayload) { p.ProtocolVersion = "" },
			wantErr: ErrInvalidBundlePayload,
		},
		{
			name:    "zero_checkpoint_seq",
			mutate:  func(p *CheckpointBundlePayload) { p.CheckpointSeq = 0; p.PrevBundleHash = "" },
			wantErr: ErrNegativeSequence,
		},
		{
			name:    "negative_checkpoint_seq",
			mutate:  func(p *CheckpointBundlePayload) { p.CheckpointSeq = -1 },
			wantErr: ErrNegativeSequence,
		},
		{
			name:    "negative_backup_seq",
			mutate:  func(p *CheckpointBundlePayload) { p.BackupSeq = -1 },
			wantErr: ErrNegativeSequence,
		},
		{
			name: "seq_one_with_prev_hash",
			mutate: func(p *CheckpointBundlePayload) {
				p.CheckpointSeq = 1
				p.PrevBundleHash = strings.Repeat("a", 64)
			},
			wantErr: ErrInvalidPrevBundleHash,
		},
		{
			name: "seq_gt_one_with_empty_prev_hash",
			mutate: func(p *CheckpointBundlePayload) {
				p.CheckpointSeq = 2
				p.PrevBundleHash = ""
			},
			wantErr: ErrInvalidPrevBundleHash,
		},
		{
			name: "prev_hash_uppercase",
			mutate: func(p *CheckpointBundlePayload) {
				p.PrevBundleHash = strings.Repeat("A", 64)
			},
			wantErr: ErrInvalidPrevBundleHash,
		},
		{
			name: "prev_hash_short",
			mutate: func(p *CheckpointBundlePayload) {
				p.PrevBundleHash = "abcd"
			},
			wantErr: ErrInvalidPrevBundleHash,
		},
		{
			name:    "empty_dbid_with_non_genesis_checkpoint_seq",
			mutate:  func(p *CheckpointBundlePayload) { p.DBID = "" },
			wantErr: ErrInvalidBundleDBID,
		},
		{
			name: "empty_dbid_at_genesis_with_nonempty_audit",
			mutate: func(p *CheckpointBundlePayload) {
				p.DBID = ""
				p.CheckpointSeq = 1
				p.PrevBundleHash = ""
			},
			wantErr: ErrInvalidBundleDBID,
		},
		{
			name: "empty_dbid_at_genesis_with_nonempty_ledger",
			mutate: func(p *CheckpointBundlePayload) {
				p.DBID = ""
				p.CheckpointSeq = 1
				p.PrevBundleHash = ""
				p.Scopes = []BundleScopeCommitment{
					{ScopeID: "net-1", AuditSeq: 0, AuditHash: "", LedgerSeq: 1},
				}
			},
			wantErr: ErrInvalidBundleDBID,
		},
		{
			name:    "dbid_uppercase",
			mutate:  func(p *CheckpointBundlePayload) { p.DBID = "7E30D24087E4CF26" },
			wantErr: ErrInvalidBundleDBID,
		},
		{
			name:    "dbid_wrong_len",
			mutate:  func(p *CheckpointBundlePayload) { p.DBID = "7e30d240" },
			wantErr: ErrInvalidBundleDBID,
		},
		{
			name: "unsorted_scopes",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1], p.Scopes[2] = p.Scopes[2], p.Scopes[1]
			},
			wantErr: ErrUnsortedBundleScopes,
		},
		{
			name: "platform_scope_not_first",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[0], p.Scopes[1] = p.Scopes[1], p.Scopes[0]
			},
			wantErr: ErrUnsortedBundleScopes,
		},
		{
			name: "duplicate_scope_id",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[2].ScopeID = p.Scopes[1].ScopeID
			},
			wantErr: ErrDuplicateBundleScope,
		},
		{
			name: "negative_scope_audit_seq",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1].AuditSeq = -1
			},
			wantErr: ErrNegativeSequence,
		},
		{
			name: "negative_scope_ledger_seq",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1].LedgerSeq = -1
			},
			wantErr: ErrNegativeSequence,
		},
		{
			name: "platform_scope_nonzero_ledger_seq",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[0].LedgerSeq = 1
			},
			wantErr: ErrInvalidPlatformLedgerSeq,
		},
		{
			name: "scope_audit_seq_pos_empty_hash",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1].AuditHash = ""
			},
			wantErr: ErrInvalidAuditHashState,
		},
		{
			name: "scope_audit_seq_zero_nonempty_hash",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1].AuditSeq = 0
			},
			wantErr: ErrInvalidAuditHashState,
		},
		{
			name: "scope_audit_hash_uppercase",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1].AuditHash = strings.Repeat("F", 64)
			},
			wantErr: ErrInvalidAuditHashState,
		},
		{
			name: "scope_state_commitment_hash_invalid",
			mutate: func(p *CheckpointBundlePayload) {
				p.Scopes[1].StateCommitmentHash = "not-a-64-hex-hash"
			},
			wantErr: ErrInvalidStateCommitmentHash,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := baseBundlePayload()
			tc.mutate(&p)
			err := ValidateBundlePayload(p)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateBundlePayload err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestCanonicalBundleBytesLayoutAndNoBoundaryCollisions(t *testing.T) {
	p := CheckpointBundlePayload{
		ProtocolVersion: "1.0.0",
		DBID:            "0123456789abcdef",
		CheckpointSeq:   2,
		PrevBundleHash:  strings.Repeat("a", 64),
		BackupSeq:       9,
		CreatedAtMs:     -8,
		Scopes: []BundleScopeCommitment{
			{
				ScopeID:             "",
				AuditSeq:            1,
				AuditHash:           strings.Repeat("b", 64),
				LedgerSeq:           0,
				StateCommitmentHash: "",
			},
			{
				ScopeID:             "net-1",
				AuditSeq:            4,
				AuditHash:           strings.Repeat("c", 64),
				LedgerSeq:           2,
				StateCommitmentHash: strings.Repeat("d", 64),
			},
		},
	}

	var want []byte
	want = append(want, DomainCheckpointBundleV1...)
	want = AppendString(want, "1.0.0")
	want = AppendString(want, "0123456789abcdef")
	want = AppendInt64(want, 2)
	want = AppendString(want, strings.Repeat("a", 64))
	want = AppendInt64(want, 9)
	want = AppendInt64(want, -8)
	want = AppendUint64(want, 2)
	want = AppendString(want, "")
	want = AppendInt64(want, 1)
	want = AppendString(want, strings.Repeat("b", 64))
	want = AppendInt64(want, 0)
	want = AppendString(want, "")
	want = AppendString(want, "net-1")
	want = AppendInt64(want, 4)
	want = AppendString(want, strings.Repeat("c", 64))
	want = AppendInt64(want, 2)
	want = AppendString(want, strings.Repeat("d", 64))

	got := CanonicalBundleBytes(p)
	if !bytes.Equal(got, want) {
		t.Fatalf("CanonicalBundleBytes mismatch:\ngot:  %x\nwant: %x", got, want)
	}
	h := ComputeBundleHash(p)
	if !IsLowerHex64(h) {
		t.Fatalf("ComputeBundleHash = %q, want 64-char lowercase hex", h)
	}

	// Boundary collision check: ("ab", "c") != ("a", "bc").
	p1 := CheckpointBundlePayload{ProtocolVersion: "ab", DBID: "c"}
	p2 := CheckpointBundlePayload{ProtocolVersion: "a", DBID: "bc"}
	if bytes.Equal(CanonicalBundleBytes(p1), CanonicalBundleBytes(p2)) {
		t.Fatalf("CanonicalBundleBytes collided across ProtocolVersion/DBID boundary")
	}
}

func TestSignAndVerifyBundleAuthFirstAndMultiKeyAndQuorum(t *testing.T) {
	op1 := testSigner(t, 0x11, "witness-1")
	op2 := testSigner(t, 0x22, "witness-2")
	op3 := testSigner(t, 0x33, "witness-3")
	rogue := testSigner(t, 0x99, "rogue")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()
	defer rogue.Close()

	p := baseBundlePayload()
	// Mutating caller slice after SignBundle must not affect signed bundle.
	signed, err := op1.SignBundle(p)
	if err != nil {
		t.Fatalf("SignBundle: %v", err)
	}
	p.Scopes[1].AuditSeq = 9999
	if err := op1.Verifier().VerifyBundle(signed); err != nil {
		t.Fatalf("VerifyBundle failed after caller mutated original slice: %v", err)
	}

	// SignBundle rejects invalid payload before signing.
	badPayload := baseBundlePayload()
	badPayload.ProtocolVersion = ""
	if _, err := op1.SignBundle(badPayload); !errors.Is(err, ErrInvalidBundlePayload) {
		t.Fatalf("SignBundle(invalid) err = %v, want ErrInvalidBundlePayload", err)
	}

	// Closed / nil signer rejected.
	closedSigner := testSigner(t, 0x44, "closed")
	closedSigner.Close()
	if _, err := closedSigner.SignBundle(baseBundlePayload()); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("SignBundle(closed) err = %v, want ErrSignerClosed", err)
	}
	var nilSigner *Ed25519CheckpointSigner
	if _, err := nilSigner.SignBundle(baseBundlePayload()); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("SignBundle(nil) err = %v, want ErrSignerClosed", err)
	}

	// VerifyBundle auth-first: forged signature + invalid payload MUST fail with ErrInvalidSignature!
	forgedBad := &SignedCheckpointBundle{
		Payload:      badPayload,
		SignerID:     "witness-1",
		SignatureHex: strings.Repeat("00", 64),
	}
	if err := op1.Verifier().VerifyBundle(forgedBad); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("VerifyBundle(forged+bad payload) err = %v, want ErrInvalidSignature", err)
	}

	// VerifyBundle with validly signed malformed payload fails payload validation.
	validSigBadPayload := makeRawSignedBundle(op1, badPayload)
	if err := op1.Verifier().VerifyBundle(validSigBadPayload); !errors.Is(err, ErrInvalidBundlePayload) {
		t.Fatalf("VerifyBundle(valid sig + bad payload) err = %v, want ErrInvalidBundlePayload", err)
	}

	// VerifyBundle edge errors: nil verifier, nil bundle, signer mismatch, bad hex, any-ID verifier.
	var nilVerifier *Ed25519CheckpointVerifier
	if err := nilVerifier.VerifyBundle(signed); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("nil verifier err = %v, want ErrInvalidPublicKey", err)
	}
	if err := op1.Verifier().VerifyBundle(nil); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("nil bundle err = %v, want ErrInvalidSignature", err)
	}
	if err := op2.Verifier().VerifyBundle(signed); !errors.Is(err, ErrSignerIDMismatch) {
		t.Fatalf("wrong signer_id err = %v, want ErrSignerIDMismatch", err)
	}
	badHex := *signed
	badHex.SignatureHex = "not-hex"
	if err := op1.Verifier().VerifyBundle(&badHex); !errors.Is(err, ErrInvalidSignatureEncoding) {
		t.Fatalf("bad hex err = %v, want ErrInvalidSignatureEncoding", err)
	}
	anyV, err := NewEd25519CheckpointVerifierAnyID(op1.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := anyV.VerifyBundle(signed); err != nil {
		t.Fatalf("anyID verifier failed: %v", err)
	}

	// MultiKeyCheckpointVerifier: valid, empty signer_id, unknown signer, nil receiver, nil bundle.
	mk := NewMultiKeyCheckpointVerifier()
	if err := mk.TryInsert("witness-1", op1.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := mk.TryInsert("witness-2", op2.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := mk.VerifyBundle(signed); err != nil {
		t.Fatalf("MultiKey.VerifyBundle: %v", err)
	}
	if err := mk.VerifyBundle(nil); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("MultiKey.VerifyBundle(nil) err = %v, want ErrInvalidSignature", err)
	}
	emptyIDBundle := *signed
	emptyIDBundle.SignerID = ""
	if err := mk.VerifyBundle(&emptyIDBundle); !errors.Is(err, ErrEmptySignerID) {
		t.Fatalf("MultiKey.VerifyBundle(empty id) err = %v, want ErrEmptySignerID", err)
	}
	rogueSigned, err := rogue.SignBundle(baseBundlePayload())
	if err != nil {
		t.Fatal(err)
	}
	if err := mk.VerifyBundle(rogueSigned); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("MultiKey.VerifyBundle(unknown) err = %v, want ErrUnknownSigner", err)
	}
	var nilMK *MultiKeyCheckpointVerifier
	if err := nilMK.VerifyBundle(signed); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("nil MultiKey err = %v, want ErrUnknownSigner", err)
	}

	// Quorum 2-of-3 bundle verification.
	quorum, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "witness-1", PublicKey: op1.PublicKey()},
		{SignerID: "witness-2", PublicKey: op2.PublicKey()},
		{SignerID: "witness-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	payload := baseBundlePayload()
	s1, _ := op1.SignBundle(payload)
	s2, _ := op2.SignBundle(payload)
	s3, _ := op3.SignBundle(payload)

	qb := NewQuorumCheckpointBundle(payload)
	if err := qb.PushSigned(s1); err != nil {
		t.Fatal(err)
	}
	if err := qb.PushSigned(s2); err != nil {
		t.Fatal(err)
	}
	// PushSigned rejects mismatched payload and nil.
	diffPayload := payload
	diffPayload.BackupSeq++
	sDiff, _ := op3.SignBundle(diffPayload)
	if err := qb.PushSigned(sDiff); !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("PushSigned(mismatch) err = %v, want ErrPayloadMismatch", err)
	}
	if err := qb.PushSigned(nil); !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("PushSigned(nil) err = %v, want ErrPayloadMismatch", err)
	}

	qv, err := quorum.VerifyQuorumBundle(&qb)
	if err != nil {
		t.Fatalf("VerifyQuorumBundle: %v", err)
	}
	if len(qv.VerifiedSigners) != 2 || qv.Threshold != 2 || qv.TotalTrusted != 3 {
		t.Fatalf("unexpected QuorumVerification: %+v", qv)
	}

	// Nil quorum / nil bundle.
	var nilQuorum *Ed25519QuorumVerifier
	if _, err := nilQuorum.VerifyQuorumBundle(&qb); !errors.Is(err, ErrInvalidThreshold) {
		t.Fatalf("nil quorum err = %v, want ErrInvalidThreshold", err)
	}
	if _, err := quorum.VerifyQuorumBundle(nil); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("nil quorum bundle err = %v, want ErrInvalidSignature", err)
	}

	// Empty attestation signer_id rejected with ErrEmptySignerID.
	qbEmptySigner := NewQuorumCheckpointBundle(payload)
	qbEmptySigner.Attestations = append(qbEmptySigner.Attestations, CheckpointAttestation{
		SignerID:     "",
		SignatureHex: s1.SignatureHex,
	})
	if _, err := quorum.VerifyQuorumBundle(&qbEmptySigner); !errors.Is(err, ErrEmptySignerID) {
		t.Fatalf("empty signer_id err = %v, want ErrEmptySignerID", err)
	}

	// Duplicate signer rejected.
	qbDup := NewQuorumCheckpointBundle(payload)
	_ = qbDup.PushSigned(s1)
	_ = qbDup.PushSigned(s1)
	if _, err := quorum.VerifyQuorumBundle(&qbDup); !errors.Is(err, ErrDuplicateSigner) {
		t.Fatalf("duplicate signer err = %v, want ErrDuplicateSigner", err)
	}

	// Unknown signer rejected.
	qbUnknown := NewQuorumCheckpointBundle(payload)
	_ = qbUnknown.PushSigned(s1)
	_ = qbUnknown.PushSigned(rogueSigned)
	if _, err := quorum.VerifyQuorumBundle(&qbUnknown); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("unknown signer err = %v, want ErrUnknownSigner", err)
	}

	// 2 valid + 1 forged MUST fail (no silent skip!).
	qbForged := NewQuorumCheckpointBundle(payload)
	_ = qbForged.PushSigned(s1)
	_ = qbForged.PushSigned(s2)
	forgedS3 := *s3
	forgedS3.SignatureHex = strings.Repeat("00", 64)
	_ = qbForged.PushSigned(&forgedS3)
	if _, err := quorum.VerifyQuorumBundle(&qbForged); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("2 valid + 1 forged err = %v, want ErrInvalidSignature", err)
	}

	// Insufficient quorum (1-of-3) rejected BEFORE invalid payload!
	qbShortBad := NewQuorumCheckpointBundle(badPayload)
	_ = qbShortBad.PushSigned(makeRawSignedBundle(op1, badPayload))
	if _, err := quorum.VerifyQuorumBundle(&qbShortBad); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("insufficient quorum + bad payload err = %v, want ErrInsufficientQuorum", err)
	}

	// Valid 2-of-3 quorum over malformed payload fails payload validation after quorum passes.
	qbValidBad := NewQuorumCheckpointBundle(badPayload)
	_ = qbValidBad.PushSigned(makeRawSignedBundle(op1, badPayload))
	_ = qbValidBad.PushSigned(makeRawSignedBundle(op2, badPayload))
	if _, err := quorum.VerifyQuorumBundle(&qbValidBad); !errors.Is(err, ErrInvalidBundlePayload) {
		t.Fatalf("valid quorum + bad payload err = %v, want ErrInvalidBundlePayload", err)
	}
}

type customBundleVerifier struct {
	inner *Ed25519CheckpointVerifier
}

func (c customBundleVerifier) VerifyBundle(b *SignedCheckpointBundle) error {
	return c.inner.VerifyBundle(b)
}

func TestBundleProgressionTenantDeletionEquivocationAndChainContinuity(t *testing.T) {
	op1 := testSigner(t, 0x11, "witness-1")
	op2 := testSigner(t, 0x22, "witness-2")
	op3 := testSigner(t, 0x33, "witness-3")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	mk := NewMultiKeyCheckpointVerifier()
	_ = mk.TryInsert("witness-1", op1.PublicKey())
	_ = mk.TryInsert("witness-2", op2.PublicKey())

	quorum, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "witness-1", PublicKey: op1.PublicKey()},
		{SignerID: "witness-2", PublicKey: op2.PublicKey()},
		{SignerID: "witness-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	signQ := func(p CheckpointBundlePayload) *QuorumCheckpointBundle {
		qb := NewQuorumCheckpointBundle(p)
		s1, err := op1.SignBundle(p)
		if err != nil {
			t.Fatalf("op1 SignBundle: %v", err)
		}
		s2, err := op2.SignBundle(p)
		if err != nil {
			t.Fatalf("op2 SignBundle: %v", err)
		}
		_ = qb.PushSigned(s1)
		_ = qb.PushSigned(s2)
		return &qb
	}

	// Step 1 (Genesis): empty DB (DBID == "", CheckpointSeq == 1, PrevBundleHash == "").
	p0 := CheckpointBundlePayload{
		ProtocolVersion: ProtocolVersionV1,
		DBID:            "",
		CheckpointSeq:   1,
		PrevBundleHash:  "",
		BackupSeq:       0,
		CreatedAtMs:     1700000000000,
		Scopes: []BundleScopeCommitment{
			{ScopeID: "", AuditSeq: 0, AuditHash: "", LedgerSeq: 0},
		},
	}
	b0, err := op1.SignBundle(p0)
	if err != nil {
		t.Fatal(err)
	}
	q0 := signQ(p0)

	// Idempotent check at genesis checkpoint_seq == 1 succeeds.
	if err := VerifyBundleProgression(b0, b0, mk); err != nil {
		t.Fatalf("idempotent genesis progression failed: %v", err)
	}
	if err := quorum.VerifyQuorumBundleProgression(q0, q0); err != nil {
		t.Fatalf("idempotent quorum genesis progression failed: %v", err)
	}

	// Step 2: Transition genesis empty DBID -> bound DBID, CheckpointSeq 1 -> 2, add network scope.
	p1 := CheckpointBundlePayload{
		ProtocolVersion: ProtocolVersionV1,
		DBID:            testDBID(),
		CheckpointSeq:   2,
		PrevBundleHash:  ComputeBundleHash(p0),
		BackupSeq:       1,
		CreatedAtMs:     1700000010000,
		Scopes: []BundleScopeCommitment{
			{ScopeID: "", AuditSeq: 2, AuditHash: testAuditHash("p-2"), LedgerSeq: 0},
			{
				ScopeID:             "01950000-0000-7000-8000-000000000010",
				AuditSeq:            5,
				AuditHash:           testAuditHash("n10-5"),
				LedgerSeq:           2,
				StateCommitmentHash: testAuditHash("c10-2"),
			},
		},
	}
	// Signed by rotated key witness-2!
	b1, err := op2.SignBundle(p1)
	if err != nil {
		t.Fatal(err)
	}
	q1 := signQ(p1)

	if err := VerifyBundleProgression(b0, b1, mk); err != nil {
		t.Fatalf("genesis->step2 progression failed: %v", err)
	}
	if err := VerifyQuorumBundleProgression(q0, q1, quorum); err != nil {
		t.Fatalf("quorum genesis->step2 failed: %v", err)
	}

	// Custom external CheckpointBundleVerifier fallback path works too.
	b0ByOp1, _ := op1.SignBundle(p0)
	b1ByOp1, _ := op1.SignBundle(p1)
	if err := VerifyBundleProgression(b0ByOp1, b1ByOp1, customBundleVerifier{inner: op1.Verifier()}); err != nil {
		t.Fatalf("custom verifier progression failed: %v", err)
	}

	// Step 3: Add second tenant, advance net-10, tolerate minor backward CreatedAtMs skew.
	p2 := CheckpointBundlePayload{
		ProtocolVersion: ProtocolVersionV1,
		DBID:            testDBID(),
		CheckpointSeq:   3,
		PrevBundleHash:  ComputeBundleHash(p1),
		BackupSeq:       2,
		CreatedAtMs:     1700000009500, // slight wall-clock skew backward allowed
		Scopes: []BundleScopeCommitment{
			{ScopeID: "", AuditSeq: 2, AuditHash: testAuditHash("p-2"), LedgerSeq: 0},
			{
				ScopeID:             "01950000-0000-7000-8000-000000000010",
				AuditSeq:            7,
				AuditHash:           testAuditHash("n10-7"),
				LedgerSeq:           3,
				StateCommitmentHash: testAuditHash("c10-3"),
			},
			{
				ScopeID:   "01950000-0000-7000-8000-000000000020",
				AuditSeq:  1,
				AuditHash: testAuditHash("n20-1"),
				LedgerSeq: 1,
			},
		},
	}
	b2, err := op1.SignBundle(p2)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyBundleProgression(b1, b2, mk); err != nil {
		t.Fatalf("step2->step3 progression failed: %v", err)
	}

	// Skip-step progression (1 -> 3): PrevBundleHash is hash(p1), not hash(p0), still valid since seq 3 != 1+1.
	if err := VerifyBundleProgression(b0, b2, mk); err != nil {
		t.Fatalf("skip-step 1->3 progression failed: %v", err)
	}

	// --- Negative & Adversarial Cases ---

	// 1. Auth-first checks (nil verifier, nil bundles, forged prev, forged cand BEFORE payload errors).
	if err := VerifyBundleProgression(b1, b2, nil); !errors.Is(err, ErrInvalidPreviousSignature) {
		t.Fatalf("nil verifier err = %v, want ErrInvalidPreviousSignature", err)
	}
	if err := VerifyBundleProgression(nil, b2, mk); !errors.Is(err, ErrInvalidPreviousSignature) {
		t.Fatalf("nil prev err = %v, want ErrInvalidPreviousSignature", err)
	}
	if err := VerifyBundleProgression(b1, nil, mk); !errors.Is(err, ErrInvalidCandidateSignature) {
		t.Fatalf("nil cand err = %v, want ErrInvalidCandidateSignature", err)
	}
	forgedPrev := *b1
	forgedPrev.SignatureHex = strings.Repeat("00", 64)
	if err := VerifyBundleProgression(&forgedPrev, b2, mk); !errors.Is(err, ErrInvalidPreviousSignature) {
		t.Fatalf("forged prev err = %v, want ErrInvalidPreviousSignature", err)
	}
	forgedCand := *b2
	forgedCand.SignatureHex = strings.Repeat("00", 64)
	if err := VerifyBundleProgression(b1, &forgedCand, mk); !errors.Is(err, ErrInvalidCandidateSignature) {
		t.Fatalf("forged cand err = %v, want ErrInvalidCandidateSignature", err)
	}
	// Quorum nil & forged auth-first.
	if err := VerifyQuorumBundleProgression(q0, q1, nil); !errors.Is(err, ErrInvalidPreviousQuorum) {
		t.Fatalf("nil quorum err = %v, want ErrInvalidPreviousQuorum", err)
	}
	if err := VerifyQuorumBundleProgression(nil, q1, quorum); !errors.Is(err, ErrInvalidPreviousQuorum) {
		t.Fatalf("nil prev quorum err = %v, want ErrInvalidPreviousQuorum", err)
	}
	if err := VerifyQuorumBundleProgression(q0, nil, quorum); !errors.Is(err, ErrInvalidCandidateQuorum) {
		t.Fatalf("nil cand quorum err = %v, want ErrInvalidCandidateQuorum", err)
	}
	shortQ := NewQuorumCheckpointBundle(p1)
	_ = shortQ.PushSigned(b1ByOp1)
	if err := VerifyQuorumBundleProgression(&shortQ, q1, quorum); !errors.Is(err, ErrInvalidPreviousQuorum) {
		t.Fatalf("short prev quorum err = %v, want ErrInvalidPreviousQuorum", err)
	}
	if err := VerifyQuorumBundleProgression(q0, &shortQ, quorum); !errors.Is(err, ErrInvalidCandidateQuorum) {
		t.Fatalf("short cand quorum err = %v, want ErrInvalidCandidateQuorum", err)
	}
	customV := customBundleVerifier{inner: op1.Verifier()}
	forgedPrevOp1 := *b0ByOp1
	forgedPrevOp1.SignatureHex = strings.Repeat("00", 64)
	if err := VerifyBundleProgression(&forgedPrevOp1, b1ByOp1, customV); !errors.Is(err, ErrInvalidPreviousSignature) {
		t.Fatalf("custom verifier forged prev err = %v, want ErrInvalidPreviousSignature", err)
	}
	forgedCandOp1 := *b1ByOp1
	forgedCandOp1.SignatureHex = strings.Repeat("00", 64)
	if err := VerifyBundleProgression(b0ByOp1, &forgedCandOp1, customV); !errors.Is(err, ErrInvalidCandidateSignature) {
		t.Fatalf("custom verifier forged cand err = %v, want ErrInvalidCandidateSignature", err)
	}
	badPrevPayload := cloneBundlePayload(p0)
	badPrevPayload.ProtocolVersion = ""
	rawBadPrev := makeRawSignedBundle(op1, badPrevPayload)
	if err := VerifyBundleProgression(rawBadPrev, b1ByOp1, op1.Verifier()); !errors.Is(err, ErrInvalidBundlePayload) {
		t.Fatalf("valid sig + invalid prev payload err = %v, want ErrInvalidBundlePayload", err)
	}
	if err := VerifyBundleProgression(b0ByOp1, rawBadPrev, op1.Verifier()); !errors.Is(err, ErrInvalidBundlePayload) {
		t.Fatalf("valid sig + invalid cand payload err = %v, want ErrInvalidBundlePayload", err)
	}

	// 2. Protocol version mismatch.
	pWrongProto := cloneBundlePayload(p2)
	pWrongProto.ProtocolVersion = "2.0.0"
	bWrongProto, _ := op1.SignBundle(pWrongProto)
	if err := VerifyBundleProgression(b1, bWrongProto, mk); !errors.Is(err, ErrProtocolVersionMismatch) {
		t.Fatalf("protocol mismatch err = %v, want ErrProtocolVersionMismatch", err)
	}

	// 3. DBID mismatch (once bound).
	pWrongDBID := cloneBundlePayload(p2)
	pWrongDBID.DBID = "0011223344556677"
	bWrongDBID, _ := op1.SignBundle(pWrongDBID)
	if err := VerifyBundleProgression(b1, bWrongDBID, mk); !errors.Is(err, ErrBundleDBIDMismatch) {
		t.Fatalf("dbid mismatch err = %v, want ErrBundleDBIDMismatch", err)
	}

	// 4. CheckpointSeq rollback (3 -> 2).
	if err := VerifyBundleProgression(b2, b1, mk); !errors.Is(err, ErrCheckpointSeqRollback) {
		t.Fatalf("checkpoint_seq rollback err = %v, want ErrCheckpointSeqRollback", err)
	}

	// 5. BackupSeq rollback.
	pBackupRB := cloneBundlePayload(p2)
	pBackupRB.BackupSeq = 0
	bBackupRB, _ := op1.SignBundle(pBackupRB)
	if err := VerifyBundleProgression(b1, bBackupRB, mk); !errors.Is(err, ErrBackupSeqRollback) {
		t.Fatalf("backup_seq rollback err = %v, want ErrBackupSeqRollback", err)
	}

	// 6. Same CheckpointSeq equivocation (differing timestamp or scope hash).
	pEquivSameSeq := cloneBundlePayload(p1)
	pEquivSameSeq.CreatedAtMs++
	bEquivSameSeq, _ := op1.SignBundle(pEquivSameSeq)
	if err := VerifyBundleProgression(b1, bEquivSameSeq, mk); !errors.Is(err, ErrBundleEquivocation) {
		t.Fatalf("same-seq equivocation err = %v, want ErrBundleEquivocation", err)
	}

	// 7. Broken PrevBundleHash chain at CheckpointSeq == prev + 1.
	pBrokenChain := cloneBundlePayload(p2)
	pBrokenChain.PrevBundleHash = strings.Repeat("e", 64)
	bBrokenChain, _ := op1.SignBundle(pBrokenChain)
	if err := VerifyBundleProgression(b1, bBrokenChain, mk); !errors.Is(err, ErrBundleChainBroken) {
		t.Fatalf("broken prev_bundle_hash err = %v, want ErrBundleChainBroken", err)
	}

	// 8. Tenant deletion defense: deleting network scope OR platform scope fails closed!
	pDelTenant := cloneBundlePayload(p2)
	pDelTenant.Scopes = []BundleScopeCommitment{p2.Scopes[0], p2.Scopes[2]} // dropped net-10!
	bDelTenant, _ := op1.SignBundle(pDelTenant)
	if err := VerifyBundleProgression(b1, bDelTenant, mk); !errors.Is(err, ErrBundleScopeDeleted) {
		t.Fatalf("deleted tenant err = %v, want ErrBundleScopeDeleted", err)
	}
	pDelPlatform := cloneBundlePayload(p2)
	pDelPlatform.Scopes = p2.Scopes[1:] // dropped platform ""!
	bDelPlatform, _ := op1.SignBundle(pDelPlatform)
	if err := VerifyBundleProgression(b1, bDelPlatform, mk); !errors.Is(err, ErrBundleScopeDeleted) {
		t.Fatalf("deleted platform err = %v, want ErrBundleScopeDeleted", err)
	}

	// 9. Selective per-scope rollback: audit_seq rollback and ledger_seq rollback.
	pScopeAuditRB := cloneBundlePayload(p2)
	pScopeAuditRB.Scopes[1].AuditSeq = 4
	pScopeAuditRB.Scopes[1].AuditHash = testAuditHash("n10-4")
	bScopeAuditRB, _ := op1.SignBundle(pScopeAuditRB)
	if err := VerifyBundleProgression(b1, bScopeAuditRB, mk); !errors.Is(err, ErrAuditSeqRollback) {
		t.Fatalf("scope audit_seq rollback err = %v, want ErrAuditSeqRollback", err)
	}

	pScopeLedgerRB := cloneBundlePayload(p2)
	pScopeLedgerRB.Scopes[1].LedgerSeq = 1
	bScopeLedgerRB, _ := op1.SignBundle(pScopeLedgerRB)
	if err := VerifyBundleProgression(b1, bScopeLedgerRB, mk); !errors.Is(err, ErrLedgerSeqRollback) {
		t.Fatalf("scope ledger_seq rollback err = %v, want ErrLedgerSeqRollback", err)
	}

	// 10. Per-scope audit_hash equivocation at equal AuditSeq (different CheckpointSeq).
	pScopeAuditEquiv := cloneBundlePayload(p2)
	pScopeAuditEquiv.Scopes[0].AuditHash = testAuditHash("p-2-fork")
	bScopeAuditEquiv, _ := op1.SignBundle(pScopeAuditEquiv)
	err = VerifyBundleProgression(b1, bScopeAuditEquiv, mk)
	if !errors.Is(err, ErrAuditHashEquivocation) || !errors.Is(err, ErrBundleEquivocation) {
		t.Fatalf("scope audit_hash equivocation err = %v, want ErrAuditHashEquivocation+ErrBundleEquivocation", err)
	}

	// 11. Per-scope StateCommitmentHash equivocation (both diverging AND stripping to "") at equal (AuditSeq, LedgerSeq).
	pScopeCommitEquiv := cloneBundlePayload(p2)
	pScopeCommitEquiv.Scopes[1] = BundleScopeCommitment{
		ScopeID:             "01950000-0000-7000-8000-000000000010",
		AuditSeq:            5,
		AuditHash:           testAuditHash("n10-5"),
		LedgerSeq:           2,
		StateCommitmentHash: testAuditHash("c10-2-fork"),
	}
	bScopeCommitEquiv, _ := op1.SignBundle(pScopeCommitEquiv)
	err = VerifyBundleProgression(b1, bScopeCommitEquiv, mk)
	if !errors.Is(err, ErrBundleEquivocation) || !errors.Is(err, ErrCommitmentEquivocation) {
		t.Fatalf("scope state_commitment_hash equivocation err = %v, want ErrBundleEquivocation+ErrCommitmentEquivocation", err)
	}

	pScopeCommitStrip := cloneBundlePayload(pScopeCommitEquiv)
	pScopeCommitStrip.Scopes[1].StateCommitmentHash = ""
	bScopeCommitStrip, _ := op1.SignBundle(pScopeCommitStrip)
	err = VerifyBundleProgression(b1, bScopeCommitStrip, mk)
	if !errors.Is(err, ErrBundleEquivocation) || !errors.Is(err, ErrCommitmentEquivocation) {
		t.Fatalf("scope state_commitment_hash stripping err = %v, want ErrBundleEquivocation+ErrCommitmentEquivocation", err)
	}
}

func TestBundleCrossDomainNonReplayAndSeededTamper(t *testing.T) {
	const seed uint64 = 2026123001
	t.Logf("seed=%d", seed)
	rng := rand.New(rand.NewPCG(seed, seed^0x5a5a5a5a))

	signer := testSigner(t, 0x55, "witness-prop")
	defer signer.Close()
	verifier := signer.Verifier()

	// Cross-domain signature non-replay between checkpoint.v1, state.checkpoint.v1, and checkpoint.bundle.v1.
	cpSigned, err := signer.SignCheckpoint(baseCheckpointPayload())
	if err != nil {
		t.Fatal(err)
	}
	bundleSigned, err := signer.SignBundle(baseBundlePayload())
	if err != nil {
		t.Fatal(err)
	}
	snapCommit, err := BuildStateCommitment(makeValidSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	stPayload, err := NewStateCheckpointPayload(snapCommit, 1, 1700000000000)
	if err != nil {
		t.Fatal(err)
	}
	stSigned, err := signer.SignStateCheckpoint(stPayload)
	if err != nil {
		t.Fatal(err)
	}

	replayedToBundle := *bundleSigned
	replayedToBundle.SignatureHex = cpSigned.SignatureHex
	if err := verifier.VerifyBundle(&replayedToBundle); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("checkpoint.v1 sig replayed to bundle err = %v, want ErrInvalidSignature", err)
	}
	replayedToBundle.SignatureHex = stSigned.SignatureHex
	if err := verifier.VerifyBundle(&replayedToBundle); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("state.checkpoint.v1 sig replayed to bundle err = %v, want ErrInvalidSignature", err)
	}
	replayedToCP := cpSigned
	replayedToCP.SignatureHex = bundleSigned.SignatureHex
	if err := verifier.VerifyCheckpoint(replayedToCP); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("bundle sig replayed to checkpoint.v1 err = %v, want ErrInvalidSignature", err)
	}
	replayedToState := stSigned
	replayedToState.SignatureHex = bundleSigned.SignatureHex
	if err := verifier.VerifyStateCheckpoint(replayedToState); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("bundle sig replayed to state.checkpoint.v1 err = %v, want ErrInvalidSignature", err)
	}

	// Seeded property test: random single-bit / single-field mutations fail verification.
	hexChars := "0123456789abcdef"
	randHex := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = hexChars[rng.IntN(16)]
		}
		return string(b)
	}

	for iter := 0; iter < 25; iter++ {
		nScopes := 1 + rng.IntN(4)
		scopes := make([]BundleScopeCommitment, 0, nScopes+1)
		scopes = append(scopes, BundleScopeCommitment{
			ScopeID:   "",
			AuditSeq:  int64(1 + rng.IntN(50)),
			AuditHash: randHex(64),
			LedgerSeq: 0,
		})
		for s := 0; s < nScopes; s++ {
			stHash := ""
			if rng.IntN(2) == 1 {
				stHash = randHex(64)
			}
			scopes = append(scopes, BundleScopeCommitment{
				ScopeID:             "01950000-0000-7000-8000-0000000000" + string([]byte{'1' + byte(s), '0'}),
				AuditSeq:            int64(1 + rng.IntN(100)),
				AuditHash:           randHex(64),
				LedgerSeq:           int64(rng.IntN(100)),
				StateCommitmentHash: stHash,
			})
		}
		p := CheckpointBundlePayload{
			ProtocolVersion: ProtocolVersionV1,
			DBID:            randHex(16),
			CheckpointSeq:   int64(2 + iter),
			PrevBundleHash:  randHex(64),
			BackupSeq:       int64(1 + rng.IntN(1000)),
			CreatedAtMs:     1700000000000 + int64(rng.IntN(1000000)),
			Scopes:          scopes,
		}
		sb, err := signer.SignBundle(p)
		if err != nil {
			t.Fatalf("iter %d SignBundle: %v", iter, err)
		}
		if err := verifier.VerifyBundle(sb); err != nil {
			t.Fatalf("iter %d VerifyBundle: %v", iter, err)
		}

		// Tamper BackupSeq -> MUST fail signature verification.
		tampered := *sb
		tampered.Payload = cloneBundlePayload(sb.Payload)
		tampered.Payload.BackupSeq++
		if err := verifier.VerifyBundle(&tampered); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("iter %d tampered BackupSeq err = %v, want ErrInvalidSignature", iter, err)
		}

		// Tamper a random scope's LedgerSeq -> MUST fail signature verification.
		tamperedScope := *sb
		tamperedScope.Payload = cloneBundlePayload(sb.Payload)
		tamperedScope.Payload.Scopes[1].LedgerSeq++
		if err := verifier.VerifyBundle(&tamperedScope); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("iter %d tampered scope err = %v, want ErrInvalidSignature", iter, err)
		}
	}
}
