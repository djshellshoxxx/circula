package statecommit

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func seedFilled(b byte) [32]byte {
	var s [32]byte
	for i := range s {
		s[i] = b
	}
	return s
}

func testSigner(t *testing.T, seedByte byte, id string) *Ed25519CheckpointSigner {
	t.Helper()
	s, err := NewEd25519CheckpointSignerFromSeedWithID(seedFilled(seedByte), id)
	if err != nil {
		t.Fatalf("NewEd25519CheckpointSignerFromSeedWithID: %v", err)
	}
	return s
}

func baseCheckpointPayload() CheckpointPayload {
	return CheckpointPayload{
		NetworkID:   "net-alpha",
		AuditSeq:    10,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   42,
		BackupSeq:   7,
		CreatedAtMs: 1700000000000,
	}
}

func TestRFC8032KnownAnswerVectors(t *testing.T) {
	// Official RFC 8032 Section 7.1 Test Vectors 1, 2, and 3.
	vectors := []struct {
		name string
		seed string
		pub  string
		msg  string
		sig  string
	}{
		{
			name: "RFC8032_Test1_empty",
			seed: "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60",
			pub:  "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a",
			msg:  "",
			sig:  "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b",
		},
		{
			name: "RFC8032_Test2_1byte",
			seed: "4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb",
			pub:  "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c",
			msg:  "72",
			sig:  "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00",
		},
		{
			name: "RFC8032_Test3_2bytes",
			seed: "c5aa8df43f9f837bedb7442f31dcb7b166d38535076f094b85ce3a2e0b4458f7",
			pub:  "fc51cd8e6218a1a38da47ed00230f0580816ed13ba3303ac5deb911548908025",
			msg:  "af82",
			sig:  "6291d657deec24024827e69c3abe01a30ce548a284743a445e3680d7db5ac3ac18ff9b538d16f290ae67f760984dc6594a7c15e9716ed28dc027beceea1ec40a",
		},
	}

	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			seedSlice, err := hex.DecodeString(tc.seed)
			if err != nil {
				t.Fatal(err)
			}
			var seed [32]byte
			copy(seed[:], seedSlice)
			signer := NewEd25519CheckpointSignerFromSeed(seed)
			defer signer.Close()

			if got := signer.PublicKey().Hex(); got != tc.pub {
				t.Fatalf("pub = %s, want %s", got, tc.pub)
			}
			if got := signer.SignerID(); got != tc.pub {
				t.Fatalf("default signer_id = %s, want %s", got, tc.pub)
			}

			msg, _ := hex.DecodeString(tc.msg)
			wantSig, _ := hex.DecodeString(tc.sig)
			gotSig := ed25519.Sign(signer.priv, msg)
			if !bytes.Equal(gotSig, wantSig) {
				t.Fatalf("sig = %x, want %x", gotSig, wantSig)
			}

			pk, err := ParseEd25519PublicKeyHex(tc.pub)
			if err != nil {
				t.Fatalf("ParseEd25519PublicKeyHex: %v", err)
			}
			if err := VerifyStrict(pk, msg, wantSig); err != nil {
				t.Fatalf("VerifyStrict failed on RFC 8032 vector: %v", err)
			}
		})
	}
}

func TestStrictEd25519RejectsAll8TorsionPointsNonCanonicalAndOffCurveKeys(t *testing.T) {
	// All 8 canonical small-order Curve25519 torsion points + 2 non-canonical x=0, sign=1 encodings.
	torsionHexes := []struct {
		name string
		hex  string
	}{
		{"order1_identity", "0100000000000000000000000000000000000000000000000000000000000000"},
		{"order1_noncanon_x0_sign1", "0100000000000000000000000000000000000000000000000000000000000080"},
		{"order2_neg_one", "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"},
		{"order2_noncanon_x0_sign1", "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"},
		{"order4_pos", "0000000000000000000000000000000000000000000000000000000000000000"},
		{"order4_neg", "0000000000000000000000000000000000000000000000000000000000000080"},
		{"order8_1", "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05"},
		{"order8_2", "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85"},
		{"order8_3", "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a"},
		{"order8_4", "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa"},
	}

	for _, tc := range torsionHexes {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseEd25519PublicKeyHex(tc.hex); !errors.Is(err, ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKeyHex(%s) err = %v, want ErrInvalidPublicKey", tc.name, err)
			}
			raw, _ := hex.DecodeString(tc.hex)
			if _, err := ParseEd25519PublicKey(raw); !errors.Is(err, ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKey(%s) err = %v, want ErrInvalidPublicKey", tc.name, err)
			}
		})
	}

	// Non-canonical y >= 2^255 - 19 aliasing: y=3 is a real valid non-weak curve
	// point, while y+p (0xf0, 0xff, ..., 0x7f) is accepted by Go stdlib's
	// non-strict decoder but MUST be rejected by ParseEd25519PublicKey!
	canonY3Hex := "0300000000000000000000000000000000000000000000000000000000000000"
	nonCanonY3PlusPHex := "f0ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"
	pkY3, err := ParseEd25519PublicKeyHex(canonY3Hex)
	if err != nil {
		t.Fatalf("canonical y=3 key must be accepted: %v", err)
	}
	if _, err := ParseEd25519PublicKeyHex(nonCanonY3PlusPHex); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("non-canonical y=3+p err = %v, want ErrInvalidPublicKey", err)
	}
	// Verify all 19 non-canonical values y in [p, 2^255-1] for both sign bits are rejected.
	for low := 0xed; low <= 0xff; low++ {
		for _, top := range []byte{0x7f, 0xff} {
			var b [32]byte
			for i := 1; i <= 30; i++ {
				b[i] = 0xff
			}
			b[0] = byte(low)
			b[31] = top
			if _, err := ParseEd25519PublicKey(b[:]); !errors.Is(err, ErrInvalidPublicKey) {
				t.Fatalf("non-canonical low=0x%02x top=0x%02x err = %v, want ErrInvalidPublicKey", low, top, err)
			}
		}
	}

	// Off-curve point (y=2 has no square root x on Curve25519) rejected via stdlib probe.
	offCurveHex := "0200000000000000000000000000000000000000000000000000000000000000"
	if _, err := ParseEd25519PublicKeyHex(offCurveHex); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("off-curve point y=2 err = %v, want ErrInvalidPublicKey", err)
	}

	// Zero-value Ed25519PublicKey fails closed everywhere.
	var zeroPK Ed25519PublicKey
	if zeroPK.IsValid() {
		t.Fatalf("zero Ed25519PublicKey must not be valid")
	}
	if zeroPK.Equal(pkY3) {
		t.Fatalf("zero Ed25519PublicKey must not equal valid key")
	}
	if _, err := NewEd25519CheckpointVerifier(zeroPK); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("NewEd25519CheckpointVerifier(zero) err = %v, want ErrInvalidPublicKey", err)
	}
	if err := VerifyStrict(zeroPK, []byte("msg"), make([]byte, 64)); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("VerifyStrict(zero) err = %v, want ErrInvalidPublicKey", err)
	}
}

func TestVerifyStrictRejectsMalleableSAndRealSmallOrderRSignature(t *testing.T) {
	// 1. Malleable S + L signature MUST be rejected.
	s := NewEd25519CheckpointSignerFromSeed(seedFilled(0x88))
	defer s.Close()
	signed, err := s.SignCheckpoint(baseCheckpointPayload())
	if err != nil {
		t.Fatalf("SignCheckpoint: %v", err)
	}
	rawSig, _ := hex.DecodeString(signed.SignatureHex)
	var carry uint16
	for i := 0; i < 32; i++ {
		sum := uint16(rawSig[32+i]) + uint16(ed25519OrderL[i]) + carry
		rawSig[32+i] = byte(sum & 0xff)
		carry = sum >> 8
	}
	if carry != 0 {
		t.Fatalf("expected S + L to fit in 256 bits")
	}
	malleable := signed
	malleable.SignatureHex = hex.EncodeToString(rawSig)
	if err := s.Verifier().VerifyCheckpoint(malleable); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("malleable S+L err = %v, want ErrInvalidSignature", err)
	}

	// Exact boundary S == L MUST be rejected.
	eqL := make([]byte, 64)
	copy(eqL[:32], rawSig[:32])
	copy(eqL[32:], ed25519OrderL[:])
	if err := VerifyStrict(s.PublicKey(), CanonicalCheckpointBytes(signed.Payload), eqL); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("S == L err = %v, want ErrInvalidSignature", err)
	}

	// 2. Real valid-equation signature with small-order R (order-2 torsion point T):
	// A = [7]B + T (valid non-weak point of order 2*L), R = T, S = (k * 7) mod L
	// where k = SHA512(R || A || msg) mod L is odd, so [S]B == R + [k]A holds!
	// Go stdlib crypto/ed25519.Verify ACCEPTS this signature, proving that
	// VerifyStrict's explicit small-order R check actively hardens beyond stdlib!
	pubHex := "359dbf604a3b3bedc20d5408b9d4770fbe52c922979b3178d02ab8d41c9c3a4e"
	sigHex := "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f2562f31c3a969c053dfcfcea9a2d9f7077085ec390ab2f8bbb20faf339900a03"
	msg := []byte("circula-small-order-r-vector-2")

	pubRaw, _ := hex.DecodeString(pubHex)
	sigRaw, _ := hex.DecodeString(sigHex)
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), msg, sigRaw) {
		t.Fatalf("expected Go stdlib ed25519.Verify to accept the small-order-R equation vector")
	}
	pk, err := ParseEd25519PublicKey(pubRaw)
	if err != nil {
		t.Fatalf("expected A = [7]B + T to be a valid non-weak public key: %v", err)
	}
	if err := VerifyStrict(pk, msg, sigRaw); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("VerifyStrict(small-order R) err = %v, want ErrInvalidSignature", err)
	}

	// 3. Non-canonical R (y_R >= p) MUST be rejected.
	nonCanonRSig := make([]byte, 64)
	copy(nonCanonRSig, sigRaw)
	nonCanonRSig[0] = 0xf0
	for i := 1; i <= 30; i++ {
		nonCanonRSig[i] = 0xff
	}
	nonCanonRSig[31] = 0x7f
	if err := VerifyStrict(pk, msg, nonCanonRSig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("VerifyStrict(non-canonical R) err = %v, want ErrInvalidSignature", err)
	}
}

func TestSignerRedactionAndCloseScrubbing(t *testing.T) {
	s := testSigner(t, 0x42, "op-1")
	rendered := fmt.Sprintf("%v | %#v", s, s)
	if !strings.Contains(rendered, "op-1") || !strings.Contains(rendered, "[REDACTED]") {
		t.Fatalf("unexpected signer format: %s", rendered)
	}
	if strings.Contains(rendered, "424242") {
		t.Fatalf("signer format leaked private seed bytes: %s", rendered)
	}

	// Retain backing slice reference to verify Close scrubs private bytes in place.
	privBacking := s.priv
	s.Close()
	for i, b := range privBacking {
		if b != 0 {
			t.Fatalf("priv[%d] = 0x%02x after Close(), expected 0x00", i, b)
		}
	}
	if _, err := s.SignCheckpoint(baseCheckpointPayload()); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("SignCheckpoint after Close err = %v, want ErrSignerClosed", err)
	}
	if _, err := s.SignStateCheckpoint(StateCheckpointPayload{}); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("SignStateCheckpoint after Close err = %v, want ErrSignerClosed", err)
	}

	// Generated OS-CSPRNG signer works end-to-end.
	gen, err := GenerateEd25519CheckpointSigner(nil, "ephemeral-witness")
	if err != nil {
		t.Fatalf("GenerateEd25519CheckpointSigner: %v", err)
	}
	defer gen.Close()
	sc, err := gen.SignCheckpoint(baseCheckpointPayload())
	if err != nil {
		t.Fatalf("SignCheckpoint(generated): %v", err)
	}
	if err := gen.Verifier().VerifyCheckpoint(sc); err != nil {
		t.Fatalf("VerifyCheckpoint(generated): %v", err)
	}
}

func TestQuorumAndProgressionAndMultiKeyRotation(t *testing.T) {
	op1 := testSigner(t, 0x01, "operator-1")
	op2 := testSigner(t, 0x02, "operator-2")
	op3 := testSigner(t, 0x03, "operator-3")
	rogue := testSigner(t, 0x99, "rogue")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()
	defer rogue.Close()

	// Quorum construction rejections.
	if _, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "op-1", PublicKey: op1.PublicKey()},
		{SignerID: "op-1-alias", PublicKey: op1.PublicKey()},
	}, 2); !errors.Is(err, ErrDuplicateTrustedPublicKey) {
		t.Fatalf("duplicate pubkey err = %v, want ErrDuplicateTrustedPublicKey", err)
	}
	if _, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "op-1", PublicKey: op1.PublicKey()},
		{SignerID: "op-1", PublicKey: op2.PublicKey()},
	}, 1); !errors.Is(err, ErrDuplicateTrustedSigner) {
		t.Fatalf("duplicate signer_id err = %v, want ErrDuplicateTrustedSigner", err)
	}
	if _, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "op-1", PublicKey: op1.PublicKey()},
	}, 0); !errors.Is(err, ErrInvalidThreshold) {
		t.Fatalf("threshold 0 err = %v, want ErrInvalidThreshold", err)
	}
	if _, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "op-1", PublicKey: op1.PublicKey()},
	}, 2); !errors.Is(err, ErrInvalidThreshold) {
		t.Fatalf("threshold > N err = %v, want ErrInvalidThreshold", err)
	}

	quorum, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "operator-1", PublicKey: op1.PublicKey()},
		{SignerID: "operator-2", PublicKey: op2.PublicKey()},
		{SignerID: "operator-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatalf("NewEd25519QuorumVerifier: %v", err)
	}

	p := baseCheckpointPayload()
	s1, _ := op1.SignCheckpoint(p)
	s2, _ := op2.SignCheckpoint(p)
	s3, _ := op3.SignCheckpoint(p)
	sRogue, _ := rogue.SignCheckpoint(p)

	// Valid 2-of-3 passes.
	qOK := NewQuorumCheckpoint(p)
	if err := qOK.PushSigned(s1); err != nil {
		t.Fatal(err)
	}
	if err := qOK.PushSigned(s3); err != nil {
		t.Fatal(err)
	}
	res, err := quorum.Verify(qOK)
	if err != nil {
		t.Fatalf("2-of-3 quorum failed: %v", err)
	}
	if res.Threshold != 2 || res.TotalTrusted != 3 || len(res.VerifiedSigners) != 2 {
		t.Fatalf("unexpected quorum verification result: %+v", res)
	}

	// Duplicate attestation rejected.
	qDup := NewQuorumCheckpoint(p)
	_ = qDup.PushSigned(s1)
	_ = qDup.PushSigned(s1)
	if _, err := quorum.Verify(qDup); !errors.Is(err, ErrDuplicateSigner) {
		t.Fatalf("duplicate signer err = %v, want ErrDuplicateSigner", err)
	}

	// 1-of-3 rejected.
	qShort := NewQuorumCheckpoint(p)
	_ = qShort.PushSigned(s2)
	if _, err := quorum.Verify(qShort); !errors.Is(err, ErrInsufficientQuorum) {
		t.Fatalf("short quorum err = %v, want ErrInsufficientQuorum", err)
	}

	// Unknown signer rejected.
	qUnknown := NewQuorumCheckpoint(p)
	_ = qUnknown.PushSigned(s1)
	_ = qUnknown.PushSigned(sRogue)
	if _, err := quorum.Verify(qUnknown); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("unknown signer err = %v, want ErrUnknownSigner", err)
	}

	// 2 valid + 1 forged signature MUST fail (no silent skip!).
	qForged := NewQuorumCheckpoint(p)
	_ = qForged.PushSigned(s1)
	_ = qForged.PushSigned(s2)
	bad3 := s3
	bad3.SignatureHex = strings.Repeat("00", 64)
	_ = qForged.PushSigned(bad3)
	if _, err := quorum.Verify(qForged); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("2 valid + 1 forged err = %v, want ErrInvalidSignature", err)
	}

	// Multi-key rotation + TryInsert fail-closed.
	ring := NewMultiKeyCheckpointVerifier()
	if err := ring.TryInsert("operator-1", op1.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := ring.TryInsert("operator-2", op2.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := ring.TryInsert("operator-1", op3.PublicKey()); !errors.Is(err, ErrDuplicateTrustedSigner) {
		t.Fatalf("TryInsert duplicate err = %v, want ErrDuplicateTrustedSigner", err)
	}
	p2 := p
	p2.AuditSeq = 11
	p2.AuditHash = strings.Repeat("b", 64)
	p2.BackupSeq = 8
	s2Next, _ := op2.SignCheckpoint(p2)
	if err := VerifyMonotonicProgression(s1, s2Next, ring); err != nil {
		t.Fatalf("key rotation progression failed: %v", err)
	}
	// Original operator-1 key remained intact after rejected duplicate TryInsert.
	if err := ring.VerifyCheckpoint(s1); err != nil {
		t.Fatalf("original key overwritten after duplicate TryInsert: %v", err)
	}
}

func TestStateBoundCheckpointsQuorumProgressionAndSnapshotBinding(t *testing.T) {
	op1 := testSigner(t, 0x11, "witness-1")
	op2 := testSigner(t, 0x22, "witness-2")
	op3 := testSigner(t, 0x33, "witness-3")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	quorum, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "witness-1", PublicKey: op1.PublicKey()},
		{SignerID: "witness-2", PublicKey: op2.PublicKey()},
		{SignerID: "witness-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	snap1 := LedgerSnapshotInput{
		Context:   testContext(),
		LedgerSeq: 1,
		Accounts: []AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: -500},
			{AccountID: "acct-alice", IsSystem: false, Balance: 500},
			{AccountID: "acct-bob", IsSystem: false, Balance: 0},
		},
		Entries: []EntryRecord{
			{EntryID: "ent-1d", TxID: "tx-1", AccountID: "acct-sys", LedgerSeq: 1, Amount: -500, PostedAtMs: 1700000001000},
			{EntryID: "ent-1c", TxID: "tx-1", AccountID: "acct-alice", LedgerSeq: 1, Amount: 500, PostedAtMs: 1700000001000},
		},
		Audit: []AuditAnchorPoint{
			{Seq: 1, Hash: testAuditHash("1")},
		},
	}
	snap2 := makeValidSnapshot()

	c1, err := BuildStateCommitment(snap1)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := BuildStateCommitment(snap2)
	if err != nil {
		t.Fatal(err)
	}

	sp1, err := NewStateCheckpointPayload(c1, 1, 1700000001000)
	if err != nil {
		t.Fatal(err)
	}
	sp2, err := NewStateCheckpointPayload(c2, 2, 1700000002000)
	if err != nil {
		t.Fatal(err)
	}

	// Single-signer verification against snapshot & progression.
	signed1, err := op1.SignStateCheckpoint(sp1)
	if err != nil {
		t.Fatal(err)
	}
	signed2, err := op1.SignStateCheckpoint(sp2)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifySnapshotAgainstStateCheckpoint(snap1, signed1, op1.Verifier()); err != nil {
		t.Fatalf("VerifySnapshotAgainstStateCheckpoint(snap1): %v", err)
	}
	if err := VerifyStateCheckpointProgression(signed1, signed2, op1.Verifier()); err != nil {
		t.Fatalf("VerifyStateCheckpointProgression(1->2): %v", err)
	}

	// Backup-only advance at same state (identical roots & commitment) is valid.
	sp1Backup2 := sp1
	sp1Backup2.BackupSeq = 2
	signed1B2, _ := op1.SignStateCheckpoint(sp1Backup2)
	if err := VerifyStateCheckpointProgression(signed1, signed1B2, op1.Verifier()); err != nil {
		t.Fatalf("backup-only state checkpoint advance failed: %v", err)
	}

	// Tampered snapshot fails VerifySnapshotAgainstStateCheckpoint.
	tamperedSnap := makeValidSnapshot()
	tamperedSnap.Accounts[1].Balance++
	if err := VerifySnapshotAgainstStateCheckpoint(tamperedSnap, signed2, op1.Verifier()); !errors.Is(err, ErrBalanceAdjustment) {
		t.Fatalf("tampered snapshot against state checkpoint err = %v, want ErrBalanceAdjustment", err)
	}

	// Domain separation: a signature over CheckpointPayload cannot verify as SignedStateCheckpoint.
	cp1, _ := op1.SignCheckpoint(CheckpointPayload{
		NetworkID:   sp1.Context.NetworkID,
		AuditSeq:    sp1.AuditSeq,
		AuditHash:   sp1.AuditHash,
		LedgerSeq:   sp1.LedgerSeq,
		BackupSeq:   sp1.BackupSeq,
		CreatedAtMs: sp1.CreatedAtMs,
	})
	crossDomain := SignedStateCheckpoint{
		Payload:      sp1,
		SignerID:     cp1.SignerID,
		SignatureHex: cp1.SignatureHex,
	}
	if err := op1.Verifier().VerifyStateCheckpoint(crossDomain); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("cross-domain checkpoint signature err = %v, want ErrInvalidSignature", err)
	}

	// Rollback & equivocation rejections on SignedStateCheckpoint.
	if err := VerifyStateCheckpointProgression(signed2, signed1, op1.Verifier()); !errors.Is(err, ErrAuditSeqRollback) {
		t.Fatalf("state checkpoint rollback err = %v, want ErrAuditSeqRollback", err)
	}

	// Equivocation at same AuditSeq & LedgerSeq (divergent CommitmentHash / AccountsRoot).
	equivSnap := snap1
	equivSnap.Accounts = []AccountState{
		{AccountID: "acct-sys", IsSystem: true, Balance: -500},
		{AccountID: "acct-alice", IsSystem: false, Balance: 500},
		{AccountID: "acct-carol", IsSystem: false, Balance: 0},
	}
	equivC, err := BuildStateCommitment(equivSnap)
	if err != nil {
		t.Fatal(err)
	}
	equivPayload, err := NewStateCheckpointPayload(equivC, 2, 1700000003000)
	if err != nil {
		t.Fatal(err)
	}
	signedEquiv, _ := op1.SignStateCheckpoint(equivPayload)
	if err := VerifyStateCheckpointProgression(signed1, signedEquiv, op1.Verifier()); !errors.Is(err, ErrCommitmentEquivocation) {
		t.Fatalf("state commitment equivocation err = %v, want ErrCommitmentEquivocation", err)
	}

	// Cross-instance replay on state checkpoint progression.
	otherInstSnap := makeValidSnapshot()
	otherInstSnap.Context.InstanceID = "inst-evil.example.test"
	otherInstC, _ := BuildStateCommitment(otherInstSnap)
	otherInstP, _ := NewStateCheckpointPayload(otherInstC, 3, 1700000004000)
	signedOtherInst, _ := op1.SignStateCheckpoint(otherInstP)
	if err := VerifyStateCheckpointProgression(signed1, signedOtherInst, op1.Verifier()); !errors.Is(err, ErrCrossInstanceReplay) {
		t.Fatalf("cross-instance state checkpoint err = %v, want ErrCrossInstanceReplay", err)
	}

	// Forged CommitmentHash inconsistent with embedded roots is rejected even if signed!
	badCommitPayload := sp2
	badCommitPayload.CommitmentHash = testAuditHash("forged-commit")
	signedBadCommit, _ := op1.SignStateCheckpoint(badCommitPayload)
	if err := VerifyStateCheckpointProgression(signed1, signedBadCommit, op1.Verifier()); !errors.Is(err, ErrCommitmentMismatch) {
		t.Fatalf("inconsistent commitment_hash err = %v, want ErrCommitmentMismatch", err)
	}

	// 2-of-3 QuorumStateCheckpoint verification, progression, and snapshot check.
	q1 := NewQuorumStateCheckpoint(sp1)
	s1w1, _ := op1.SignStateCheckpoint(sp1)
	s1w2, _ := op2.SignStateCheckpoint(sp1)
	if err := q1.PushSigned(s1w1); err != nil {
		t.Fatal(err)
	}
	if err := q1.PushSigned(s1w2); err != nil {
		t.Fatal(err)
	}
	if err := q1.PushSigned(signed2); !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("PushSigned mismatched payload err = %v, want ErrPayloadMismatch", err)
	}

	q2 := NewQuorumStateCheckpoint(sp2)
	s2w2, _ := op2.SignStateCheckpoint(sp2)
	s2w3, _ := op3.SignStateCheckpoint(sp2)
	_ = q2.PushSigned(s2w2)
	_ = q2.PushSigned(s2w3)

	if _, err := VerifySnapshotAgainstQuorumStateCheckpoint(snap2, q2, quorum); err != nil {
		t.Fatalf("VerifySnapshotAgainstQuorumStateCheckpoint: %v", err)
	}
	if err := VerifyQuorumStateCheckpointProgression(q1, q2, quorum); err != nil {
		t.Fatalf("VerifyQuorumStateCheckpointProgression(1->2): %v", err)
	}
	if err := VerifyQuorumStateCheckpointProgression(q2, q1, quorum); !errors.Is(err, ErrAuditSeqRollback) {
		t.Fatalf("VerifyQuorumStateCheckpointProgression(2->1) err = %v, want ErrAuditSeqRollback", err)
	}
}

func TestMonotonicProgressionAuthFirstAndAllRollbackModes(t *testing.T) {
	s := testSigner(t, 0x44, "op-b")
	other := testSigner(t, 0x55, "op-other")
	defer s.Close()
	defer other.Close()

	v := s.Verifier()
	anyV, err := NewEd25519CheckpointVerifierAnyID(s.PublicKey())
	if err != nil {
		t.Fatal(err)
	}

	base := baseCheckpointPayload()
	prev, err := s.SignCheckpoint(base)
	if err != nil {
		t.Fatal(err)
	}

	// Idempotent re-check and AnyID verifier succeed.
	if err := anyV.VerifyCheckpoint(prev); err != nil {
		t.Fatalf("AnyID verifier: %v", err)
	}
	if err := VerifyMonotonicProgression(prev, prev, v); err != nil {
		t.Fatalf("idempotent progression: %v", err)
	}

	// SignerID mismatch and malformed hex rejected.
	if err := other.Verifier().VerifyCheckpoint(prev); !errors.Is(err, ErrSignerIDMismatch) {
		t.Fatalf("signer_id mismatch err = %v, want ErrSignerIDMismatch", err)
	}
	badHex := prev
	badHex.SignatureHex = "not-valid-hex"
	if err := v.VerifyCheckpoint(badHex); !errors.Is(err, ErrInvalidSignatureEncoding) {
		t.Fatalf("bad hex err = %v, want ErrInvalidSignatureEncoding", err)
	}

	// Auth FIRST: forged prev or forged cand with bad payload returns signature error, NOT payload error.
	forgedPrev := prev
	forgedPrev.Payload.AuditSeq = -999
	if err := VerifyMonotonicProgression(forgedPrev, prev, v); !errors.Is(err, ErrInvalidPreviousSignature) {
		t.Fatalf("forged prev err = %v, want ErrInvalidPreviousSignature", err)
	}
	forgedCand := prev
	forgedCand.Payload.AuditSeq = -999
	if err := VerifyMonotonicProgression(prev, forgedCand, v); !errors.Is(err, ErrInvalidCandidateSignature) {
		t.Fatalf("forged cand err = %v, want ErrInvalidCandidateSignature", err)
	}

	// Backward wall-clock skew is tolerated when sequences advance monotonically.
	adv := base
	adv.AuditSeq = 15
	adv.AuditHash = strings.Repeat("b", 64)
	adv.LedgerSeq = 50
	adv.BackupSeq = 8
	adv.CreatedAtMs -= 500
	candAdv, _ := s.SignCheckpoint(adv)
	if err := VerifyMonotonicProgression(prev, candAdv, v); err != nil {
		t.Fatalf("advancing with clock skew: %v", err)
	}

	// LedgerSeq rollback.
	ledgerRB := base
	ledgerRB.LedgerSeq = 41
	ledgerRB.BackupSeq = 8
	cLedgerRB, _ := s.SignCheckpoint(ledgerRB)
	if err := VerifyMonotonicProgression(prev, cLedgerRB, v); !errors.Is(err, ErrLedgerSeqRollback) {
		t.Fatalf("ledger_seq rollback err = %v, want ErrLedgerSeqRollback", err)
	}

	// BackupSeq rollback.
	backupRB := base
	backupRB.BackupSeq = 6
	cBackupRB, _ := s.SignCheckpoint(backupRB)
	if err := VerifyMonotonicProgression(prev, cBackupRB, v); !errors.Is(err, ErrBackupSeqRollback) {
		t.Fatalf("backup_seq rollback err = %v, want ErrBackupSeqRollback", err)
	}

	// Negative sequence (even when validly signed!).
	neg := base
	neg.BackupSeq = -1
	cNeg, _ := s.SignCheckpoint(neg)
	if err := VerifyMonotonicProgression(prev, cNeg, v); !errors.Is(err, ErrNegativeSequence) {
		t.Fatalf("negative backup_seq err = %v, want ErrNegativeSequence", err)
	}

	// Invalid audit_hash state (audit_seq > 0 with empty hash, and audit_seq == 0 with non-empty hash).
	emptyHash := base
	emptyHash.AuditHash = ""
	cEmptyHash, _ := s.SignCheckpoint(emptyHash)
	if err := VerifyMonotonicProgression(prev, cEmptyHash, v); !errors.Is(err, ErrInvalidAuditHashState) {
		t.Fatalf("empty hash with audit_seq>0 err = %v, want ErrInvalidAuditHashState", err)
	}

	genBad := CheckpointPayload{NetworkID: "", AuditSeq: 0, AuditHash: "deadbeef", LedgerSeq: 0, BackupSeq: 1}
	cGenBad, _ := s.SignCheckpoint(genBad)
	if err := VerifyMonotonicProgression(cGenBad, cGenBad, v); !errors.Is(err, ErrInvalidAuditHashState) {
		t.Fatalf("non-empty hash with audit_seq==0 err = %v, want ErrInvalidAuditHashState", err)
	}
}

func TestMultiKeyStateCheckpointsAndQuorumProgressionMethods(t *testing.T) {
	op1 := testSigner(t, 0x61, "key-q1")
	op2 := testSigner(t, 0x62, "key-q2")
	op3 := testSigner(t, 0x63, "key-q3")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	if !op1.Verifier().PublicKey().Equal(op1.PublicKey()) {
		t.Fatalf("verifier PublicKey() mismatch")
	}

	// MultiKeyCheckpointVerifier for both CPS-013 checkpoints and state checkpoints.
	ring := NewMultiKeyCheckpointVerifier()
	if err := ring.TryInsert("key-q1", op1.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := ring.TryInsert("key-q2", op2.PublicKey()); err != nil {
		t.Fatal(err)
	}

	snap1 := makeValidSnapshot()
	c1, err := BuildStateCommitment(snap1)
	if err != nil {
		t.Fatal(err)
	}
	sp1, err := NewStateCheckpointPayload(c1, 1, 1700000001000)
	if err != nil {
		t.Fatal(err)
	}
	sp2 := sp1
	sp2.BackupSeq = 2

	sc1, _ := op1.SignStateCheckpoint(sp1)
	sc2, _ := op2.SignStateCheckpoint(sp2)
	scUnknown, _ := op3.SignStateCheckpoint(sp2)

	if err := VerifyStateCheckpointProgression(sc1, sc2, ring); err != nil {
		t.Fatalf("MultiKey state checkpoint rotation progression: %v", err)
	}
	if err := ring.VerifyStateCheckpoint(scUnknown); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("MultiKey unknown state checkpoint signer err = %v, want ErrUnknownSigner", err)
	}
	cpUnknown, _ := op3.SignCheckpoint(baseCheckpointPayload())
	if err := ring.VerifyCheckpoint(cpUnknown); !errors.Is(err, ErrUnknownSigner) {
		t.Fatalf("MultiKey unknown checkpoint signer err = %v, want ErrUnknownSigner", err)
	}

	// Quorum progression methods (CPS-013 + state-bound) and forged quorum rejection.
	quorum, err := NewEd25519QuorumVerifier([]QuorumSigner{
		{SignerID: "key-q1", PublicKey: op1.PublicKey()},
		{SignerID: "key-q2", PublicKey: op2.PublicKey()},
		{SignerID: "key-q3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	p1 := baseCheckpointPayload()
	p2 := p1
	p2.BackupSeq = 8
	q1 := NewQuorumCheckpoint(p1)
	_ = q1.PushSigned(mustSign(t, op1, p1))
	_ = q1.PushSigned(mustSign(t, op2, p1))
	q2 := NewQuorumCheckpoint(p2)
	_ = q2.PushSigned(mustSign(t, op2, p2))
	_ = q2.PushSigned(mustSign(t, op3, p2))

	if err := quorum.VerifyMonotonicProgression(q1, q2); err != nil {
		t.Fatalf("quorum.VerifyMonotonicProgression: %v", err)
	}
	if err := quorum.VerifyMonotonicProgression(q2, q1); !errors.Is(err, ErrBackupSeqRollback) {
		t.Fatalf("quorum backup rollback err = %v, want ErrBackupSeqRollback", err)
	}

	qShort := NewQuorumCheckpoint(p2)
	_ = qShort.PushSigned(mustSign(t, op2, p2))
	if err := quorum.VerifyMonotonicProgression(qShort, q2); !errors.Is(err, ErrInvalidPreviousQuorum) {
		t.Fatalf("invalid previous quorum err = %v, want ErrInvalidPreviousQuorum", err)
	}
	if err := quorum.VerifyMonotonicProgression(q1, qShort); !errors.Is(err, ErrInvalidCandidateQuorum) {
		t.Fatalf("invalid candidate quorum err = %v, want ErrInvalidCandidateQuorum", err)
	}

	qs1 := NewQuorumStateCheckpoint(sp1)
	_ = qs1.PushSigned(sc1)
	sc1b, _ := op2.SignStateCheckpoint(sp1)
	_ = qs1.PushSigned(sc1b)
	qs2 := NewQuorumStateCheckpoint(sp2)
	_ = qs2.PushSigned(sc2)
	sc2b, _ := op3.SignStateCheckpoint(sp2)
	_ = qs2.PushSigned(sc2b)

	if err := quorum.VerifyStateCheckpointProgression(qs1, qs2); err != nil {
		t.Fatalf("quorum.VerifyStateCheckpointProgression: %v", err)
	}
	if err := quorum.VerifyStateCheckpointProgression(qs2, qs1); !errors.Is(err, ErrBackupSeqRollback) {
		t.Fatalf("quorum state backup rollback err = %v, want ErrBackupSeqRollback", err)
	}

	// Duplicate attestation & forged attestation in QuorumStateCheckpoint.
	qsDup := NewQuorumStateCheckpoint(sp1)
	_ = qsDup.PushSigned(sc1)
	_ = qsDup.PushSigned(sc1)
	if _, err := quorum.VerifyStateCheckpoint(qsDup); !errors.Is(err, ErrDuplicateSigner) {
		t.Fatalf("duplicate state quorum signer err = %v, want ErrDuplicateSigner", err)
	}
}

func mustSign(t *testing.T, s *Ed25519CheckpointSigner, p CheckpointPayload) SignedCheckpoint {
	t.Helper()
	sc, err := s.SignCheckpoint(p)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}
