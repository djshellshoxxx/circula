package protocolcheck

import (
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// PR #220 cross-language parity suite pinning every edge case from:
//   - sdk/rust/crates/circula-crypto/tests/ed25519_strict_edge_cases.rs
//   - sdk/rust/crates/circula-crypto/tests/cross_artifact_verify.rs
// plus seeded property verification for CPS-013 §6.5 multi-scope bundles and
// cross-domain signature non-replay.

var pr220Ed25519OrderL = [32]byte{
	0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58,
	0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
}

func pr220BigFromLE(le []byte) *big.Int {
	be := slices.Clone(le)
	slices.Reverse(be)
	return new(big.Int).SetBytes(be)
}

func pr220BigToLE32(v *big.Int) [32]byte {
	var out [32]byte
	be := v.Bytes()
	for i := 0; i < len(be) && i < 32; i++ {
		out[i] = be[len(be)-1-i]
	}
	return out
}

// pr220CraftIdentityRSignature mirrors Rust craft_identity_r_signature in
// ed25519_strict_edge_cases.rs: computes S = (H(rBytes || A || msg) * a) mod L
// so [S]B == identity + [k]A holds algebraically whenever rBytes decompresses
// to the Edwards identity point (including non-canonical y = p + 1 and
// non-canonical negative zero).
func pr220CraftIdentityRSignature(seedBytes [32]byte, rBytes [32]byte, msg []byte) [64]byte {
	signer := statecommit.NewEd25519CheckpointSignerFromSeed(seedBytes)
	defer signer.Close()
	pubBytes := signer.PublicKey().Bytes()

	expanded := sha512.Sum512(seedBytes[:])
	var clampedA [32]byte
	copy(clampedA[:], expanded[:32])
	clampedA[0] &= 248
	clampedA[31] &= 127
	clampedA[31] |= 64

	h := sha512.New()
	_, _ = h.Write(rBytes[:])
	_, _ = h.Write(pubBytes[:])
	_, _ = h.Write(msg)
	kDigest := h.Sum(nil)

	orderL := pr220BigFromLE(pr220Ed25519OrderL[:])
	kVal := new(big.Int).Mod(pr220BigFromLE(kDigest), orderL)
	aVal := new(big.Int).Mod(pr220BigFromLE(clampedA[:]), orderL)
	sVal := new(big.Int).Mod(new(big.Int).Mul(kVal, aVal), orderL)
	sBytes := pr220BigToLE32(sVal)

	var sig [64]byte
	copy(sig[:32], rBytes[:])
	copy(sig[32:], sBytes[:])
	return sig
}

func pr220Decode32(t *testing.T, hexStr string) [32]byte {
	t.Helper()
	raw, err := hex.DecodeString(hexStr)
	if err != nil || len(raw) != 32 {
		t.Fatalf("invalid 32-byte hex %q: %v", hexStr, err)
	}
	var out [32]byte
	copy(out[:], raw)
	return out
}

func pr220SamplePayload() statecommit.CheckpointPayload {
	return statecommit.CheckpointPayload{
		NetworkID:   "net-ed25519-edge",
		AuditSeq:    42,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   17,
		BackupSeq:   3,
		CreatedAtMs: 1765886400000,
	}
}

func pr220BuildAuditChain(scope string, count int, startMs int64, idPrefix, action string) []statecommit.AuditEventRecord {
	out := make([]statecommit.AuditEventRecord, 0, count)
	prev := ""
	for i := 1; i <= count; i++ {
		actorType := "member"
		if scope == "" {
			actorType = "platform_operator"
		}
		ev := statecommit.AuditEventRecord{
			PrevHash:      prev,
			ID:            fmt.Sprintf("%s-%04d", idPrefix, i),
			NetworkID:     scope,
			Seq:           int64(i),
			OccurredAtMs:  startMs + int64(i)*1000,
			ActorType:     actorType,
			ActorID:       fmt.Sprintf("actor-%d", i),
			Action:        action,
			TargetType:    "transaction",
			TargetID:      fmt.Sprintf("target-%d", i),
			RequestID:     fmt.Sprintf("req-%d", i),
			SummaryBefore: "{}",
			SummaryAfter:  fmt.Sprintf(`{"seq":%d}`, i),
			SubjectIDs:    []string{"subj-b", "subj-a"},
		}
		digest := statecommit.ComputeAuditHash(ev)
		ev.Hash = digest
		prev = digest
		out = append(out, ev)
	}
	return out
}

func TestPR220Ed25519StrictEdgeCases(t *testing.T) {
	all8TorsionPoints := []struct {
		label    string
		pointHex string
	}{
		{"order-1 identity (0, 1)", "0100000000000000000000000000000000000000000000000000000000000000"},
		{"order-2 (0, -1)", "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f"},
		{"order-4 (+sqrt(-1), 0)", "0000000000000000000000000000000000000000000000000000000000000000"},
		{"order-4 (-sqrt(-1), 0)", "0000000000000000000000000000000000000000000000000000000000000080"},
		{"order-8 y1 sign=0", "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05"},
		{"order-8 y1 sign=1", "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85"},
		{"order-8 y2 sign=0", "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a"},
		{"order-8 y2 sign=1", "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa"},
	}

	t.Run("all_8_torsion_points_rejected_as_pubkey_and_R", func(t *testing.T) {
		seedBytes := paritySeed(0x42)
		signer, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seedBytes, "witness-1")
		if err != nil {
			t.Fatal(err)
		}
		defer signer.Close()
		verifier := signer.Verifier()
		payload := pr220SamplePayload()
		validSigned, err := signer.SignCheckpoint(payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifier.VerifyCheckpoint(validSigned); err != nil {
			t.Fatalf("valid sig failed: %v", err)
		}

		msg := statecommit.CanonicalCheckpointBytes(payload)
		validSigRaw, _ := hex.DecodeString(validSigned.SignatureHex)
		var validS [32]byte
		copy(validS[:], validSigRaw[32:])

		for _, tc := range all8TorsionPoints {
			pt := pr220Decode32(t, tc.pointHex)
			if _, err := statecommit.ParseEd25519PublicKey(pt[:]); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKey(%s) err = %v, want ErrInvalidPublicKey", tc.label, err)
			}
			if _, err := statecommit.ParseEd25519PublicKeyHex(tc.pointHex); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKeyHex(%s) err = %v, want ErrInvalidPublicKey", tc.label, err)
			}

			crafted := pr220CraftIdentityRSignature(seedBytes, pt, msg)
			var craftedS [32]byte
			copy(craftedS[:], crafted[32:])

			for _, sVariant := range [][32]byte{{}, validS, craftedS} {
				var forgedSig [64]byte
				copy(forgedSig[:32], pt[:])
				copy(forgedSig[32:], sVariant[:])
				forged := statecommit.SignedCheckpoint{
					Payload:      payload,
					SignerID:     "witness-1",
					SignatureHex: hex.EncodeToString(forgedSig[:]),
				}
				if err := verifier.VerifyCheckpoint(forged); !errors.Is(err, statecommit.ErrInvalidSignature) {
					t.Fatalf("VerifyCheckpoint(torsion R %s) err = %v, want ErrInvalidSignature", tc.label, err)
				}
			}
		}
	})

	t.Run("non_canonical_negative_zero_rejected", func(t *testing.T) {
		seedBytes := paritySeed(0x51)
		signer, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seedBytes, "witness-neg0")
		if err != nil {
			t.Fatal(err)
		}
		defer signer.Close()
		verifier := signer.Verifier()
		payload := pr220SamplePayload()
		msg := statecommit.CanonicalCheckpointBytes(payload)

		var negZeroIdentity [32]byte
		negZeroIdentity[0] = 1
		negZeroIdentity[31] = 0x80

		var negZeroOrder2 [32]byte
		for i := range negZeroOrder2 {
			negZeroOrder2[i] = 0xff
		}
		negZeroOrder2[0] = 0xec

		for _, tc := range []struct {
			label string
			pt    [32]byte
		}{
			{"negative zero identity [1, 0, ..., 0x80]", negZeroIdentity},
			{"negative zero order-2 (0, p-1) sign=1", negZeroOrder2},
		} {
			if _, err := statecommit.ParseEd25519PublicKey(tc.pt[:]); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKey(%s) err = %v, want ErrInvalidPublicKey", tc.label, err)
			}
			if _, err := statecommit.ParseEd25519PublicKeyHex(hex.EncodeToString(tc.pt[:])); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKeyHex(%s) err = %v, want ErrInvalidPublicKey", tc.label, err)
			}
			crafted := pr220CraftIdentityRSignature(seedBytes, tc.pt, msg)
			forged := statecommit.SignedCheckpoint{
				Payload:      payload,
				SignerID:     "witness-neg0",
				SignatureHex: hex.EncodeToString(crafted[:]),
			}
			if err := verifier.VerifyCheckpoint(forged); !errors.Is(err, statecommit.ErrInvalidSignature) {
				t.Fatalf("VerifyCheckpoint(%s) err = %v, want ErrInvalidSignature", tc.label, err)
			}
		}
	})

	t.Run("non_canonical_y_ge_p_and_malleable_S_ge_L_rejected", func(t *testing.T) {
		seedBytes := paritySeed(0x63)
		signer, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seedBytes, "witness-yp")
		if err != nil {
			t.Fatal(err)
		}
		defer signer.Close()
		verifier := signer.Verifier()
		payload := pr220SamplePayload()
		msg := statecommit.CanonicalCheckpointBytes(payload)

		makeNonCanon := func(low, top byte) [32]byte {
			var out [32]byte
			for i := 1; i <= 30; i++ {
				out[i] = 0xff
			}
			out[0] = low
			out[31] = top
			return out
		}

		// Canonical y = 3 is a valid non-weak curve point; y = 3 + p (0xf0...) MUST fail.
		var canonY3 [32]byte
		canonY3[0] = 3
		if _, err := statecommit.ParseEd25519PublicKey(canonY3[:]); err != nil {
			t.Fatalf("canonical y=3 failed: %v", err)
		}

		nonCanonCases := []struct {
			label string
			pt    [32]byte
		}{
			{"y = p, sign = 0", makeNonCanon(0xed, 0x7f)},
			{"y = p, sign = 1", makeNonCanon(0xed, 0xff)},
			{"y = p + 1 (non-canonical identity), sign = 0", makeNonCanon(0xee, 0x7f)},
			{"y = p + 1, sign = 1", makeNonCanon(0xee, 0xff)},
			{"non-weak y=3 + p, sign = 0", makeNonCanon(0xf0, 0x7f)},
			{"non-weak y=3 + p, sign = 1", makeNonCanon(0xf0, 0xff)},
		}

		for _, tc := range nonCanonCases {
			if _, err := statecommit.ParseEd25519PublicKey(tc.pt[:]); !errors.Is(err, statecommit.ErrInvalidPublicKey) {
				t.Fatalf("ParseEd25519PublicKey(%s) err = %v, want ErrInvalidPublicKey", tc.label, err)
			}
			crafted := pr220CraftIdentityRSignature(seedBytes, tc.pt, msg)
			forged := statecommit.SignedCheckpoint{
				Payload:      payload,
				SignerID:     "witness-yp",
				SignatureHex: hex.EncodeToString(crafted[:]),
			}
			if err := verifier.VerifyCheckpoint(forged); !errors.Is(err, statecommit.ErrInvalidSignature) {
				t.Fatalf("VerifyCheckpoint(non-canonical R %s) err = %v, want ErrInvalidSignature", tc.label, err)
			}
		}

		// Malleable S = L and S = valid_S + L MUST be rejected.
		validSigned, err := signer.SignCheckpoint(payload)
		if err != nil {
			t.Fatal(err)
		}
		rawSig, _ := hex.DecodeString(validSigned.SignatureHex)

		sEqL := slices.Clone(rawSig)
		copy(sEqL[32:], pr220Ed25519OrderL[:])
		cpSEqL := statecommit.SignedCheckpoint{
			Payload:      payload,
			SignerID:     "witness-yp",
			SignatureHex: hex.EncodeToString(sEqL),
		}
		if err := verifier.VerifyCheckpoint(cpSEqL); !errors.Is(err, statecommit.ErrInvalidSignature) {
			t.Fatalf("S == L err = %v, want ErrInvalidSignature", err)
		}

		sPlusL := slices.Clone(rawSig)
		var carry uint16
		for i := 0; i < 32; i++ {
			sum := uint16(sPlusL[32+i]) + uint16(pr220Ed25519OrderL[i]) + carry
			sPlusL[32+i] = byte(sum & 0xff)
			carry = sum >> 8
		}
		if carry != 0 {
			t.Fatalf("expected S + L to fit in 256 bits")
		}
		cpSPlusL := statecommit.SignedCheckpoint{
			Payload:      payload,
			SignerID:     "witness-yp",
			SignatureHex: hex.EncodeToString(sPlusL),
		}
		if err := verifier.VerifyCheckpoint(cpSPlusL); !errors.Is(err, statecommit.ErrInvalidSignature) {
			t.Fatalf("S + L err = %v, want ErrInvalidSignature", err)
		}
	})

	t.Run("empty_signer_ids_in_trusted_map_and_attestations_rejected", func(t *testing.T) {
		op1, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x41), "op-1")
		if err != nil {
			t.Fatal(err)
		}
		defer op1.Close()

		payload := statecommit.CheckpointPayload{
			NetworkID:   "net-1",
			AuditSeq:    0,
			AuditHash:   "",
			LedgerSeq:   0,
			BackupSeq:   1,
			CreatedAtMs: 1700000000000,
		}
		sig, err := op1.SignCheckpoint(payload)
		if err != nil {
			t.Fatal(err)
		}

		// Empty key inside trusted map MUST return ErrEmptySignerID even if threshold == 1 and op-1 is valid.
		anyV, err := statecommit.NewEd25519CheckpointVerifierAnyID(op1.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		badMap := map[string]statecommit.CheckpointVerifier{
			"":     anyV,
			"op-1": op1.Verifier(),
		}
		q := statecommit.NewQuorumCheckpoint(payload)
		_ = q.PushSigned(sig)
		if _, err := statecommit.VerifyQuorumCheckpointWithMap(q, badMap, 1); !errors.Is(err, statecommit.ErrEmptySignerID) {
			t.Fatalf("empty trusted map key err = %v, want ErrEmptySignerID", err)
		}

		// Empty signer_id in attestation MUST return ErrEmptySignerID (not ErrUnknownSigner).
		goodMap := map[string]statecommit.CheckpointVerifier{
			"op-1": op1.Verifier(),
		}
		qEmpty := statecommit.NewQuorumCheckpoint(payload)
		qEmpty.Attestations = append(qEmpty.Attestations, statecommit.CheckpointAttestation{
			SignerID:     "",
			SignatureHex: sig.SignatureHex,
		})
		if _, err := statecommit.VerifyQuorumCheckpointWithMap(qEmpty, goodMap, 1); !errors.Is(err, statecommit.ErrEmptySignerID) {
			t.Fatalf("empty attestation signer_id err = %v, want ErrEmptySignerID", err)
		}

		// Empty signer_id in Ed25519QuorumVerifier constructor & quorum cross-check / bundle.
		if _, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
			{SignerID: "", PublicKey: op1.PublicKey()},
		}, 1); !errors.Is(err, statecommit.ErrEmptySignerID) {
			t.Fatalf("NewEd25519QuorumVerifier empty signer err = %v, want ErrEmptySignerID", err)
		}
		quorum, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
			{SignerID: "op-1", PublicKey: op1.PublicKey()},
		}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := statecommit.VerifyQuorumCheckpointAgainstAuditChain(&qEmpty, quorum, nil, nil, 0, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrEmptySignerID) {
			t.Fatalf("VerifyQuorumCheckpointAgainstAuditChain empty signer_id err = %v, want ErrEmptySignerID", err)
		}
	})
}

func TestPR220AuditHashAndSA13OptionsParity(t *testing.T) {
	// Cross-package byte-for-byte parity between statecommit.ComputeAuditHash,
	// integrity.AuditHash (over domain.AuditEvent), and Rust circula-crypto.
	ev := statecommit.AuditEventRecord{
		PrevHash:      "",
		ID:            "01950000-0000-7000-8000-000000000001",
		NetworkID:     "01950000-0000-7000-8000-000000000010",
		Seq:           1,
		OccurredAtMs:  1765843200000,
		ActorType:     "member",
		ActorID:       "01950000-0000-7000-8000-000000000101",
		Action:        "transaction.completed",
		TargetType:    "transaction",
		TargetID:      "01950000-0000-7000-8000-000000000201",
		RequestID:     "req-00000001",
		IdemRef:       "c684dd39a241cdbb",
		SummaryBefore: `{"status":"proposed"}`,
		SummaryAfter:  `{"amount":1000,"ledger_seq":1,"status":"completed"}`,
		Reason:        "",
		SubjectIDs:    []string{"01950000-0000-7000-8000-000000000102", "01950000-0000-7000-8000-000000000101"},
	}
	domEv := &domain.AuditEvent{
		ID:            ev.ID,
		NetworkID:     ev.NetworkID,
		Seq:           ev.Seq,
		OccurredAt:    time.UnixMilli(ev.OccurredAtMs).UTC(),
		ActorType:     domain.ActorType(ev.ActorType),
		ActorID:       ev.ActorID,
		Action:        ev.Action,
		TargetType:    ev.TargetType,
		TargetID:      ev.TargetID,
		RequestID:     ev.RequestID,
		IdemRef:       ev.IdemRef,
		SummaryBefore: ev.SummaryBefore,
		SummaryAfter:  ev.SummaryAfter,
		Reason:        ev.Reason,
		SubjectIDs:    slices.Clone(ev.SubjectIDs),
		PrevHash:      ev.PrevHash,
	}
	gotStateCommit := statecommit.ComputeAuditHash(ev)
	gotIntegrity := integrity.AuditHash(domEv)
	const wantCPS013 = "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c"
	if gotStateCommit != wantCPS013 || gotIntegrity != wantCPS013 {
		t.Fatalf("AuditHash parity mismatch: statecommit=%s integrity=%s want=%s", gotStateCommit, gotIntegrity, wantCPS013)
	}

	// Mirrors Rust sa13_integration_default_vs_legacy_mode verbatim.
	chain := pr220BuildAuditChain("net-1", 3, 1700000000000, "ev", "tx.completed")
	tail := chain[len(chain)-1]

	repDefault, err := statecommit.VerifyAuditChain(chain, nil, statecommit.AuditVerifyOptions{})
	if !errors.Is(err, statecommit.ErrAuditChainInvalid) || len(repDefault.Findings) != 1 ||
		repDefault.Findings[0].Kind != statecommit.AuditFindingMissingAuditHead ||
		repDefault.Findings[0].ChainEndSeq != 3 {
		t.Fatalf("default without head: rep=%+v err=%v", repDefault, err)
	}

	legacy := statecommit.AuditVerifyOptions{LegacyAuditWithoutHead: true}
	repLegacy, err := statecommit.VerifyAuditChain(chain, nil, legacy)
	if err != nil || !repLegacy.IsValid() || repLegacy.EventsChecked != 3 || repLegacy.LastSeq != 3 || repLegacy.LastHash != tail.Hash {
		t.Fatalf("legacy valid without head: rep=%+v err=%v", repLegacy, err)
	}

	repLegacyBadHead, err := statecommit.VerifyAuditChain(chain, &statecommit.AuditAnchorPoint{Seq: 1, Hash: "wrong-hash"}, legacy)
	if err != nil || !repLegacyBadHead.IsValid() {
		t.Fatalf("legacy with mismatched head: rep=%+v err=%v", repLegacyBadHead, err)
	}

	// Legacy mode still catches content tamper WITHOUT adding MissingAuditHead.
	tampered := slices.Clone(chain)
	tampered[1].SummaryAfter = `{"seq":999}`
	repTampered, err := statecommit.VerifyAuditChain(tampered, nil, legacy)
	if !errors.Is(err, statecommit.ErrAuditChainInvalid) || len(repTampered.Findings) != 1 ||
		repTampered.Findings[0].Kind != statecommit.AuditFindingContentHashMismatch ||
		repTampered.Findings[0].Seq != 2 {
		t.Fatalf("legacy tampered: rep=%+v err=%v", repTampered, err)
	}

	repEmpty, err := statecommit.VerifyAuditChain(nil, nil, legacy)
	if err != nil || !repEmpty.IsValid() || repEmpty.EventsChecked != 0 || repEmpty.LastSeq != 0 || repEmpty.LastHash != "" {
		t.Fatalf("legacy empty: rep=%+v err=%v", repEmpty, err)
	}
}

func TestPR220CheckpointAndQuorumAgainstAuditChainParity(t *testing.T) {
	// Mirrors Rust cross_artifact_verify.rs checkpoint_and_quorum_cross_check_positive_and_all_error_paths.
	chain := pr220BuildAuditChain("net-alpha", 5, 1700000000000, "ev", "tx.completed")
	head := &statecommit.AuditAnchorPoint{Seq: 5, Hash: chain[4].Hash}

	op1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x11), "witness-1")
	op2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x22), "witness-2")
	op3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x33), "witness-3")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	quorum, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: "witness-1", PublicKey: op1.PublicKey()},
		{SignerID: "witness-2", PublicKey: op2.PublicKey()},
		{SignerID: "witness-3", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	payload := statecommit.CheckpointPayload{
		NetworkID:   "net-alpha",
		AuditSeq:    3,
		AuditHash:   chain[2].Hash,
		LedgerSeq:   20,
		BackupSeq:   4,
		CreatedAtMs: 1700000003000,
	}
	signed1, _ := op1.SignCheckpoint(payload)
	signed2, _ := op2.SignCheckpoint(payload)
	qValid := statecommit.NewQuorumCheckpoint(payload)
	_ = qValid.PushSigned(signed1)
	_ = qValid.PushSigned(signed2)

	// Valid post-checkpoint growth (audit 3 -> 5, ledger 20 -> 25).
	rep, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), chain, head, 25, statecommit.AuditVerifyOptions{})
	if err != nil || !rep.IsValid() || rep.EventsChecked != 5 {
		t.Fatalf("single valid growth: rep=%+v err=%v", rep, err)
	}
	qv, qrep, err := statecommit.VerifyQuorumCheckpointAgainstAuditChain(&qValid, quorum, chain, head, 25, statecommit.AuditVerifyOptions{})
	if err != nil || !slices.Equal(qv.VerifiedSigners, []string{"witness-1", "witness-2"}) || qrep.LastSeq != 5 {
		t.Fatalf("quorum valid growth: qv=%+v qrep=%+v err=%v", qv, qrep, err)
	}

	// Exact match (audit 5 == 5, ledger 20 == 20).
	exactP := payload
	exactP.AuditSeq = 5
	exactP.AuditHash = chain[4].Hash
	exactS, _ := op1.SignCheckpoint(exactP)
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&exactS, op1.Verifier(), chain, head, 20, statecommit.AuditVerifyOptions{}); err != nil {
		t.Fatalf("exact match failed: %v", err)
	}

	// Genesis (audit_seq == 0) on empty chain AND grown chain, plus ledger rollback fail-closed when audit_seq == 0.
	genesisP := statecommit.CheckpointPayload{
		NetworkID:   "net-alpha",
		AuditSeq:    0,
		AuditHash:   "",
		LedgerSeq:   0,
		BackupSeq:   1,
		CreatedAtMs: 1700000000000,
	}
	genesisS, _ := op1.SignCheckpoint(genesisP)
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&genesisS, op1.Verifier(), nil, nil, 0, statecommit.AuditVerifyOptions{}); err != nil {
		t.Fatalf("genesis empty chain failed: %v", err)
	}
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&genesisS, op1.Verifier(), chain, head, 25, statecommit.AuditVerifyOptions{}); err != nil {
		t.Fatalf("genesis grown chain failed: %v", err)
	}
	genesisLedgerP := genesisP
	genesisLedgerP.LedgerSeq = 3
	genesisLedgerS, _ := op1.SignCheckpoint(genesisLedgerP)
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&genesisLedgerS, op1.Verifier(), nil, nil, 2, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrLedgerSeqBehind) {
		t.Fatalf("audit_seq==0 ledger regression err = %v, want ErrLedgerSeqBehind", err)
	}

	// 1. Auth-first: forged single sig rejected BEFORE invalid payload / broken chain / negative live_ledger_seq.
	forged := signed1
	forged.Payload.AuditSeq = -99
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&forged, op1.Verifier(), nil, nil, -5, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrInvalidSignature) {
		t.Fatalf("forged single sig err = %v, want ErrInvalidSignature", err)
	}

	// 2. Auth-first: forged quorum sig and short quorum rejected BEFORE broken chain / negative live_ledger_seq.
	forgedQ := qValid
	forgedQ.Attestations = slices.Clone(qValid.Attestations)
	forgedQ.Attestations[1].SignatureHex = strings.Repeat("00", 64)
	if _, _, err := statecommit.VerifyQuorumCheckpointAgainstAuditChain(&forgedQ, quorum, nil, nil, -5, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrInvalidSignature) {
		t.Fatalf("forged quorum err = %v, want ErrInvalidSignature", err)
	}
	shortQ := statecommit.NewQuorumCheckpoint(payload)
	_ = shortQ.PushSigned(signed1)
	if _, _, err := statecommit.VerifyQuorumCheckpointAgainstAuditChain(&shortQ, quorum, nil, nil, -5, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrInsufficientQuorum) {
		t.Fatalf("short quorum err = %v, want ErrInsufficientQuorum", err)
	}

	// 3. Invalid payload invariants -> ErrInvalidAuditHashState.
	badP := payload
	badP.AuditHash = ""
	badS, _ := op1.SignCheckpoint(badP)
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&badS, op1.Verifier(), chain, head, 25, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrInvalidAuditHashState) {
		t.Fatalf("invalid payload err = %v, want ErrInvalidAuditHashState", err)
	}

	// 4. Negative live_ledger_seq -> ErrNegativeLiveLedgerSeq.
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), chain, head, -1, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrNegativeLiveLedgerSeq) {
		t.Fatalf("negative live_ledger_seq err = %v, want ErrNegativeLiveLedgerSeq", err)
	}

	// 5. Ledger rollback -> ErrLedgerSeqBehind.
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), chain, head, 19, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrLedgerSeqBehind) {
		t.Fatalf("ledger rollback err = %v, want ErrLedgerSeqBehind", err)
	}

	// 6. Truncated audit chain -> ErrAuditSeqMissing.
	shortHead := &statecommit.AuditAnchorPoint{Seq: 2, Hash: chain[1].Hash}
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), chain[:2], shortHead, 25, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrAuditSeqMissing) {
		t.Fatalf("truncated audit chain err = %v, want ErrAuditSeqMissing", err)
	}

	// 7. Rewritten audit history -> ErrAuditHashMismatch.
	rewritten := pr220BuildAuditChain("net-alpha", 5, 1700000000000, "ev", "tx.rewritten")
	rewrittenHead := &statecommit.AuditAnchorPoint{Seq: 5, Hash: rewritten[4].Hash}
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), rewritten, rewrittenHead, 25, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrAuditHashMismatch) {
		t.Fatalf("rewritten history err = %v, want ErrAuditHashMismatch", err)
	}

	// 8. Scope mismatch -> ErrAuditScopeMismatch.
	otherNet := pr220BuildAuditChain("net-beta", 5, 1700000000000, "ev", "tx.completed")
	otherHead := &statecommit.AuditAnchorPoint{Seq: 5, Hash: otherNet[4].Hash}
	if _, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), otherNet, otherHead, 25, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrAuditScopeMismatch) {
		t.Fatalf("scope mismatch err = %v, want ErrAuditScopeMismatch", err)
	}

	// 9. Missing audit_heads (fail-closed) -> ErrAuditChainInvalid with MissingAuditHead.
	repNoHead, err := statecommit.VerifyCheckpointAgainstAuditChain(&signed1, op1.Verifier(), chain, nil, 25, statecommit.AuditVerifyOptions{})
	if !errors.Is(err, statecommit.ErrAuditChainInvalid) || len(repNoHead.Findings) != 1 ||
		repNoHead.Findings[0].Kind != statecommit.AuditFindingMissingAuditHead {
		t.Fatalf("missing audit head: rep=%+v err=%v", repNoHead, err)
	}

	// 10. D3 parity: ValidatePayloadInvariants allows platform ledger_seq != 0 and
	// non-64-hex audit_hash, while cross-check against live chain fails with ErrAuditHashMismatch.
	d3Payload := statecommit.CheckpointPayload{
		NetworkID:   "",
		AuditSeq:    1,
		AuditHash:   "non-64-hex-marker",
		LedgerSeq:   5,
		BackupSeq:   1,
		CreatedAtMs: 1700000000000,
	}
	if err := statecommit.ValidatePayloadInvariants(d3Payload); err != nil {
		t.Fatalf("D3 ValidatePayloadInvariants err = %v, want nil", err)
	}
	platChain := pr220BuildAuditChain("", 1, 1700000000000, "p", "person.registered")
	platHead := &statecommit.AuditAnchorPoint{Seq: 1, Hash: platChain[0].Hash}
	if _, err := statecommit.VerifyPayloadAgainstAuditChain(d3Payload, platChain, platHead, 5, statecommit.AuditVerifyOptions{}); !errors.Is(err, statecommit.ErrAuditHashMismatch) {
		t.Fatalf("D3 cross-check err = %v, want ErrAuditHashMismatch", err)
	}
}

func TestPR220MultiScopeBundleTamperAndCrossDomainNonReplayProperty(t *testing.T) {
	const seed uint64 = 0x20261230_00220001
	t.Logf("seed=%d", seed)
	rng := rand.New(rand.NewPCG(seed, seed^0xa5a5a5a5))

	op1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x61), "witness-alpha")
	op2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x62), "witness-beta")
	op3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x63), "witness-gamma")
	defer op1.Close()
	defer op2.Close()
	defer op3.Close()

	quorum, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: "witness-alpha", PublicKey: op1.PublicKey()},
		{SignerID: "witness-beta", PublicKey: op2.PublicKey()},
		{SignerID: "witness-gamma", PublicKey: op3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	hexAlphabet := "0123456789abcdef"
	randHex := func(n int) string {
		buf := make([]byte, n)
		for i := range buf {
			buf[i] = hexAlphabet[rng.IntN(16)]
		}
		return string(buf)
	}
	flipOneHexNibble := func(s string, pos int) string {
		b := []byte(s)
		if b[pos] == '0' {
			b[pos] = '1'
		} else {
			b[pos] = '0'
		}
		return string(b)
	}

	// Build a valid genesis StateCommitment for cross-domain state checkpoint tests.
	genSnap := statecommit.LedgerSnapshotInput{
		Context: statecommit.DomainContext{
			ProtocolVersion: statecommit.ProtocolVersionV1,
			InstanceID:      "inst-pr220.example.test",
			NetworkID:       "01950000-0000-7000-8000-000000000010",
		},
		LedgerSeq: 0,
	}
	genCommit, err := statecommit.BuildStateCommitment(genSnap)
	if err != nil {
		t.Fatal(err)
	}

	dbID := randHex(16)
	var prevSigned *statecommit.SignedCheckpointBundle
	var prevQuorum *statecommit.QuorumCheckpointBundle

	// Run 20 deterministic randomized rounds verifying:
	// 1) valid single & 2-of-3 quorum bundle signing and progression;
	// 2) every single-field tamper invalidates both single & quorum verification;
	// 3) cross-domain signatures (checkpoint.v1 vs checkpoint.bundle.v1 vs state.checkpoint.v1) NEVER replay;
	// 4) tenant deletion & selective rollback always fail progression.
	prevPlatAudit := int64(0)
	prevNet1Audit := int64(0)
	prevNet1Ledger := int64(0)
	prevBackup := int64(0)
	prevBundleHash := ""

	for round := int64(0); round < 20; round++ {
		if round > 0 {
			prevPlatAudit += int64(1 + rng.IntN(3))
			prevNet1Audit += int64(1 + rng.IntN(5))
			prevNet1Ledger += int64(1 + rng.IntN(4))
			prevBackup += int64(1 + rng.IntN(2))
		}

		curDBID := dbID
		if round == 0 {
			curDBID = ""
		}

		scopes := make([]statecommit.BundleScopeCommitment, 0, 3)
		platHash := ""
		if prevPlatAudit > 0 {
			platHash = randHex(64)
		}
		scopes = append(scopes, statecommit.BundleScopeCommitment{
			ScopeID:   "",
			AuditSeq:  prevPlatAudit,
			AuditHash: platHash,
			LedgerSeq: 0,
		})

		net1Hash := ""
		if prevNet1Audit > 0 {
			net1Hash = randHex(64)
		}
		net1State := ""
		if round > 0 && rng.IntN(2) == 1 {
			net1State = randHex(64)
		}
		scopes = append(scopes, statecommit.BundleScopeCommitment{
			ScopeID:             "01950000-0000-7000-8000-000000000010",
			AuditSeq:            prevNet1Audit,
			AuditHash:           net1Hash,
			LedgerSeq:           prevNet1Ledger,
			StateCommitmentHash: net1State,
		})

		if round >= 5 {
			scopes = append(scopes, statecommit.BundleScopeCommitment{
				ScopeID:   "01950000-0000-7000-8000-000000000020",
				AuditSeq:  round - 4,
				AuditHash: randHex(64),
				LedgerSeq: round - 4,
			})
		}

		payload := statecommit.CheckpointBundlePayload{
			ProtocolVersion: statecommit.ProtocolVersionV1,
			DBID:            curDBID,
			CheckpointSeq:   round + 1,
			PrevBundleHash:  prevBundleHash,
			BackupSeq:       prevBackup,
			CreatedAtMs:     1765886400000 + round*60_000 + int64(rng.IntN(500)),
			Scopes:          scopes,
		}

		sb1, err := op1.SignBundle(payload)
		if err != nil {
			t.Fatalf("round %d SignBundle(op1): %v", round, err)
		}
		sb2, err := op2.SignBundle(payload)
		if err != nil {
			t.Fatalf("round %d SignBundle(op2): %v", round, err)
		}
		if err := op1.Verifier().VerifyBundle(sb1); err != nil {
			t.Fatalf("round %d VerifyBundle: %v", round, err)
		}

		qb := statecommit.NewQuorumCheckpointBundle(payload)
		if err := qb.PushSigned(sb1); err != nil {
			t.Fatal(err)
		}
		if err := qb.PushSigned(sb2); err != nil {
			t.Fatal(err)
		}
		if _, err := quorum.VerifyQuorumBundle(&qb); err != nil {
			t.Fatalf("round %d VerifyQuorumBundle: %v", round, err)
		}

		// Progression check against prior round.
		if prevSigned != nil {
			if err := statecommit.VerifyBundleProgression(prevSigned, sb1, op1.Verifier()); err != nil {
				t.Fatalf("round %d VerifyBundleProgression: %v", round, err)
			}
			if err := statecommit.VerifyQuorumBundleProgression(prevQuorum, &qb, quorum); err != nil {
				t.Fatalf("round %d VerifyQuorumBundleProgression: %v", round, err)
			}

			// Tenant deletion MUST fail progression!
			delPayload := payload
			delPayload.Scopes = slices.Clone(payload.Scopes[:1]) // drop net-10
			sbDel, err := op1.SignBundle(delPayload)
			if err != nil {
				t.Fatalf("round %d SignBundle(deleted): %v", round, err)
			}
			if err := statecommit.VerifyBundleProgression(prevSigned, sbDel, op1.Verifier()); !errors.Is(err, statecommit.ErrBundleScopeDeleted) {
				t.Fatalf("round %d deleted tenant err = %v, want ErrBundleScopeDeleted", round, err)
			}
		}

		// Randomized field tampering MUST always fail signature verification!
		cloneSB := func(src *statecommit.SignedCheckpointBundle) *statecommit.SignedCheckpointBundle {
			cp := *src
			cp.Payload.Scopes = slices.Clone(src.Payload.Scopes)
			return &cp
		}
		mutations := []struct {
			name string
			fn   func(*statecommit.SignedCheckpointBundle)
		}{
			{"protocol_version", func(b *statecommit.SignedCheckpointBundle) { b.Payload.ProtocolVersion = "1.0.1" }},
			{"db_id", func(b *statecommit.SignedCheckpointBundle) { b.Payload.DBID = randHex(16) }},
			{"checkpoint_seq", func(b *statecommit.SignedCheckpointBundle) { b.Payload.CheckpointSeq++ }},
			{"backup_seq", func(b *statecommit.SignedCheckpointBundle) { b.Payload.BackupSeq++ }},
			{"created_at_ms", func(b *statecommit.SignedCheckpointBundle) { b.Payload.CreatedAtMs++ }},
			{"scope_audit_seq", func(b *statecommit.SignedCheckpointBundle) { b.Payload.Scopes[1].AuditSeq++ }},
			{"scope_ledger_seq", func(b *statecommit.SignedCheckpointBundle) { b.Payload.Scopes[1].LedgerSeq++ }},
			{"scope_state_hash", func(b *statecommit.SignedCheckpointBundle) { b.Payload.Scopes[1].StateCommitmentHash = randHex(64) }},
			{"drop_scope", func(b *statecommit.SignedCheckpointBundle) { b.Payload.Scopes = b.Payload.Scopes[:1] }},
			{"sig_nibble_flip", func(b *statecommit.SignedCheckpointBundle) {
				b.SignatureHex = flipOneHexNibble(b.SignatureHex, rng.IntN(128))
			}},
		}
		for _, m := range mutations {
			mut := cloneSB(sb1)
			m.fn(mut)
			if err := op1.Verifier().VerifyBundle(mut); !errors.Is(err, statecommit.ErrInvalidSignature) {
				t.Fatalf("round %d mutation %s err = %v, want ErrInvalidSignature", round, m.name, err)
			}
		}

		// Cross-domain signature non-replay across checkpoint.v1, checkpoint.bundle.v1, state.checkpoint.v1.
		cpV1, err := op1.SignCheckpoint(statecommit.CheckpointPayload{
			NetworkID:   "01950000-0000-7000-8000-000000000010",
			AuditSeq:    prevNet1Audit,
			AuditHash:   net1Hash,
			LedgerSeq:   prevNet1Ledger,
			BackupSeq:   prevBackup,
			CreatedAtMs: payload.CreatedAtMs,
		})
		if err != nil {
			t.Fatal(err)
		}
		stPayload, err := statecommit.NewStateCheckpointPayload(genCommit, prevBackup, payload.CreatedAtMs)
		if err != nil {
			t.Fatal(err)
		}
		stV1, err := op1.SignStateCheckpoint(stPayload)
		if err != nil {
			t.Fatal(err)
		}

		// Replay checkpoint.v1 -> bundle.v1 and state.v1 -> bundle.v1.
		for _, foreignSig := range []string{cpV1.SignatureHex, stV1.SignatureHex} {
			replayed := cloneSB(sb1)
			replayed.SignatureHex = foreignSig
			if err := op1.Verifier().VerifyBundle(replayed); !errors.Is(err, statecommit.ErrInvalidSignature) {
				t.Fatalf("round %d cross-domain replay into bundle err = %v, want ErrInvalidSignature", round, err)
			}
		}
		// Replay bundle.v1 -> checkpoint.v1 and bundle.v1 -> state.v1.
		replayedCP := cpV1
		replayedCP.SignatureHex = sb1.SignatureHex
		if err := op1.Verifier().VerifyCheckpoint(replayedCP); !errors.Is(err, statecommit.ErrInvalidSignature) {
			t.Fatalf("round %d bundle sig replayed into checkpoint.v1 err = %v, want ErrInvalidSignature", round, err)
		}
		replayedState := stV1
		replayedState.SignatureHex = sb1.SignatureHex
		if err := op1.Verifier().VerifyStateCheckpoint(replayedState); !errors.Is(err, statecommit.ErrInvalidSignature) {
			t.Fatalf("round %d bundle sig replayed into state.checkpoint.v1 err = %v, want ErrInvalidSignature", round, err)
		}

		prevSigned = sb1
		qbCopy := qb
		prevQuorum = &qbCopy
		prevBundleHash = statecommit.ComputeBundleHash(payload)
	}
}
