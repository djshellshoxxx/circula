package protocolcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func protocolDir(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "docs", "protocols")
}

func compileProtocolSchema(t *testing.T, relPath string, fragment string) *jsonschema.Schema {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		translated := strings.ReplaceAll(s, `$(?![\s\S])`, `\z`)
		return regexp.Compile(translated)
	})
	absPath, err := filepath.Abs(filepath.Join(protocolDir(t), relPath))
	if err != nil {
		t.Fatalf("abs path for %s: %v", relPath, err)
	}
	target := absPath
	if fragment != "" {
		target += "#" + fragment
	}
	sch, err := c.Compile(target)
	if err != nil {
		t.Fatalf("compile schema %s: %v", target, err)
	}
	return sch
}

func assertJSONValidates(t *testing.T, sch *jsonschema.Schema, label string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%s: marshal json: %v", label, err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: unmarshal json for schema validation: %v", label, err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("%s: schema validation failed: %v\npayload:\n%s", label, err, string(raw))
	}
}

type statecommitCheckpointVectorsDoc struct {
	SchemaVersion   string `json:"schema_version"`
	DomainPrefix    string `json:"domain_prefix"`
	DomainPrefixHex string `json:"domain_prefix_hex"`
	Signers         []struct {
		SignerID     string `json:"signer_id"`
		Trusted      bool   `json:"trusted"`
		SeedHex      string `json:"seed_hex"`
		PublicKeyHex string `json:"public_key_hex"`
	} `json:"signers"`
	PreimageVectors []struct {
		ID                   string                        `json:"id"`
		Payload              statecommit.CheckpointPayload `json:"payload"`
		CanonicalPreimageHex string                        `json:"canonical_preimage_hex"`
	} `json:"preimage_vectors"`
	PublicKeyVectors []struct {
		ID            string  `json:"id"`
		PublicKeyHex  string  `json:"public_key_hex"`
		ExpectedValid bool    `json:"expected_valid"`
		ExpectedError *string `json:"expected_error"`
	} `json:"public_key_vectors"`
	SingleSignerVectors []struct {
		ID             string                       `json:"id"`
		TrustedSigners []string                     `json:"trusted_signers"`
		Checkpoint     statecommit.SignedCheckpoint `json:"checkpoint"`
		ExpectedValid  bool                         `json:"expected_valid"`
		ExpectedError  *string                      `json:"expected_error"`
	} `json:"single_signer_vectors"`
	QuorumVectors []struct {
		ID                      string                       `json:"id"`
		TrustedSigners          []string                     `json:"trusted_signers"`
		Threshold               int                          `json:"threshold"`
		Checkpoint              statecommit.QuorumCheckpoint `json:"checkpoint"`
		ExpectedValid           bool                         `json:"expected_valid"`
		ExpectedVerifiedSigners []string                     `json:"expected_verified_signers"`
		ExpectedError           *string                      `json:"expected_error"`
	} `json:"quorum_vectors"`
	ProgressionVectors []struct {
		ID             string                       `json:"id"`
		TrustedSigners []string                     `json:"trusted_signers"`
		Previous       statecommit.SignedCheckpoint `json:"previous"`
		Candidate      statecommit.SignedCheckpoint `json:"candidate"`
		ExpectedValid  bool                         `json:"expected_valid"`
		ExpectedError  *string                      `json:"expected_error"`
	} `json:"progression_vectors"`
}

func assertCheckpointVectorError(t *testing.T, id string, got error, wantName string) {
	t.Helper()
	wantMap := map[string]error{
		"InvalidPublicKey":          statecommit.ErrInvalidPublicKey,
		"InvalidSignature":          statecommit.ErrInvalidSignature,
		"InvalidSignatureEncoding":  statecommit.ErrInvalidSignatureEncoding,
		"UnknownSigner":             statecommit.ErrUnknownSigner,
		"SignerIdMismatch":          statecommit.ErrSignerIDMismatch,
		"DuplicateSigner":           statecommit.ErrDuplicateSigner,
		"InsufficientQuorum":        statecommit.ErrInsufficientQuorum,
		"InvalidPreviousSignature":  statecommit.ErrInvalidPreviousSignature,
		"InvalidCandidateSignature": statecommit.ErrInvalidCandidateSignature,
		"NegativeSequence":          statecommit.ErrNegativeSequence,
		"InvalidAuditHashState":     statecommit.ErrInvalidAuditHashState,
		"NetworkIdMismatch":         statecommit.ErrNetworkIDMismatch,
		"AuditSeqRollback":          statecommit.ErrAuditSeqRollback,
		"LedgerSeqRollback":         statecommit.ErrLedgerSeqRollback,
		"BackupSeqRollback":         statecommit.ErrBackupSeqRollback,
		"AuditHashEquivocation":     statecommit.ErrAuditHashEquivocation,
	}
	wantErr, ok := wantMap[wantName]
	if !ok {
		t.Fatalf("%s: unknown expected_error %q", id, wantName)
	}
	if !errors.Is(got, wantErr) {
		t.Fatalf("%s: got error %v, want errors.Is(..., %v)", id, got, wantErr)
	}
}

// TestCheckpointV1All28VectorsAgainstStatecommit executes every single vector in
// docs/protocols/checkpoint-v1-vectors.json (3 preimage + 4 pubkey + 6 single +
// 5 quorum + 10 progression = 28 vectors) directly against production
// internal/statecommit, plus quorum progression parity.
func TestCheckpointV1All28VectorsAgainstStatecommit(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(protocolDir(t), "checkpoint-v1-vectors.json"))
	if err != nil {
		t.Fatalf("read checkpoint-v1-vectors.json: %v", err)
	}
	var doc statecommitCheckpointVectorsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal checkpoint-v1-vectors.json: %v", err)
	}

	totalVectors := len(doc.PreimageVectors) + len(doc.PublicKeyVectors) +
		len(doc.SingleSignerVectors) + len(doc.QuorumVectors) + len(doc.ProgressionVectors)
	if totalVectors != 28 {
		t.Fatalf("expected 28 vectors in checkpoint-v1-vectors.json, got %d", totalVectors)
	}

	pubByID := make(map[string]statecommit.Ed25519PublicKey, len(doc.Signers))
	signerByID := make(map[string]*statecommit.Ed25519CheckpointSigner, len(doc.Signers))
	for _, s := range doc.Signers {
		pk, err := statecommit.ParseEd25519PublicKeyHex(s.PublicKeyHex)
		if err != nil {
			t.Fatalf("signer %s ParseEd25519PublicKeyHex: %v", s.SignerID, err)
		}
		seedBytes, err := statecommit.DecodeStrictLowerHex(s.SeedHex, 32)
		if err != nil {
			t.Fatalf("signer %s seed hex: %v", s.SignerID, err)
		}
		var seedArr [32]byte
		copy(seedArr[:], seedBytes)
		cs, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seedArr, s.SignerID)
		if err != nil {
			t.Fatalf("signer %s NewEd25519CheckpointSignerFromSeedWithID: %v", s.SignerID, err)
		}
		defer cs.Close()
		if cs.PublicKey().Hex() != s.PublicKeyHex {
			t.Fatalf("signer %s derived pubkey %s != fixture %s", s.SignerID, cs.PublicKey().Hex(), s.PublicKeyHex)
		}
		pubByID[s.SignerID] = pk
		signerByID[s.SignerID] = cs
	}

	// 1. Preimage vectors (3).
	for _, v := range doc.PreimageVectors {
		t.Run("preimage/"+v.ID, func(t *testing.T) {
			got := hex.EncodeToString(statecommit.CanonicalCheckpointBytes(v.Payload))
			if got != v.CanonicalPreimageHex {
				t.Fatalf("preimage hex mismatch:\ngot:  %s\nwant: %s", got, v.CanonicalPreimageHex)
			}
			// Verify verifyevidence.CanonicalCheckpointBytes matches byte-for-byte.
			gotVE := hex.EncodeToString(verifyevidence.CanonicalCheckpointBytes(verifyevidence.CheckpointPayload{
				NetworkID:   v.Payload.NetworkID,
				AuditSeq:    v.Payload.AuditSeq,
				AuditHash:   v.Payload.AuditHash,
				LedgerSeq:   v.Payload.LedgerSeq,
				BackupSeq:   v.Payload.BackupSeq,
				CreatedAtMs: v.Payload.CreatedAtMs,
			}))
			if gotVE != v.CanonicalPreimageHex {
				t.Fatalf("verifyevidence preimage mismatch: got %s want %s", gotVE, v.CanonicalPreimageHex)
			}
		})
	}

	// 2. Public key vectors (4).
	for _, v := range doc.PublicKeyVectors {
		t.Run("pubkey/"+v.ID, func(t *testing.T) {
			pk, err := statecommit.ParseEd25519PublicKeyHex(v.PublicKeyHex)
			if v.ExpectedValid {
				if err != nil || !pk.IsValid() {
					t.Fatalf("expected valid public key, got err=%v valid=%v", err, pk.IsValid())
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v for invalid pubkey, got nil", v.ExpectedError)
				}
				assertCheckpointVectorError(t, v.ID, err, *v.ExpectedError)
			}
		})
	}

	// 3. Single-signer vectors (6).
	for _, v := range doc.SingleSignerVectors {
		t.Run("single/"+v.ID, func(t *testing.T) {
			var verifier statecommit.CheckpointVerifier
			if len(v.TrustedSigners) == 1 {
				id := v.TrustedSigners[0]
				sv, err := statecommit.NewEd25519CheckpointVerifierWithID(pubByID[id], id)
				if err != nil {
					t.Fatalf("NewEd25519CheckpointVerifierWithID: %v", err)
				}
				verifier = sv
			} else {
				mv := statecommit.NewMultiKeyCheckpointVerifier()
				for _, id := range v.TrustedSigners {
					if err := mv.TryInsert(id, pubByID[id]); err != nil {
						t.Fatalf("TryInsert(%s): %v", id, err)
					}
				}
				verifier = mv
			}
			err := verifier.VerifyCheckpoint(v.Checkpoint)
			if v.ExpectedValid {
				if err != nil {
					t.Fatalf("expected valid single checkpoint, got err=%v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v, got nil", v.ExpectedError)
				}
				assertCheckpointVectorError(t, v.ID, err, *v.ExpectedError)
			}
		})
	}

	// 4. Quorum vectors (5).
	for _, v := range doc.QuorumVectors {
		t.Run("quorum/"+v.ID, func(t *testing.T) {
			qSigners := make([]statecommit.QuorumSigner, len(v.TrustedSigners))
			for i, id := range v.TrustedSigners {
				qSigners[i] = statecommit.QuorumSigner{SignerID: id, PublicKey: pubByID[id]}
			}
			qv, err := statecommit.NewEd25519QuorumVerifier(qSigners, v.Threshold)
			if err != nil {
				t.Fatalf("NewEd25519QuorumVerifier: %v", err)
			}
			res, err := qv.Verify(v.Checkpoint)
			if v.ExpectedValid {
				if err != nil {
					t.Fatalf("expected valid quorum checkpoint, got err=%v", err)
				}
				if len(res.VerifiedSigners) != len(v.ExpectedVerifiedSigners) {
					t.Fatalf("verified signers = %v, want %v", res.VerifiedSigners, v.ExpectedVerifiedSigners)
				}
				for i := range v.ExpectedVerifiedSigners {
					if res.VerifiedSigners[i] != v.ExpectedVerifiedSigners[i] {
						t.Fatalf("verified signer[%d] = %q, want %q", i, res.VerifiedSigners[i], v.ExpectedVerifiedSigners[i])
					}
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v, got nil", v.ExpectedError)
				}
				assertCheckpointVectorError(t, v.ID, err, *v.ExpectedError)
			}
		})
	}

	// 5. Progression vectors (10) — tested via BOTH VerifyMonotonicProgression and VerifyQuorumProgression.
	qAll, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: "witness-01", PublicKey: pubByID["witness-01"]},
		{SignerID: "witness-02", PublicKey: pubByID["witness-02"]},
		{SignerID: "witness-03", PublicKey: pubByID["witness-03"]},
	}, 2)
	if err != nil {
		t.Fatalf("NewEd25519QuorumVerifier: %v", err)
	}
	for _, v := range doc.ProgressionVectors {
		t.Run("progression/"+v.ID, func(t *testing.T) {
			mv := statecommit.NewMultiKeyCheckpointVerifier()
			for _, id := range v.TrustedSigners {
				if err := mv.TryInsert(id, pubByID[id]); err != nil {
					t.Fatalf("TryInsert(%s): %v", id, err)
				}
			}
			err := statecommit.VerifyMonotonicProgression(v.Previous, v.Candidate, mv)
			if v.ExpectedValid {
				if err != nil {
					t.Fatalf("VerifyMonotonicProgression failed: %v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v, got nil", v.ExpectedError)
				}
				assertCheckpointVectorError(t, v.ID, err, *v.ExpectedError)
			}

			// Wrap previous & candidate into 2-of-3 quorum envelopes and verify via VerifyQuorumProgression.
			prevQ := statecommit.NewQuorumCheckpoint(v.Previous.Payload)
			_ = prevQ.PushSigned(v.Previous)
			p2, _ := signerByID["witness-02"].SignCheckpoint(v.Previous.Payload)
			_ = prevQ.PushSigned(p2)

			candQ := statecommit.NewQuorumCheckpoint(v.Candidate.Payload)
			_ = candQ.PushSigned(v.Candidate)
			c2, _ := signerByID["witness-02"].SignCheckpoint(v.Candidate.Payload)
			_ = candQ.PushSigned(c2)

			qErr := statecommit.VerifyQuorumProgression(prevQ, candQ, qAll)
			if v.ExpectedValid {
				if qErr != nil {
					t.Fatalf("VerifyQuorumProgression failed: %v", qErr)
				}
			} else {
				if qErr == nil {
					t.Fatalf("VerifyQuorumProgression expected error %v, got nil", v.ExpectedError)
				}
				assertCheckpointVectorError(t, v.ID+"/quorum", qErr, *v.ExpectedError)
			}
		})
	}
}

func makeConformanceAuditEvent(id, netID string, seq int64, prev string, atMs int64) verifyevidence.AuditEventSnapshot {
	ev := verifyevidence.AuditEventSnapshot{
		ID:               id,
		NetworkID:        netID,
		Seq:              seq,
		OccurredAtUnixMs: atMs,
		ActorType:        string(domain.ActorMember),
		ActorID:          "mem-1",
		Action:           domain.ActTxCompleted,
		TargetType:       "transaction",
		TargetID:         "tx-1",
		SubjectIDs:       []string{"mem-1", "mem-2"},
		PrevHash:         prev,
	}
	domEv := &domain.AuditEvent{
		ID: ev.ID, NetworkID: ev.NetworkID, Seq: ev.Seq, OccurredAt: time.UnixMilli(atMs).UTC(),
		ActorType: domain.ActorType(ev.ActorType), ActorID: ev.ActorID, Action: ev.Action,
		TargetType: ev.TargetType, TargetID: ev.TargetID, SubjectIDs: ev.SubjectIDs, PrevHash: ev.PrevHash,
	}
	ev.Hash = integrity.AuditHash(domEv)
	return ev
}

// TestLiveSerializedOutputsValidateAgainstDraft202012Schemas compiles all four
// Draft 2020-12 protocol schemas using santhosh-tekuri/jsonschema/v6 and
// validates REAL serialized JSON outputs from internal/verifyevidence,
// internal/statecommit, and internal/disclosure (both passing and failing).
func TestLiveSerializedOutputsValidateAgainstDraft202012Schemas(t *testing.T) {
	resultSchema := compileProtocolSchema(t, "verification-result.schema.json", "")
	evidenceSchema := compileProtocolSchema(t, "verification-evidence.schema.json", "")
	signedCPSchema := compileProtocolSchema(t, "checkpoint-v1.schema.json", "/$defs/SignedCheckpoint")
	quorumCPSchema := compileProtocolSchema(t, "checkpoint-v1.schema.json", "/$defs/QuorumCheckpoint")
	disclosureSchema := compileProtocolSchema(t, "disclosure-bundle.schema.json", "")

	const netID = "01950000-0000-7000-8000-000000000010"
	const at int64 = 1765886400000
	bal0 := int64(0)
	lim := int64(500)
	polV := 1
	isSys := false
	atVal := at
	ev1 := makeConformanceAuditEvent("au-1", netID, 1, "", at)
	ev2 := makeConformanceAuditEvent("au-2", netID, 2, ev1.Hash, at+1000)

	// 1. VerifySnapshot OK + Tampered.
	snap := verifyevidence.LedgerSnapshot{
		SchemaVersion:    verifyevidence.EvidenceSchemaVersion,
		NetworkID:        netID,
		NetworkLedgerSeq: 1,
		PolicyVersion:    1,
		Policies:         []verifyevidence.PolicySnapshot{{Version: 1, Decimals: 2, DefaultCreditLimit: 500, MaxTxAmount: 10000}},
		Accounts: []verifyevidence.AccountSnapshot{
			{ID: "acct-sys", NetworkID: netID, IsSystem: true, Balance: 0},
			{ID: "acct-1", NetworkID: netID, MemberID: "mem-1", Balance: -100},
			{ID: "acct-2", NetworkID: netID, MemberID: "mem-2", Balance: 100},
		},
		Transactions: []verifyevidence.TransactionSnapshot{
			{ID: "tx-1", NetworkID: netID, Kind: "trade", Status: "completed", PayerAccountID: "acct-1", PayeeAccountID: "acct-2", Amount: 100, LedgerSeq: 1},
		},
		Entries: []verifyevidence.EntrySnapshot{
			{ID: "ent-1", NetworkID: netID, TxID: "tx-1", AccountID: "acct-1", Amount: -100, LedgerSeq: 1, PostedAtUnixMs: at},
			{ID: "ent-2", NetworkID: netID, TxID: "tx-1", AccountID: "acct-2", Amount: 100, LedgerSeq: 1, PostedAtUnixMs: at},
		},
		CreditWitnesses: []verifyevidence.CreditWitnessSnapshot{
			{EntryID: "ent-1", NetworkID: netID, CheckedAtUnixMs: &atVal, PolicyVersion: &polV, BalanceBefore: &bal0, IsSystem: &isSys, EffectiveLimit: &lim},
		},
		AuditEvents: []verifyevidence.AuditEventSnapshot{ev1, ev2},
		AuditHead:   &verifyevidence.AuditHeadSnapshot{NetworkID: netID, Seq: 2, Hash: ev2.Hash},
	}
	snapOK := verifyevidence.VerifySnapshot(snap)
	if !snapOK.OK || snapOK.HistoricalLimitCoverage == nil || snapOK.HistoricalLimitCoverage.Status != "complete" {
		t.Fatalf("VerifySnapshot OK unexpected: %+v", snapOK)
	}
	assertJSONValidates(t, resultSchema, "VerifySnapshot/OK", snapOK)

	tamperedSnap := snap
	tamperedSnap.Accounts = append([]verifyevidence.AccountSnapshot(nil), snap.Accounts...)
	tamperedSnap.Accounts[1].Balance = -999
	snapBad := verifyevidence.VerifySnapshot(tamperedSnap)
	if snapBad.OK {
		t.Fatal("tampered snapshot must fail")
	}
	assertJSONValidates(t, resultSchema, "VerifySnapshot/Tampered", snapBad)

	// 2. VerifyAuditAnchorV2 OK + Forged.
	hmacKey := []byte("0123456789abcdef0123456789abcdef")
	dbID := verifyevidence.ComputeAnchorDBID([]verifyevidence.AuditEventSnapshot{ev1, ev2})
	anchor := verifyevidence.AuditAnchorV2{
		Version:   2,
		CreatedAt: "2026-12-24T00:00:00Z",
		DBID:      dbID,
		Networks:  []verifyevidence.AnchorNetwork{{NetworkID: netID, Slug: "net-1", Seq: 2, Hash: ev2.Hash}},
		Platform:  &verifyevidence.AnchorCheckpoint{Seq: 0, Hash: ""},
	}
	mac, err := verifyevidence.ComputeAnchorMAC(anchor, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	anchor.MAC = mac
	anchorRaw, err := json.Marshal(anchor)
	if err != nil {
		t.Fatal(err)
	}
	anchorOK := verifyevidence.VerifyAuditAnchorV2(anchorRaw, hmacKey, dbID, []verifyevidence.AuditEventSnapshot{ev1, ev2})
	if !anchorOK.OK || anchorOK.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("VerifyAuditAnchorV2 OK unexpected: %+v", anchorOK)
	}
	assertJSONValidates(t, resultSchema, "VerifyAuditAnchorV2/OK", anchorOK)

	forgedAnchor := anchor
	forgedAnchor.MAC = strings.Repeat("0", 64)
	forgedRaw, _ := json.Marshal(forgedAnchor)
	anchorBad := verifyevidence.VerifyAuditAnchorV2(forgedRaw, hmacKey, dbID, []verifyevidence.AuditEventSnapshot{ev1, ev2})
	if anchorBad.OK {
		t.Fatal("forged anchor must fail")
	}
	assertJSONValidates(t, resultSchema, "VerifyAuditAnchorV2/Forged", anchorBad)

	// 3. DetectInconsistentHistories OK (real Ed25519 quorum adapter) + Rollback + Equivocation,
	// AND validate real statecommit.SignedCheckpoint & QuorumCheckpoint against checkpoint-v1.schema.json.
	w1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x11), "witness-01")
	defer w1.Close()
	w2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x22), "witness-02")
	defer w2.Close()
	w3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x33), "witness-03")
	defer w3.Close()

	quorumAdapter, err := verifyevidence.NewQuorumCheckpointVerifier(2, map[string]string{
		w1.SignerID(): w1.PublicKey().Hex(),
		w2.SignerID(): w2.PublicKey().Hex(),
		w3.SignerID(): w3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}

	cp1Payload := statecommit.CheckpointPayload{NetworkID: netID, AuditSeq: 1, AuditHash: ev1.Hash, LedgerSeq: 1, BackupSeq: 1, CreatedAtMs: at}
	cp2Payload := statecommit.CheckpointPayload{NetworkID: netID, AuditSeq: 2, AuditHash: ev2.Hash, LedgerSeq: 1, BackupSeq: 2, CreatedAtMs: at + 1000}
	cp2EquivPayload := statecommit.CheckpointPayload{NetworkID: netID, AuditSeq: 2, AuditHash: strings.Repeat("f", 64), LedgerSeq: 1, BackupSeq: 2, CreatedAtMs: at + 1000}

	signQuorum := func(p statecommit.CheckpointPayload) (statecommit.SignedCheckpoint, statecommit.QuorumCheckpoint, verifyevidence.CheckpointObservation) {
		sc1, err := w1.SignCheckpoint(p)
		if err != nil {
			t.Fatal(err)
		}
		sc2, err := w2.SignCheckpoint(p)
		if err != nil {
			t.Fatal(err)
		}
		qc := statecommit.NewQuorumCheckpoint(p)
		if err := qc.PushSigned(sc1); err != nil {
			t.Fatal(err)
		}
		if err := qc.PushSigned(sc2); err != nil {
			t.Fatal(err)
		}
		obs := verifyevidence.CheckpointObservation{
			Source: "quorum",
			Payload: verifyevidence.CheckpointPayload{
				NetworkID:   p.NetworkID,
				AuditSeq:    p.AuditSeq,
				AuditHash:   p.AuditHash,
				LedgerSeq:   p.LedgerSeq,
				BackupSeq:   p.BackupSeq,
				CreatedAtMs: p.CreatedAtMs,
			},
			Attestations: []verifyevidence.CheckpointAttestation{
				{SignerID: sc1.SignerID, SignatureHex: sc1.SignatureHex},
				{SignerID: sc2.SignerID, SignatureHex: sc2.SignatureHex},
			},
		}
		return sc1, qc, obs
	}

	sc1, qc1, obs1 := signQuorum(cp1Payload)
	_, qc2, obs2 := signQuorum(cp2Payload)
	_, _, obs2Equiv := signQuorum(cp2EquivPayload)

	assertJSONValidates(t, signedCPSchema, "statecommit.SignedCheckpoint", sc1)
	assertJSONValidates(t, quorumCPSchema, "statecommit.QuorumCheckpoint/1", qc1)
	assertJSONValidates(t, quorumCPSchema, "statecommit.QuorumCheckpoint/2", qc2)

	histOK := verifyevidence.DetectInconsistentHistoriesWithChain([]verifyevidence.CheckpointObservation{obs1, obs2}, []verifyevidence.AuditEventSnapshot{ev1, ev2}, quorumAdapter)
	if !histOK.OK || histOK.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("DetectInconsistentHistories OK unexpected: %+v", histOK)
	}
	assertJSONValidates(t, resultSchema, "DetectInconsistentHistories/OK", histOK)

	histRollback := verifyevidence.DetectInconsistentHistories([]verifyevidence.CheckpointObservation{obs2, obs1}, quorumAdapter)
	if histRollback.OK || histRollback.FailureSummary[verifyevidence.ErrRollbackDetected] == 0 {
		t.Fatalf("expected rollback failure, got %+v", histRollback)
	}
	assertJSONValidates(t, resultSchema, "DetectInconsistentHistories/Rollback", histRollback)

	histEquiv := verifyevidence.DetectInconsistentHistories([]verifyevidence.CheckpointObservation{obs2, obs2Equiv}, quorumAdapter)
	if histEquiv.OK || histEquiv.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
		t.Fatalf("expected equivocation failure, got %+v", histEquiv)
	}
	assertJSONValidates(t, resultSchema, "DetectInconsistentHistories/Equivocation", histEquiv)

	// 4. VerifyAdminTransitions OK + Break-Glass Violation.
	dec := 2
	adminOK := verifyevidence.AdminTransitionEvidence{
		SchemaVersion:    verifyevidence.EvidenceSchemaVersion,
		NetworkID:        netID,
		ActiveAdminCount: 2,
		Policies: []verifyevidence.PolicyVersionRecord{
			{Version: 1, EffectiveAtUnixMs: at, ChangedBy: "admin-1", Decimals: &dec, DefaultCreditLimit: 500, MaxTxAmount: 10000, ProposalExpiryDays: 7, DisputeWindowDays: 14, DualControlThreshold: 100},
		},
	}
	adminResOK := verifyevidence.VerifyAdminTransitions(adminOK)
	if !adminResOK.OK {
		t.Fatalf("VerifyAdminTransitions OK unexpected: %+v", adminResOK)
	}
	assertJSONValidates(t, resultSchema, "VerifyAdminTransitions/OK", adminResOK)

	adminBG := adminOK
	adminBG.Policies = []verifyevidence.PolicyVersionRecord{
		{Version: 1, EffectiveAtUnixMs: at, ChangedBy: "bg-op", ChangedByBreakGlass: true, Decimals: &dec, DefaultCreditLimit: 500, MaxTxAmount: 10000, ProposalExpiryDays: 7, DisputeWindowDays: 14},
	}
	adminBG.Adjustments = []verifyevidence.AdjustmentRecord{
		{TxID: "adj-bg-1", Kind: "adjustment", ActorID: "bg-op", Amount: 50, PostedAtUnixMs: at, ViaBreakGlass: true},
	}
	adminResBad := verifyevidence.VerifyAdminTransitions(adminBG)
	if adminResBad.OK || adminResBad.FailureSummary[verifyevidence.ErrAdminBreakGlassViolation] == 0 || adminResBad.FailureSummary[verifyevidence.ErrAdminPolicyViolation] == 0 {
		t.Fatalf("expected break-glass and policy violations, got %+v", adminResBad)
	}
	assertJSONValidates(t, resultSchema, "VerifyAdminTransitions/BreakGlassViolation", adminResBad)

	// 5. VerifySelectiveInclusion OK + Tampered.
	p0 := []byte(`{"entry_id":"ent-1","amount":-100}`)
	p1 := []byte(`{"entry_id":"ent-2","amount":100}`)
	l0 := verifyevidence.HashMerkleLeaf("circula.entry.v1", p0)
	l1 := verifyevidence.HashMerkleLeaf("circula.entry.v1", p1)
	mRoot, mPath, err := verifyevidence.BuildMerkleInclusionProof([][32]byte{l0, l1}, 0)
	if err != nil {
		t.Fatal(err)
	}
	selBundle := verifyevidence.SelectiveInclusionBundle{
		SchemaVersion:    verifyevidence.EvidenceSchemaVersion,
		Scope:            netID,
		CommittedRoot:    hex.EncodeToString(mRoot[:]),
		LeafIndex:        0,
		TreeSize:         2,
		LeafDomain:       "circula.entry.v1",
		DisclosedPayload: p0,
		AuditPath:        mPath,
	}
	selOK := verifyevidence.VerifySelectiveInclusion(selBundle, verifyevidence.NewStatecommitInclusionVerifier())
	if !selOK.OK {
		t.Fatalf("VerifySelectiveInclusion OK unexpected: %+v", selOK)
	}
	assertJSONValidates(t, resultSchema, "VerifySelectiveInclusion/OK", selOK)

	selBadBundle := selBundle
	selBadBundle.DisclosedPayload = []byte(`{"entry_id":"ent-1","amount":-999}`)
	selBad := verifyevidence.VerifySelectiveInclusion(selBadBundle, verifyevidence.NewStatecommitInclusionVerifier())
	if selBad.OK || selBad.FailureSummary[verifyevidence.ErrSelectiveProofInvalid] == 0 {
		t.Fatalf("expected selective proof failure, got %+v", selBad)
	}
	assertJSONValidates(t, resultSchema, "VerifySelectiveInclusion/Tampered", selBad)

	// 6. VerifyEvidenceBundle OK + Failed AND validate real EvidenceBundle against verification-evidence.schema.json!
	evBundle := verifyevidence.EvidenceBundle{
		SchemaVersion:       verifyevidence.EvidenceSchemaVersion,
		Snapshot:            &snap,
		ExternalAnchors:     []json.RawMessage{anchorRaw},
		ExternalCheckpoints: []verifyevidence.CheckpointObservation{obs1, obs2},
		AdminEvidence:       &adminOK,
		SelectiveClaims:     []verifyevidence.SelectiveInclusionBundle{selBundle},
	}
	assertJSONValidates(t, evidenceSchema, "EvidenceBundle/Composite", evBundle)

	bundleOK := verifyevidence.VerifyEvidenceBundle(evBundle, verifyevidence.BundleVerifyOptions{
		AnchorHMACKey:     hmacKey,
		ExpectedDBID:      dbID,
		SignatureVerifier: quorumAdapter,
		InclusionVerifier: verifyevidence.NewStatecommitInclusionVerifier(),
	})
	if !bundleOK.OK || bundleOK.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("VerifyEvidenceBundle OK unexpected: %+v", bundleOK)
	}
	assertJSONValidates(t, resultSchema, "VerifyEvidenceBundle/OK", bundleOK)

	emptyBundleFail := verifyevidence.VerifyEvidenceBundle(verifyevidence.EvidenceBundle{
		SchemaVersion: verifyevidence.EvidenceSchemaVersion,
	}, verifyevidence.BundleVerifyOptions{})
	if emptyBundleFail.OK {
		t.Fatal("empty EvidenceBundle must fail")
	}
	assertJSONValidates(t, resultSchema, "VerifyEvidenceBundle/Failed", emptyBundleFail)

	// 7. Validate real internal/disclosure.DisclosureBundle against disclosure-bundle.schema.json
	// AND verify via VerifyDisclosureBundle -> validate result against verification-result.schema.json!
	issuerSeed := paritySeed(0x55)
	issuer, err := disclosure.NewBundleSigner("issuer-conformance-01", issuerSeed[:])
	if err != nil {
		t.Fatal(err)
	}
	defer issuer.Close()

	salt := paritySeed(0x66)
	netCommit, err := disclosure.BlindedScopeID(netID, salt[:])
	if err != nil {
		t.Fatal(err)
	}
	tree, err := disclosure.BuildFieldTree([]disclosure.FieldInput{
		{Name: "balance", Value: "-100", Salt: salt[:]},
		{Name: "effective_limit", Value: "500", Salt: salt[:]},
		{Name: "ledger_seq", Value: "1", Salt: salt[:]},
	})
	if err != nil {
		t.Fatal(err)
	}
	disclosed, err := tree.SelectDisclosedFields(disclosure.PurposeBalanceAttestation, []string{"balance", "ledger_seq"})
	if err != nil {
		t.Fatal(err)
	}
	dBundle, err := issuer.SignBundle(&disclosure.DisclosureBundle{
		SchemaVersion:       disclosure.ProtocolVersionV1,
		ProtocolVersion:     disclosure.ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             disclosure.PurposeBalanceAttestation,
		Audience:            "auditor-conformance.example.test",
		IssuedAtMs:          at,
		ExpiresAtMs:         at + 3600000,
		Nonce:               "conformance-nonce-0001",
		PublicContext: disclosure.PublicVerificationContext{
			ProtocolVersion:      disclosure.ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            1,
			AuditSeq:             2,
			AuditHash:            ev2.Hash,
			StateRoot:            hex.EncodeToString(mRoot[:]),
			ConservationVerified: true,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONValidates(t, disclosureSchema, "disclosure.DisclosureBundle", dBundle)

	dRes := verifyevidence.VerifyDisclosureBundle(dBundle, disclosure.VerifyBundleOptions{
		ExpectedAudience:            "auditor-conformance.example.test",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            "issuer-conformance-01",
		NowMs:                       at + 1000,
		PublicKey:                   issuer.PublicKey(),
	})
	if !dRes.OK || dRes.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("VerifyDisclosureBundle unexpected: %+v", dRes)
	}
	assertJSONValidates(t, resultSchema, "VerifyDisclosureBundle/OK", dRes)
}

// TestEndToEndTrustMinimizationWorkflow proves all 4 swarms interoperate
// end-to-end: statecommit StateCommitment + SignedStateCheckpoint + RFC 6962
// InclusionProof -> verifyevidence with real Ed25519 quorum verifier ->
// selective disclosure.DisclosureBundle -> fail-closed tamper, rollback,
// equivocation, forbidden-field, and break-glass controls.
func TestEndToEndTrustMinimizationWorkflow(t *testing.T) {
	resultSchema := compileProtocolSchema(t, "verification-result.schema.json", "")
	disclosureSchema := compileProtocolSchema(t, "disclosure-bundle.schema.json", "")

	const netID = "01950000-0000-7000-8000-000000000010"
	const instID = "inst-e2e-01"
	const t0 int64 = 1765886400000

	// 1. Build StateCommitment at height 1 and height 2 in internal/statecommit.
	au1Hash := sha256.Sum256([]byte("e2e-audit-1"))
	au2Hash := sha256.Sum256([]byte("e2e-audit-2"))
	au1Hex := hex.EncodeToString(au1Hash[:])
	au2Hex := hex.EncodeToString(au2Hash[:])

	snap1 := statecommit.LedgerSnapshotInput{
		Context:   statecommit.DomainContext{ProtocolVersion: statecommit.ProtocolVersionV1, InstanceID: instID, NetworkID: netID},
		LedgerSeq: 1,
		Accounts: []statecommit.AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-a", Balance: -100},
			{AccountID: "acct-b", Balance: 100},
		},
		Entries: []statecommit.EntryRecord{
			{EntryID: "ent-1", TxID: "tx-1", AccountID: "acct-a", LedgerSeq: 1, Amount: -100, PostedAtMs: t0},
			{EntryID: "ent-2", TxID: "tx-1", AccountID: "acct-b", LedgerSeq: 1, Amount: 100, PostedAtMs: t0},
		},
		Audit: []statecommit.AuditAnchorPoint{{Seq: 1, Hash: au1Hex}},
	}
	commit1, err := statecommit.BuildStateCommitment(snap1)
	if err != nil {
		t.Fatalf("BuildStateCommitment(1): %v", err)
	}

	snap2 := statecommit.LedgerSnapshotInput{
		Context:   snap1.Context,
		LedgerSeq: 2,
		Accounts: []statecommit.AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-a", Balance: -150},
			{AccountID: "acct-b", Balance: 150},
		},
		Entries: append(append([]statecommit.EntryRecord(nil), snap1.Entries...),
			statecommit.EntryRecord{EntryID: "ent-3", TxID: "tx-2", AccountID: "acct-a", LedgerSeq: 2, Amount: -50, PostedAtMs: t0 + 5000},
			statecommit.EntryRecord{EntryID: "ent-4", TxID: "tx-2", AccountID: "acct-b", LedgerSeq: 2, Amount: 50, PostedAtMs: t0 + 5000},
		),
		Audit: []statecommit.AuditAnchorPoint{{Seq: 1, Hash: au1Hex}, {Seq: 2, Hash: au2Hex}},
	}
	commit2, err := statecommit.BuildStateCommitment(snap2)
	if err != nil {
		t.Fatalf("BuildStateCommitment(2): %v", err)
	}

	// 2. Sign state checkpoints + CPS-013 checkpoints under 2-of-3 Ed25519 quorum.
	w1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0xa1), "witness-1")
	defer w1.Close()
	w2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0xa2), "witness-2")
	defer w2.Close()
	w3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0xa3), "witness-3")
	defer w3.Close()

	scp1, err := statecommit.NewStateCheckpointPayload(commit1, 1, t0+1000)
	if err != nil {
		t.Fatal(err)
	}
	scp2, err := statecommit.NewStateCheckpointPayload(commit2, 2, t0+6000)
	if err != nil {
		t.Fatal(err)
	}

	s1cp1, _ := w1.SignStateCheckpoint(scp1)
	s2cp1, _ := w2.SignStateCheckpoint(scp1)
	qcp1 := statecommit.NewQuorumStateCheckpoint(scp1)
	_ = qcp1.PushSigned(s1cp1)
	_ = qcp1.PushSigned(s2cp1)

	s1cp2, _ := w1.SignStateCheckpoint(scp2)
	s3cp2, _ := w3.SignStateCheckpoint(scp2)
	qcp2 := statecommit.NewQuorumStateCheckpoint(scp2)
	_ = qcp2.PushSigned(s1cp2)
	_ = qcp2.PushSigned(s3cp2)

	quorumVerifier, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: w1.SignerID(), PublicKey: w1.PublicKey()},
		{SignerID: w2.SignerID(), PublicKey: w2.PublicKey()},
		{SignerID: w3.SignerID(), PublicKey: w3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}

	// Verify quorum state checkpoint progression & snapshot commitment via verifyevidence.
	scRes := verifyevidence.VerifyQuorumStateCheckpoints([]statecommit.QuorumStateCheckpoint{qcp1, qcp2}, quorumVerifier, 2, &snap2)
	if !scRes.OK || scRes.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("VerifyQuorumStateCheckpoints failed: %+v", scRes)
	}
	assertJSONValidates(t, resultSchema, "E2E/QuorumStateCheckpoints", scRes)

	// 3. Build RFC 6962 inclusion proof for an entry leaf in commit2.EntriesRoot and
	// verify it through verifyevidence with real Ed25519 quorum checkpoint binding!
	entryLeaves := make([][32]byte, len(snap2.Entries))
	for i, e := range snap2.Entries {
		entryLeaves[i] = statecommit.HashEntryLeaf(e)
	}
	incProof, err := statecommit.ComputeInclusionProof(entryLeaves, 2)
	if err != nil {
		t.Fatalf("ComputeInclusionProof: %v", err)
	}
	var entriesRootArr [32]byte
	erBytes, _ := hex.DecodeString(commit2.EntriesRoot)
	copy(entriesRootArr[:], erBytes)
	if err := statecommit.VerifyInclusionProofAgainst(incProof, len(snap2.Entries), entriesRootArr); err != nil {
		t.Fatalf("VerifyInclusionProofAgainst: %v", err)
	}

	// Construct matching verifyevidence SelectiveInclusionBundle over the exact same leaf payload & root.
	e2 := snap2.Entries[2]
	leafPayload := make([]byte, 0, 128)
	leafPayload = statecommit.AppendString(leafPayload, e2.EntryID)
	leafPayload = statecommit.AppendString(leafPayload, e2.TxID)
	leafPayload = statecommit.AppendString(leafPayload, e2.AccountID)
	leafPayload = statecommit.AppendInt64(leafPayload, e2.LedgerSeq)
	leafPayload = statecommit.AppendInt64(leafPayload, e2.Amount)
	leafPayload = statecommit.AppendInt64(leafPayload, e2.PostedAtMs)

	hexPath := make([]string, len(incProof.AuditPath))
	for i, h := range incProof.AuditPath {
		hexPath[i] = hex.EncodeToString(h[:])
	}
	cpObsPayload := statecommit.CheckpointPayload{
		NetworkID:   netID,
		AuditSeq:    commit2.AuditSeq,
		AuditHash:   commit2.AuditHash,
		LedgerSeq:   commit2.LedgerSeq,
		BackupSeq:   2,
		CreatedAtMs: t0 + 6000,
	}
	cpS1, _ := w1.SignCheckpoint(cpObsPayload)
	cpS2, _ := w2.SignCheckpoint(cpObsPayload)
	cpObs := verifyevidence.CheckpointObservation{
		Source: "quorum-e2e",
		Payload: verifyevidence.CheckpointPayload{
			NetworkID:   cpObsPayload.NetworkID,
			AuditSeq:    cpObsPayload.AuditSeq,
			AuditHash:   cpObsPayload.AuditHash,
			LedgerSeq:   cpObsPayload.LedgerSeq,
			BackupSeq:   cpObsPayload.BackupSeq,
			CreatedAtMs: cpObsPayload.CreatedAtMs,
		},
		Attestations: []verifyevidence.CheckpointAttestation{
			{SignerID: cpS1.SignerID, SignatureHex: cpS1.SignatureHex},
			{SignerID: cpS2.SignerID, SignatureHex: cpS2.SignatureHex},
		},
	}
	veQuorum, err := verifyevidence.NewQuorumCheckpointVerifier(2, map[string]string{
		w1.SignerID(): w1.PublicKey().Hex(),
		w2.SignerID(): w2.PublicKey().Hex(),
		w3.SignerID(): w3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}
	selRes := verifyevidence.VerifySelectiveInclusionWithVerifier(verifyevidence.SelectiveInclusionBundle{
		SchemaVersion:      verifyevidence.EvidenceSchemaVersion,
		Scope:              netID,
		CommittedRoot:      commit2.EntriesRoot,
		LeafIndex:          uint64(incProof.LeafIndex),
		TreeSize:           uint64(incProof.TreeSize),
		LeafDomain:         statecommit.MerkleDomainEntryV1,
		DisclosedPayload:   leafPayload,
		AuditPath:          hexPath,
		ExternalCheckpoint: &cpObs,
		CheckpointRootHex:  commit2.EntriesRoot,
	}, verifyevidence.NewStatecommitInclusionVerifier(), veQuorum)
	if !selRes.OK || selRes.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("VerifySelectiveInclusionWithVerifier E2E failed: %+v", selRes)
	}
	assertJSONValidates(t, resultSchema, "E2E/SelectiveInclusion", selRes)

	// 4. Create selective disclosure.DisclosureBundle bound to commit2.CommitmentHash & commit2.AuditHash.
	scopeKey := paritySeed(0xb1)
	scopeSalt := paritySeed(0xb2)
	issuerSeed := paritySeed(0xb3)
	fieldSalt := paritySeed(0xb4)
	netCommit, err := disclosure.BlindedScopeID(netID, scopeSalt[:])
	if err != nil {
		t.Fatal(err)
	}
	pseudo, err := disclosure.DeriveScopedPseudonym(scopeKey[:], netID, "coop-verifier.example.test", "mem-alice")
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := disclosure.NewBundleSigner("issuer-e2e", issuerSeed[:])
	if err != nil {
		t.Fatal(err)
	}
	defer issuer.Close()

	// Check authorization policy first (pass for consenting self-member, deny for break-glass).
	authReq := disclosure.DisclosureAuthzRequest{
		Purpose:         disclosure.PurposeBalanceAttestation,
		NetworkID:       netID,
		Audience:        "coop-verifier.example.test",
		IssuedAtMs:      t0 + 6000,
		ExpiresAtMs:     t0 + 3606000,
		NowMs:           t0 + 7000,
		Nonce:           "e2e-disclosure-nonce-0001",
		RequestedFields: []string{"pseudonym", "balance", "ledger_seq"},
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorStatus:     disclosure.StatusActive,
		ActorMemberID:   "mem-alice",
		ActorNetworkID:  netID,
		SubjectMemberID: "mem-alice",
		SubjectConsent:  true,
	}
	if dec := disclosure.AuthorizeDisclosure(authReq); !dec.Allowed {
		t.Fatalf("expected member self-disclosure allowed, got %+v", dec)
	}

	fieldTree, err := disclosure.BuildFieldTree([]disclosure.FieldInput{
		{Name: "pseudonym", Value: pseudo, Salt: fieldSalt[:]},
		{Name: "balance", Value: "-150", Salt: fieldSalt[:]},
		{Name: "effective_limit", Value: "500", Salt: fieldSalt[:]},
		{Name: "ledger_seq", Value: "2", Salt: fieldSalt[:]},
	})
	if err != nil {
		t.Fatal(err)
	}
	disclosed, err := fieldTree.SelectDisclosedFields(disclosure.PurposeBalanceAttestation, []string{"pseudonym", "balance", "ledger_seq"})
	if err != nil {
		t.Fatal(err)
	}
	dBundle, err := issuer.SignBundle(&disclosure.DisclosureBundle{
		SchemaVersion:       disclosure.ProtocolVersionV1,
		ProtocolVersion:     disclosure.ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             disclosure.PurposeBalanceAttestation,
		Audience:            "coop-verifier.example.test",
		IssuedAtMs:          t0 + 6000,
		ExpiresAtMs:         t0 + 3606000,
		Nonce:               "e2e-disclosure-nonce-0001",
		PublicContext: disclosure.PublicVerificationContext{
			ProtocolVersion:      disclosure.ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            commit2.LedgerSeq,
			AuditSeq:             commit2.AuditSeq,
			AuditHash:            commit2.AuditHash,
			StateRoot:            commit2.CommitmentHash,
			ConservationVerified: true,
		},
		FieldsRoot:      fieldTree.Root(),
		DisclosedFields: disclosed,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONValidates(t, disclosureSchema, "E2E/DisclosureBundle", dBundle)

	dOpts := disclosure.VerifyBundleOptions{
		ExpectedAudience:            "coop-verifier.example.test",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            "issuer-e2e",
		NowMs:                       t0 + 7000,
		PublicKey:                   issuer.PublicKey(),
	}
	if err := disclosure.VerifyBundle(dBundle, dOpts); err != nil {
		t.Fatalf("E2E disclosure.VerifyBundle failed: %v", err)
	}

	// 5. Fail-closed negative controls across ALL 5 threat classes:
	// (a) Tamper: mutating disclosed balance invalidates commitment/signature.
	tamperedBundle := *dBundle
	tamperedBundle.DisclosedFields = append([]disclosure.DisclosedField(nil), dBundle.DisclosedFields...)
	tamperedBundle.DisclosedFields[0].Value = "-1"
	if err := disclosure.VerifyBundle(&tamperedBundle, dOpts); !errors.Is(err, disclosure.ErrCommitmentMismatch) {
		t.Fatalf("tampered disclosure must fail with ErrCommitmentMismatch, got %v", err)
	}

	// (b) Rollback: qcp2 -> qcp1 fails with E_ROLLBACK_DETECTED.
	rbRes := verifyevidence.VerifyQuorumStateCheckpoints([]statecommit.QuorumStateCheckpoint{qcp2, qcp1}, quorumVerifier, 2, nil)
	if rbRes.OK || rbRes.FailureSummary[verifyevidence.ErrRollbackDetected] == 0 {
		t.Fatalf("rollback must fail with E_ROLLBACK_DETECTED, got %+v", rbRes)
	}
	assertJSONValidates(t, resultSchema, "E2E/Rollback", rbRes)

	// (c) Equivocation: conflicting audit_hash at same audit_seq=2 fails with E_EQUIVOCATION_DETECTED.
	snap2Fork := snap2
	snap2Fork.Audit = []statecommit.AuditAnchorPoint{{Seq: 1, Hash: au1Hex}, {Seq: 2, Hash: strings.Repeat("e", 64)}}
	commit2Fork, err := statecommit.BuildStateCommitment(snap2Fork)
	if err != nil {
		t.Fatal(err)
	}
	scp2Fork, err := statecommit.NewStateCheckpointPayload(commit2Fork, 2, t0+6000)
	if err != nil {
		t.Fatal(err)
	}
	f1, _ := w1.SignStateCheckpoint(scp2Fork)
	f2, _ := w2.SignStateCheckpoint(scp2Fork)
	qcp2Fork := statecommit.NewQuorumStateCheckpoint(scp2Fork)
	_ = qcp2Fork.PushSigned(f1)
	_ = qcp2Fork.PushSigned(f2)
	eqRes := verifyevidence.VerifyQuorumStateCheckpoints([]statecommit.QuorumStateCheckpoint{qcp2, qcp2Fork}, quorumVerifier, 2, nil)
	if eqRes.OK || eqRes.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
		t.Fatalf("equivocation must fail with E_EQUIVOCATION_DETECTED, got %+v", eqRes)
	}
	assertJSONValidates(t, resultSchema, "E2E/Equivocation", eqRes)

	// (d) Forbidden field: committing or requesting "email" / "password_hash" fails closed.
	if _, err := disclosure.CommitField("email", "alice@example.test", fieldSalt[:]); !errors.Is(err, disclosure.ErrForbiddenField) {
		t.Fatalf("forbidden field email must fail with ErrForbiddenField, got %v", err)
	}
	badFieldReq := authReq
	badFieldReq.RequestedFields = []string{"password_hash"}
	if dec := disclosure.AuthorizeDisclosure(badFieldReq); dec.Allowed || dec.DenialCode != disclosure.DeniedForbiddenField {
		t.Fatalf("forbidden field authz must deny with DeniedForbiddenField, got %+v", dec)
	}

	// (e) Break-glass: rejected unconditionally in disclosure authz AND verifyevidence admin transitions.
	bgReq := authReq
	bgReq.ActorIsBreakGlass = true
	if dec := disclosure.AuthorizeDisclosure(bgReq); dec.Allowed || dec.DenialCode != disclosure.DeniedBreakGlass {
		t.Fatalf("break-glass actor must deny with DeniedBreakGlass, got %+v", dec)
	}
	bgAdmin := verifyevidence.VerifyAdminTransitions(verifyevidence.AdminTransitionEvidence{
		SchemaVersion: verifyevidence.EvidenceSchemaVersion,
		NetworkID:     netID,
		Adjustments: []verifyevidence.AdjustmentRecord{
			{TxID: "adj-bg-1", Kind: "adjustment", ActorID: "op-bg", Amount: 50, PostedAtUnixMs: t0, ViaBreakGlass: true},
		},
	})
	if bgAdmin.OK || bgAdmin.FailureSummary[verifyevidence.ErrAdminBreakGlassViolation] == 0 {
		t.Fatalf("break-glass adjustment must fail with E_ADMIN_BREAK_GLASS_VIOLATION, got %+v", bgAdmin)
	}
	assertJSONValidates(t, resultSchema, "E2E/BreakGlassAdmin", bgAdmin)
}

// TestRound2LiveSerializedOutputsValidateAgainstDraft202012Schemas compiles all
// Round 2 Draft 2020-12 protocol schemas and validates REAL serialized JSON
// outputs from:
//   - internal/statecommit (SignedCheckpointBundle, QuorumCheckpointBundle,
//     StateCommitment, InclusionProof, ConsistencyProof, LedgerTransition)
//   - internal/disclosure (WitnessGossipObservation, EquivocationProof)
//   - internal/verifyevidence (VerifyExportPackage, VerifySQLiteSnapshot,
//     AnalyzeCheckpointForks, DetectChainFork)
func TestRound2LiveSerializedOutputsValidateAgainstDraft202012Schemas(t *testing.T) {
	resultSchema := compileProtocolSchema(t, "verification-result.schema.json", "")
	signedBundleSchema := compileProtocolSchema(t, "checkpoint-bundle-v1.schema.json", "/$defs/SignedCheckpointBundle")
	quorumBundleSchema := compileProtocolSchema(t, "checkpoint-bundle-v1.schema.json", "/$defs/QuorumCheckpointBundle")
	stateCommitSchema := compileProtocolSchema(t, "state-commitment-v1.schema.json", "/$defs/StateCommitment")
	inclusionSchema := compileProtocolSchema(t, "state-commitment-v1.schema.json", "/$defs/InclusionProof")
	consistencySchema := compileProtocolSchema(t, "state-commitment-v1.schema.json", "/$defs/ConsistencyProof")
	transitionSchema := compileProtocolSchema(t, "state-commitment-v1.schema.json", "/$defs/LedgerTransition")
	witnessGossipSchema := compileProtocolSchema(t, "witness-gossip-v1.schema.json", "")

	const netID = "01950000-0000-7000-8000-000000000010"
	const netID2 = "01950000-0000-7000-8000-000000000020"
	const instID = "inst-r2-schema-01"
	const t0 int64 = 1765886400000

	// 1. statecommit: StateCommitment, InclusionProof, ConsistencyProof, LedgerTransition.
	au1 := makeConformanceAuditEvent("au-r2-1", netID, 1, "", t0)
	au2 := makeConformanceAuditEvent("au-r2-2", netID, 2, au1.Hash, t0+1000)
	snap0 := statecommit.LedgerSnapshotInput{
		Context:   statecommit.DomainContext{ProtocolVersion: statecommit.ProtocolVersionV1, InstanceID: instID, NetworkID: netID},
		LedgerSeq: 0,
		Accounts: []statecommit.AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-a", Balance: 0},
			{AccountID: "acct-b", Balance: 0},
		},
	}
	commit0, err := statecommit.BuildStateCommitment(snap0)
	if err != nil {
		t.Fatalf("BuildStateCommitment(0): %v", err)
	}
	e1 := statecommit.EntryRecord{EntryID: "ent-1", TxID: "tx-1", AccountID: "acct-a", LedgerSeq: 1, Amount: -100, PostedAtMs: t0}
	e2 := statecommit.EntryRecord{EntryID: "ent-2", TxID: "tx-1", AccountID: "acct-b", LedgerSeq: 1, Amount: 100, PostedAtMs: t0}
	snap1 := statecommit.LedgerSnapshotInput{
		Context:   snap0.Context,
		LedgerSeq: 1,
		Accounts: []statecommit.AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-a", Balance: -100},
			{AccountID: "acct-b", Balance: 100},
		},
		Entries: []statecommit.EntryRecord{e1, e2},
		Audit:   []statecommit.AuditAnchorPoint{{Seq: 1, Hash: au1.Hash}},
	}
	commit1, err := statecommit.BuildStateCommitment(snap1)
	if err != nil {
		t.Fatalf("BuildStateCommitment(1): %v", err)
	}
	assertJSONValidates(t, stateCommitSchema, "statecommit.StateCommitment/1", commit1)

	e3 := statecommit.EntryRecord{EntryID: "ent-3", TxID: "tx-2", AccountID: "acct-a", LedgerSeq: 2, Amount: -50, PostedAtMs: t0 + 1000}
	e4 := statecommit.EntryRecord{EntryID: "ent-4", TxID: "tx-2", AccountID: "acct-b", LedgerSeq: 2, Amount: 50, PostedAtMs: t0 + 1000}
	snap2 := statecommit.LedgerSnapshotInput{
		Context:   snap1.Context,
		LedgerSeq: 2,
		Accounts: []statecommit.AccountState{
			{AccountID: "acct-sys", IsSystem: true, Balance: 0},
			{AccountID: "acct-a", Balance: -150},
			{AccountID: "acct-b", Balance: 150},
		},
		Entries: append(slices.Clone(snap1.Entries), e3, e4),
		Audit:   []statecommit.AuditAnchorPoint{{Seq: 1, Hash: au1.Hash}, {Seq: 2, Hash: au2.Hash}},
	}
	commit2, err := statecommit.BuildStateCommitment(snap2)
	if err != nil {
		t.Fatalf("BuildStateCommitment(2): %v", err)
	}
	assertJSONValidates(t, stateCommitSchema, "statecommit.StateCommitment/2", commit2)

	entryLeaves := make([][32]byte, len(snap2.Entries))
	for i, e := range snap2.Entries {
		entryLeaves[i] = statecommit.HashEntryLeaf(e)
	}
	incProof, err := statecommit.ComputeInclusionProof(entryLeaves, 2)
	if err != nil {
		t.Fatalf("ComputeInclusionProof: %v", err)
	}
	assertJSONValidates(t, inclusionSchema, "statecommit.InclusionProof", incProof)

	consProof, err := statecommit.ComputeConsistencyProof(entryLeaves, 2)
	if err != nil {
		t.Fatalf("ComputeConsistencyProof: %v", err)
	}
	assertJSONValidates(t, consistencySchema, "statecommit.ConsistencyProof", consProof)

	entriesDigest1, err := statecommit.ComputeTransitionEntriesDigest(e1, e2)
	if err != nil {
		t.Fatalf("ComputeTransitionEntriesDigest(1): %v", err)
	}
	tr1 := statecommit.LedgerTransition{
		Context:            snap0.Context,
		PrevCommitmentHash: commit0.CommitmentHash,
		NextCommitmentHash: commit1.CommitmentHash,
		TxID:               "tx-1",
		TxKind:             "trade",
		LedgerSeq:          1,
		PayerAccountID:     "acct-a",
		PayeeAccountID:     "acct-b",
		Amount:             100,
		EntriesDigest:      entriesDigest1,
		AuditSeq:           1,
		AuditHash:          au1.Hash,
	}
	tr1.TransitionHash = statecommit.ComputeTransitionHash(tr1)

	entriesDigest2, err := statecommit.ComputeTransitionEntriesDigest(e3, e4)
	if err != nil {
		t.Fatalf("ComputeTransitionEntriesDigest(2): %v", err)
	}
	tr2 := statecommit.LedgerTransition{
		Context:            snap0.Context,
		PrevCommitmentHash: commit1.CommitmentHash,
		NextCommitmentHash: commit2.CommitmentHash,
		TxID:               "tx-2",
		TxKind:             "trade",
		LedgerSeq:          2,
		PayerAccountID:     "acct-a",
		PayeeAccountID:     "acct-b",
		Amount:             50,
		EntriesDigest:      entriesDigest2,
		AuditSeq:           2,
		AuditHash:          au2.Hash,
	}
	tr2.TransitionHash = statecommit.ComputeTransitionHash(tr2)
	if err := statecommit.VerifyTransitionChain(commit0.CommitmentHash, snap0.Context, []statecommit.LedgerTransition{tr1, tr2}); err != nil {
		t.Fatalf("VerifyTransitionChain: %v", err)
	}
	assertJSONValidates(t, transitionSchema, "statecommit.LedgerTransition/1", tr1)
	assertJSONValidates(t, transitionSchema, "statecommit.LedgerTransition/2", tr2)

	// 2. statecommit: SignedCheckpointBundle & QuorumCheckpointBundle against checkpoint-bundle-v1.schema.json.
	w1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x41), "witness-01")
	defer w1.Close()
	w2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x42), "witness-02")
	defer w2.Close()

	bundlePayload := statecommit.CheckpointBundlePayload{
		ProtocolVersion: statecommit.ProtocolVersionV1,
		DBID:            "0123456789abcdef",
		CheckpointSeq:   1,
		PrevBundleHash:  "",
		BackupSeq:       1,
		CreatedAtMs:     t0,
		Scopes: []statecommit.BundleScopeCommitment{
			{ScopeID: "", AuditSeq: 1, AuditHash: au1.Hash, LedgerSeq: 0, StateCommitmentHash: ""},
			{ScopeID: netID, AuditSeq: 2, AuditHash: au2.Hash, LedgerSeq: 2, StateCommitmentHash: commit2.CommitmentHash},
			{ScopeID: netID2, AuditSeq: 0, AuditHash: "", LedgerSeq: 0, StateCommitmentHash: ""},
		},
	}
	sb1, err := w1.SignBundle(bundlePayload)
	if err != nil {
		t.Fatalf("SignBundle(1): %v", err)
	}
	sb2, err := w2.SignBundle(bundlePayload)
	if err != nil {
		t.Fatalf("SignBundle(2): %v", err)
	}
	qb := statecommit.NewQuorumCheckpointBundle(bundlePayload)
	if err := qb.PushSigned(sb1); err != nil {
		t.Fatal(err)
	}
	if err := qb.PushSigned(sb2); err != nil {
		t.Fatal(err)
	}
	assertJSONValidates(t, signedBundleSchema, "statecommit.SignedCheckpointBundle", sb1)
	assertJSONValidates(t, quorumBundleSchema, "statecommit.QuorumCheckpointBundle", qb)

	// 3. disclosure: WitnessGossipObservation & EquivocationProof against witness-gossip-v1.schema.json.
	gSeed1 := paritySeed(0x71)
	gSeed2 := paritySeed(0x72)
	gSeed3 := paritySeed(0x73)
	gw1, err := disclosure.NewEd25519WitnessCosigner("witness-01", gSeed1[:])
	if err != nil {
		t.Fatal(err)
	}
	defer gw1.Close()
	gw2, err := disclosure.NewEd25519WitnessCosigner("witness-02", gSeed2[:])
	if err != nil {
		t.Fatal(err)
	}
	defer gw2.Close()
	gw3, err := disclosure.NewEd25519WitnessCosigner("witness-03", gSeed3[:])
	if err != nil {
		t.Fatal(err)
	}
	defer gw3.Close()

	gCoord, err := disclosure.NewQuorumWitnessCoordinator(2, []disclosure.TrustedWitness{
		{WitnessID: gw1.WitnessID(), PublicKey: gw1.PublicKey()},
		{WitnessID: gw2.WitnessID(), PublicKey: gw2.PublicKey()},
		{WitnessID: gw3.WitnessID(), PublicKey: gw3.PublicKey()},
	})
	if err != nil {
		t.Fatal(err)
	}
	gKeys := make(map[string]statecommit.Ed25519PublicKey, 3)
	for _, gw := range []*disclosure.Ed25519WitnessCosigner{gw1, gw2, gw3} {
		rawPK := gw.PublicKey()
		pk, err := statecommit.ParseEd25519PublicKey(rawPK[:])
		if err != nil {
			t.Fatal(err)
		}
		gKeys[gw.WitnessID()] = pk
	}

	scopeSalt := paritySeed(0x74)
	blindedScope, err := disclosure.BlindedScopeID(netID, scopeSalt[:])
	if err != nil {
		t.Fatal(err)
	}
	sumA := disclosure.WitnessCheckpointSummary{
		SchemaVersion:  disclosure.WitnessAnchorSchemaV1,
		BlindedScopeID: blindedScope,
		AuditSeq:       2,
		AuditHash:      au2.Hash,
		LedgerSeq:      2,
		BackupSeq:      1,
		StateRoot:      commit2.CommitmentHash,
		CreatedAtMs:    t0 + 1000,
	}
	sumB := sumA
	sumB.AuditHash = strings.Repeat("e", 64)

	recA, err := gCoord.Collect(sumA, []disclosure.WitnessCosigner{gw1, gw2})
	if err != nil {
		t.Fatal(err)
	}
	recB, err := gCoord.Collect(sumB, []disclosure.WitnessCosigner{gw2, gw3})
	if err != nil {
		t.Fatal(err)
	}
	obsA, err := disclosure.SignGossipObservation(gw1, recA, t0+2000)
	if err != nil {
		t.Fatal(err)
	}
	obsB, err := disclosure.SignGossipObservation(gw3, recB, t0+2500)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONValidates(t, witnessGossipSchema, "disclosure.WitnessGossipObservation/A", obsA)
	assertJSONValidates(t, witnessGossipSchema, "disclosure.WitnessGossipObservation/B", obsB)

	gRec, err := disclosure.ReconcileWitnessGossip([]disclosure.WitnessGossipObservation{obsA, obsB}, gKeys, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip: %v", err)
	}
	if gRec.Consistent || len(gRec.Equivocations) != 1 {
		t.Fatalf("expected 1 gossip equivocation, got %+v", gRec)
	}
	assertJSONValidates(t, witnessGossipSchema, "disclosure.EquivocationProof", gRec.Equivocations[0])

	// 4. verifyevidence: VerifyExportPackage, VerifySQLiteSnapshot, AnalyzeCheckpointForks, DetectChainFork.
	env := tu.NewEnv(t)
	founder := env.Person("founder-r2@example.org")
	net, _ := env.Network(founder, "r2-export-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 50000
	})
	alice, aliceM := env.Member(founder, net, "alice-r2@example.org")
	bob, bobM := env.Member(founder, net, "bob-r2@example.org")
	env.Trade(net.ID, alice, bob, aliceM, bobM, 1500)

	zipPath := filepath.Join(t.TempDir(), "export-full.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zs := service.NewZipSink(f)
	if _, err := env.Svc.Export(env.Ctx, founder, net.ID, service.ExportFull, service.FormatJSON, zs); err != nil {
		_ = zs.Close()
		_ = f.Close()
		t.Fatalf("service.Export: %v", err)
	}
	if err := zs.Close(); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	expOK := verifyevidence.VerifyExportPackage(zipPath, verifyevidence.ExportVerifyOptions{})
	if !expOK.OK {
		t.Fatalf("VerifyExportPackage OK failed: %+v", expOK)
	}
	assertJSONValidates(t, resultSchema, "VerifyExportPackage/OK", expOK)

	expBad := verifyevidence.VerifyExportPackage(filepath.Join(t.TempDir(), "missing.zip"), verifyevidence.ExportVerifyOptions{})
	if expBad.OK {
		t.Fatal("VerifyExportPackage on missing archive must fail")
	}
	assertJSONValidates(t, resultSchema, "VerifyExportPackage/Failed", expBad)

	// Real SQLite DB verified strictly read-only via VerifySQLiteSnapshot.
	dbPath := filepath.Join(t.TempDir(), "schema-check.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	clk := fixedTestClock{t: time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("service.New: %v", err)
	}
	pAdmin, err := svc.RegisterPerson(context.Background(), service.RegisterInput{Login: "sq-admin@example.org", Password: "correct horse battery"})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	adminActor := domain.Actor{PersonID: pAdmin.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	sqNet, _, err := svc.CreateNetwork(context.Background(), adminActor, service.CreateNetworkInput{
		Name: "SQLite Net", Slug: "sqlite-net", CreatorDisplayName: "Admin",
	})
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	sqNet, err = svc.ActivateNetwork(context.Background(), adminActor, sqNet.ID)
	if err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	sqOK := verifyevidence.VerifySQLiteSnapshot(dbPath, verifyevidence.SQLiteVerifyOptions{
		NetworkID:      sqNet.ID,
		InstanceID:     instID,
		CheckAdmin:     true,
		EmitCommitment: true,
	})
	if !sqOK.OK {
		t.Fatalf("VerifySQLiteSnapshot OK failed: %+v", sqOK)
	}
	assertJSONValidates(t, resultSchema, "VerifySQLiteSnapshot/OK", sqOK)

	sqBad := verifyevidence.VerifySQLiteSnapshot(dbPath, verifyevidence.SQLiteVerifyOptions{
		NetworkID: "nonexistent-network-id",
	})
	if sqBad.OK {
		t.Fatal("VerifySQLiteSnapshot for nonexistent network must fail")
	}
	assertJSONValidates(t, resultSchema, "VerifySQLiteSnapshot/Failed", sqBad)

	// AnalyzeCheckpointForks (compatible + forked) and DetectChainFork (compatible + forked).
	veQuorum, err := verifyevidence.NewQuorumCheckpointVerifier(2, map[string]string{
		w1.SignerID(): w1.PublicKey().Hex(),
		w2.SignerID(): w2.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}
	makeObs := func(seq int64, hash string) verifyevidence.CheckpointObservation {
		p := statecommit.CheckpointPayload{NetworkID: netID, AuditSeq: seq, AuditHash: hash, LedgerSeq: 1, BackupSeq: 1, CreatedAtMs: t0 + seq*1000}
		s1, _ := w1.SignCheckpoint(p)
		s2, _ := w2.SignCheckpoint(p)
		return verifyevidence.CheckpointObservation{
			Source: "witness-quorum",
			Payload: verifyevidence.CheckpointPayload{
				NetworkID: p.NetworkID, AuditSeq: p.AuditSeq, AuditHash: p.AuditHash,
				LedgerSeq: p.LedgerSeq, BackupSeq: p.BackupSeq, CreatedAtMs: p.CreatedAtMs,
			},
			Attestations: []verifyevidence.CheckpointAttestation{
				{SignerID: s1.SignerID, SignatureHex: s1.SignatureHex},
				{SignerID: s2.SignerID, SignatureHex: s2.SignatureHex},
			},
		}
	}
	cpObs1 := makeObs(1, au1.Hash)
	cpObs2 := makeObs(2, au2.Hash)
	cpObs2Fork := makeObs(2, strings.Repeat("d", 64))

	forkOK := verifyevidence.AnalyzeCheckpointForks([]verifyevidence.CheckpointObservation{cpObs2, cpObs1}, veQuorum)
	if forkOK.ForkDetected || !forkOK.Result.OK {
		t.Fatalf("AnalyzeCheckpointForks compatible failed: %+v", forkOK)
	}
	assertJSONValidates(t, resultSchema, "AnalyzeCheckpointForks/OK", forkOK.Result)

	forkBad := verifyevidence.AnalyzeCheckpointForks([]verifyevidence.CheckpointObservation{cpObs1, cpObs2, cpObs2Fork}, veQuorum)
	if !forkBad.ForkDetected || forkBad.Result.OK {
		t.Fatalf("AnalyzeCheckpointForks fork expected failure, got %+v", forkBad)
	}
	assertJSONValidates(t, resultSchema, "AnalyzeCheckpointForks/Forked", forkBad.Result)

	au2Fork := makeConformanceAuditEvent("au-r2-2-fork", netID, 2, au1.Hash, t0+1500)
	chainOK := verifyevidence.DetectChainFork([]verifyevidence.AuditEventSnapshot{au1}, []verifyevidence.AuditEventSnapshot{au1, au2})
	if chainOK.ForkDetected || !chainOK.Result.OK {
		t.Fatalf("DetectChainFork compatible failed: %+v", chainOK)
	}
	assertJSONValidates(t, resultSchema, "DetectChainFork/OK", chainOK.Result)

	chainFork := verifyevidence.DetectChainFork([]verifyevidence.AuditEventSnapshot{au1, au2}, []verifyevidence.AuditEventSnapshot{au1, au2Fork})
	if !chainFork.ForkDetected || chainFork.Result.OK {
		t.Fatalf("DetectChainFork fork expected failure, got %+v", chainFork)
	}
	assertJSONValidates(t, resultSchema, "DetectChainFork/Forked", chainFork.Result)
}

type fixedTestClock struct{ t time.Time }

func (c fixedTestClock) Now() time.Time { return c.t }

// TestRound2EndToEndMultiTenantTrustMinimizationWorkflow executes the full
// Round 2 cross-swarm workflow:
//  1. Create a real Circula SQLite DB with 2 active networks and settled trades.
//  2. Extract both networks strictly read-only via verifyevidence.LoadSQLiteSnapshot.
//  3. Build statecommit.StateCommitment for both networks and sign a multi-scope
//     QuorumCheckpointBundle (circula.checkpoint.bundle.v1).
//  4. Verify VerifyBundleProgression & VerifyQuorumBundleProgression catch tenant deletion.
//  5. Build & verify disclosure.BuildSelectiveBalanceDisclosure and BuildPublicConservationBundle.
//  6. Verify disclosure.ValidateBoundaryCrossing and disclosure.AnalyzeCorrelationRisk.
//  7. Simulate witness gossip split-view, generate & verify portable EquivocationProof.
func TestRound2EndToEndMultiTenantTrustMinimizationWorkflow(t *testing.T) {
	resultSchema := compileProtocolSchema(t, "verification-result.schema.json", "")
	quorumBundleSchema := compileProtocolSchema(t, "checkpoint-bundle-v1.schema.json", "/$defs/QuorumCheckpointBundle")
	stateCommitSchema := compileProtocolSchema(t, "state-commitment-v1.schema.json", "/$defs/StateCommitment")
	disclosureSchema := compileProtocolSchema(t, "disclosure-bundle.schema.json", "")
	witnessGossipSchema := compileProtocolSchema(t, "witness-gossip-v1.schema.json", "")

	// 1. Build a real 2-network Circula SQLite DB via internal/store + internal/service.
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "multi-tenant-r2.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	clk := fixedTestClock{t: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("service.New: %v", err)
	}

	var keyCounter int
	nextKey := func() string {
		keyCounter++
		return "r2-e2e-key-" + string(rune('a'+keyCounter/26)) + string(rune('a'+keyCounter%26))
	}
	regPerson := func(login string) domain.Actor {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"})
		if err != nil {
			t.Fatalf("RegisterPerson(%s): %v", login, err)
		}
		return domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	}
	invite := func(adm domain.Actor, netID, login string) (domain.Actor, *domain.Member) {
		a := regPerson(login)
		tok, _, err := svc.CreateInvitation(ctx, adm, netID, service.InviteInput{})
		if err != nil {
			t.Fatalf("CreateInvitation: %v", err)
		}
		m, err := svc.RedeemInvitation(ctx, a, tok, login)
		if err != nil {
			t.Fatalf("RedeemInvitation: %v", err)
		}
		return a, m
	}
	doTrade := func(netID string, payer, payee domain.Actor, payeeM *domain.Member, amt int64) {
		prop, err := svc.ProposeTransaction(ctx, payer, netID, service.ProposeInput{
			CounterpartyID: payeeM.ID, Direction: service.ProposerPays, Amount: amt, IdempotencyKey: nextKey(),
		})
		if err != nil {
			t.Fatalf("ProposeTransaction: %v", err)
		}
		if _, err := svc.AcceptTransaction(ctx, payee, netID, service.TxRef{TxID: prop.ID, IdempotencyKey: nextKey()}); err != nil {
			t.Fatalf("AcceptTransaction: %v", err)
		}
	}

	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 50000
	pol.ResponsePeriodDays = 0

	adm1 := regPerson("adm1@coop.test")
	net1, _, err := svc.CreateNetwork(ctx, adm1, service.CreateNetworkInput{
		Name: "Coop Alpha", Slug: "coop-alpha", Policy: &pol, CreatorDisplayName: "Admin1",
	})
	if err != nil {
		t.Fatal(err)
	}
	net1, err = svc.ActivateNetwork(ctx, adm1, net1.ID)
	if err != nil {
		t.Fatal(err)
	}
	alice, aliceM := invite(adm1, net1.ID, "alice@coop.test")
	bob, bobM := invite(adm1, net1.ID, "bob@coop.test")
	doTrade(net1.ID, alice, bob, bobM, 1250)

	adm2 := regPerson("adm2@coop.test")
	net2, _, err := svc.CreateNetwork(ctx, adm2, service.CreateNetworkInput{
		Name: "Coop Beta", Slug: "coop-beta", Policy: &pol, CreatorDisplayName: "Admin2",
	})
	if err != nil {
		t.Fatal(err)
	}
	net2, err = svc.ActivateNetwork(ctx, adm2, net2.ID)
	if err != nil {
		t.Fatal(err)
	}
	carol, _ := invite(adm2, net2.ID, "carol@coop.test")
	dave, daveM := invite(adm2, net2.ID, "dave@coop.test")
	doTrade(net2.ID, carol, dave, daveM, 800)

	if err := st.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	// 2. Strictly read-only extraction via verifyevidence.LoadSQLiteSnapshot for BOTH networks.
	const instID = "inst-r2-e2e"
	snapData1, err := verifyevidence.LoadSQLiteSnapshot(dbPath, net1.ID)
	if err != nil {
		t.Fatalf("LoadSQLiteSnapshot(net1): %v", err)
	}
	snapData2, err := verifyevidence.LoadSQLiteSnapshot(dbPath, net2.ID)
	if err != nil {
		t.Fatalf("LoadSQLiteSnapshot(net2): %v", err)
	}
	if snapData1.DBID == "" || snapData1.DBID != snapData2.DBID {
		t.Fatalf("expected matching non-empty DBID across tenants, got %q vs %q", snapData1.DBID, snapData2.DBID)
	}

	for label, nid := range map[string]string{"net1": net1.ID, "net2": net2.ID} {
		vRes := verifyevidence.VerifySQLiteSnapshot(dbPath, verifyevidence.SQLiteVerifyOptions{
			NetworkID: nid, InstanceID: instID, CheckAdmin: true, EmitCommitment: true,
		})
		if !vRes.OK {
			t.Fatalf("VerifySQLiteSnapshot(%s) failed: %+v", label, vRes)
		}
		assertJSONValidates(t, resultSchema, "R2E2E/SQLite/"+label, vRes)
	}

	// 3. Build statecommit.StateCommitment for both networks + multi-scope QuorumCheckpointBundle.
	in1 := snapData1.StateInput
	in1.Context.InstanceID = instID
	commit1, err := statecommit.BuildStateCommitment(in1)
	if err != nil {
		t.Fatalf("BuildStateCommitment(net1): %v", err)
	}
	assertJSONValidates(t, stateCommitSchema, "R2E2E/StateCommitment/net1", commit1)

	in2 := snapData2.StateInput
	in2.Context.InstanceID = instID
	commit2, err := statecommit.BuildStateCommitment(in2)
	if err != nil {
		t.Fatalf("BuildStateCommitment(net2): %v", err)
	}
	assertJSONValidates(t, stateCommitSchema, "R2E2E/StateCommitment/net2", commit2)

	// Extract platform audit head (if any) from AllAuditEvents.
	var platSeq int64
	var platHash string
	for _, ev := range snapData1.AllAuditEvents {
		if ev.NetworkID == "" && ev.Seq > platSeq {
			platSeq = ev.Seq
			platHash = ev.Hash
		}
	}

	scopes1 := []statecommit.BundleScopeCommitment{
		{ScopeID: "", AuditSeq: platSeq, AuditHash: platHash, LedgerSeq: 0, StateCommitmentHash: ""},
		{ScopeID: net1.ID, AuditSeq: commit1.AuditSeq, AuditHash: commit1.AuditHash, LedgerSeq: commit1.LedgerSeq, StateCommitmentHash: commit1.CommitmentHash},
		{ScopeID: net2.ID, AuditSeq: commit2.AuditSeq, AuditHash: commit2.AuditHash, LedgerSeq: commit2.LedgerSeq, StateCommitmentHash: commit2.CommitmentHash},
	}
	slices.SortFunc(scopes1, func(a, b statecommit.BundleScopeCommitment) int {
		return strings.Compare(a.ScopeID, b.ScopeID)
	})

	nowMs := clk.Now().UnixMilli()
	bundle1Payload := statecommit.CheckpointBundlePayload{
		ProtocolVersion: statecommit.ProtocolVersionV1,
		DBID:            snapData1.DBID,
		CheckpointSeq:   1,
		PrevBundleHash:  "",
		BackupSeq:       1,
		CreatedAtMs:     nowMs,
		Scopes:          scopes1,
	}

	bw1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x81), "witness-01")
	defer bw1.Close()
	bw2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x82), "witness-02")
	defer bw2.Close()
	bw3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x83), "witness-03")
	defer bw3.Close()

	quorumVerifier, err := statecommit.NewEd25519QuorumVerifier([]statecommit.QuorumSigner{
		{SignerID: bw1.SignerID(), PublicKey: bw1.PublicKey()},
		{SignerID: bw2.SignerID(), PublicKey: bw2.PublicKey()},
		{SignerID: bw3.SignerID(), PublicKey: bw3.PublicKey()},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	singleVerifier := statecommit.NewMultiKeyCheckpointVerifier()
	_ = singleVerifier.TryInsert(bw1.SignerID(), bw1.PublicKey())
	_ = singleVerifier.TryInsert(bw2.SignerID(), bw2.PublicKey())

	signQuorumBundle := func(p statecommit.CheckpointBundlePayload) (*statecommit.SignedCheckpointBundle, *statecommit.QuorumCheckpointBundle) {
		s1, err := bw1.SignBundle(p)
		if err != nil {
			t.Fatalf("bw1.SignBundle: %v", err)
		}
		s2, err := bw2.SignBundle(p)
		if err != nil {
			t.Fatalf("bw2.SignBundle: %v", err)
		}
		qb := statecommit.NewQuorumCheckpointBundle(p)
		_ = qb.PushSigned(s1)
		_ = qb.PushSigned(s2)
		return s1, &qb
	}

	sb1, qb1 := signQuorumBundle(bundle1Payload)
	assertJSONValidates(t, quorumBundleSchema, "R2E2E/QuorumCheckpointBundle/1", qb1)
	if _, err := quorumVerifier.VerifyQuorumBundle(qb1); err != nil {
		t.Fatalf("VerifyQuorumBundle(1): %v", err)
	}

	// 4. Verify VerifyBundleProgression & VerifyQuorumBundleProgression catch tenant deletion!
	droppedPayload := bundle1Payload
	droppedPayload.CheckpointSeq = 2
	droppedPayload.PrevBundleHash = statecommit.ComputeBundleHash(bundle1Payload)
	droppedPayload.BackupSeq = 2
	droppedPayload.CreatedAtMs = nowMs + 5000
	droppedPayload.Scopes = make([]statecommit.BundleScopeCommitment, 0, len(scopes1)-1)
	for _, sc := range scopes1 {
		if sc.ScopeID != net2.ID {
			droppedPayload.Scopes = append(droppedPayload.Scopes, sc)
		}
	}
	sbDrop, qbDrop := signQuorumBundle(droppedPayload)
	if err := statecommit.VerifyBundleProgression(sb1, sbDrop, singleVerifier); !errors.Is(err, statecommit.ErrBundleScopeDeleted) {
		t.Fatalf("VerifyBundleProgression tenant deletion err = %v, want ErrBundleScopeDeleted", err)
	}
	if err := statecommit.VerifyQuorumBundleProgression(qb1, qbDrop, quorumVerifier); !errors.Is(err, statecommit.ErrBundleScopeDeleted) {
		t.Fatalf("VerifyQuorumBundleProgression tenant deletion err = %v, want ErrBundleScopeDeleted", err)
	}

	// 5. Build & verify disclosure.BuildSelectiveBalanceDisclosure & BuildPublicConservationBundle.
	scp1, err := statecommit.NewStateCheckpointPayload(commit1, 1, nowMs)
	if err != nil {
		t.Fatal(err)
	}
	s1CP, _ := bw1.SignStateCheckpoint(scp1)
	s2CP, _ := bw2.SignStateCheckpoint(scp1)
	qcp1 := statecommit.NewQuorumStateCheckpoint(scp1)
	_ = qcp1.PushSigned(s1CP)
	_ = qcp1.PushSigned(s2CP)

	issuerSeed := paritySeed(0x84)
	issuer, err := disclosure.NewBundleSigner("issuer-r2-e2e", issuerSeed[:])
	if err != nil {
		t.Fatal(err)
	}
	defer issuer.Close()

	pseudoMaterial := paritySeed(0x85)
	net1ScopeSalt := paritySeed(0x86)
	net1CommitID, err := disclosure.BlindedScopeID(net1.ID, net1ScopeSalt[:])
	if err != nil {
		t.Fatal(err)
	}

	// Locate Alice's account in snapData1.Snapshot.Accounts.
	var aliceAcctID string
	for _, acct := range snapData1.Snapshot.Accounts {
		if acct.MemberID == aliceM.ID {
			aliceAcctID = acct.ID
			break
		}
	}
	if aliceAcctID == "" {
		t.Fatal("failed to find Alice's account in extracted SQLite snapshot")
	}
	effLimit := int64(50000)

	balProofA, err := disclosure.BuildSelectiveBalanceDisclosure(disclosure.SelectiveBalanceRequest{
		Snapshot:               in1,
		AccountID:              aliceAcctID,
		EffectiveLimit:         &effLimit,
		AsOfMs:                 nowMs,
		QuorumCheckpoint:       &qcp1,
		Signer:                 issuer,
		Audience:               "auditor-a.coop.test",
		PseudonymScopeMaterial: pseudoMaterial[:],
		NetworkScopeSalt:       net1ScopeSalt[:],
		DiscloseFields:         []string{"pseudonym", "balance", "effective_limit", "ledger_seq"},
		Authz: disclosure.DisclosureAuthzRequest{
			Purpose:         disclosure.PurposeBalanceAttestation,
			NetworkID:       net1.ID,
			Audience:        "auditor-a.coop.test",
			IssuedAtMs:      nowMs,
			ExpiresAtMs:     nowMs + 3600000,
			NowMs:           nowMs + 1000,
			Nonce:           "r2-e2e-bal-nonce-0001",
			RequestedFields: []string{"pseudonym", "balance", "effective_limit", "ledger_seq"},
			Authenticated:   true,
			ActorRole:       disclosure.RoleMember,
			ActorStatus:     disclosure.StatusActive,
			ActorMemberID:   aliceM.ID,
			ActorNetworkID:  net1.ID,
			SubjectMemberID: aliceM.ID,
			SubjectConsent:  true,
		},
	})
	if err != nil {
		t.Fatalf("BuildSelectiveBalanceDisclosure(A): %v", err)
	}
	assertJSONValidates(t, disclosureSchema, "R2E2E/SelectiveBalanceDisclosure", &balProofA.Bundle)

	if err := disclosure.VerifySelectiveBalanceDisclosure(balProofA, disclosure.VerifySelectiveProofOptions{
		BundleOpts: disclosure.VerifyBundleOptions{
			ExpectedAudience:            "auditor-a.coop.test",
			ExpectedNetworkCommitmentID: net1CommitID,
			ExpectedIssuerID:            "issuer-r2-e2e",
			NowMs:                       nowMs + 2000,
			PublicKey:                   issuer.PublicKey(),
		},
		QuorumVerifier:        quorumVerifier,
		ExpectedDomainContext: &in1.Context,
	}); err != nil {
		t.Fatalf("VerifySelectiveBalanceDisclosure: %v", err)
	}

	consBundle, err := disclosure.BuildPublicConservationBundle(in1, qcp1, net1ScopeSalt[:])
	if err != nil {
		t.Fatalf("BuildPublicConservationBundle: %v", err)
	}
	if _, err := disclosure.VerifyPublicConservationBundle(consBundle, quorumVerifier, &in1.Context); err != nil {
		t.Fatalf("VerifyPublicConservationBundle: %v", err)
	}

	// 6. Verify ValidateBoundaryCrossing & AnalyzeCorrelationRisk.
	cleanWitnessPayload := map[string]any{
		"schema_version":   disclosure.WitnessAnchorSchemaV1,
		"blinded_scope_id": net1CommitID,
		"audit_seq":        commit1.AuditSeq,
		"audit_hash":       commit1.AuditHash,
		"ledger_seq":       commit1.LedgerSeq,
		"backup_seq":       int64(1),
		"state_root":       commit1.CommitmentHash,
		"created_at_ms":    nowMs,
	}
	if res := disclosure.ValidateBoundaryCrossing(disclosure.TB2ToTB7BlindedWitness, cleanWitnessPayload); !res.Allowed {
		t.Fatalf("clean blinded witness payload rejected at TB2ToTB7BlindedWitness: %+v", res)
	}
	leakyWitnessPayload := map[string]any{
		"schema_version":   disclosure.WitnessAnchorSchemaV1,
		"blinded_scope_id": net1CommitID,
		"network_id":       net1.ID, // forbidden raw network UUIDv7 at blinded witness boundary!
		"email":            "alice@coop.test",
	}
	if res := disclosure.ValidateBoundaryCrossing(disclosure.TB2ToTB7BlindedWitness, leakyWitnessPayload); res.Allowed || len(res.Violations) < 2 {
		t.Fatalf("expected >= 2 boundary violations for leaky witness payload, got %+v", res)
	}

	// Build a second clean balance disclosure to a distinct audience with distinct issued_at_ms and fresh salts/nonce.
	balProofB, err := disclosure.BuildSelectiveBalanceDisclosure(disclosure.SelectiveBalanceRequest{
		Snapshot:               in1,
		AccountID:              aliceAcctID,
		EffectiveLimit:         &effLimit,
		AsOfMs:                 nowMs + 5000,
		QuorumCheckpoint:       &qcp1,
		Signer:                 issuer,
		Audience:               "auditor-b.coop.test",
		PseudonymScopeMaterial: pseudoMaterial[:],
		NetworkScopeSalt:       net1ScopeSalt[:],
		DiscloseFields:         []string{"pseudonym", "balance", "ledger_seq"},
		Authz: disclosure.DisclosureAuthzRequest{
			Purpose:         disclosure.PurposeBalanceAttestation,
			NetworkID:       net1.ID,
			Audience:        "auditor-b.coop.test",
			IssuedAtMs:      nowMs + 5000,
			ExpiresAtMs:     nowMs + 3605000,
			NowMs:           nowMs + 6000,
			Nonce:           "r2-e2e-bal-nonce-0002",
			RequestedFields: []string{"pseudonym", "balance", "ledger_seq"},
			Authenticated:   true,
			ActorRole:       disclosure.RoleMember,
			ActorStatus:     disclosure.StatusActive,
			ActorMemberID:   aliceM.ID,
			ActorNetworkID:  net1.ID,
			SubjectMemberID: aliceM.ID,
			SubjectConsent:  true,
		},
	})
	if err != nil {
		t.Fatalf("BuildSelectiveBalanceDisclosure(B): %v", err)
	}
	cleanCorr := disclosure.AnalyzeCorrelationRisk([]disclosure.DisclosureBundle{balProofA.Bundle, balProofB.Bundle})
	if !cleanCorr.Pass || cleanCorr.HasCritical || cleanCorr.HasHigh {
		t.Fatalf("expected clean correlation report for distinct audiences & fresh nonces, got %+v", cleanCorr)
	}
	// Replaying the same bundle (reused nonce + reused salts) MUST fail AnalyzeCorrelationRisk!
	replayedCorr := disclosure.AnalyzeCorrelationRisk([]disclosure.DisclosureBundle{balProofA.Bundle, balProofA.Bundle})
	if replayedCorr.Pass || !replayedCorr.HasCritical || !replayedCorr.HasHigh {
		t.Fatalf("expected critical+high correlation findings on replayed bundle, got %+v", replayedCorr)
	}

	// 7. Simulate witness gossip split-view -> generate & verify portable EquivocationProof!
	gs1, gs2, gs3 := paritySeed(0x91), paritySeed(0x92), paritySeed(0x93)
	gw1, _ := disclosure.NewEd25519WitnessCosigner("witness-01", gs1[:])
	defer gw1.Close()
	gw2, _ := disclosure.NewEd25519WitnessCosigner("witness-02", gs2[:])
	defer gw2.Close()
	gw3, _ := disclosure.NewEd25519WitnessCosigner("witness-03", gs3[:])
	defer gw3.Close()

	gCoord, err := disclosure.NewQuorumWitnessCoordinator(2, []disclosure.TrustedWitness{
		{WitnessID: gw1.WitnessID(), PublicKey: gw1.PublicKey()},
		{WitnessID: gw2.WitnessID(), PublicKey: gw2.PublicKey()},
		{WitnessID: gw3.WitnessID(), PublicKey: gw3.PublicKey()},
	})
	if err != nil {
		t.Fatal(err)
	}
	gKeys := make(map[string]statecommit.Ed25519PublicKey, 3)
	for _, gw := range []*disclosure.Ed25519WitnessCosigner{gw1, gw2, gw3} {
		rawPK := gw.PublicKey()
		pk, err := statecommit.ParseEd25519PublicKey(rawPK[:])
		if err != nil {
			t.Fatal(err)
		}
		gKeys[gw.WitnessID()] = pk
	}

	honestSummary := disclosure.WitnessCheckpointSummary{
		SchemaVersion:  disclosure.WitnessAnchorSchemaV1,
		BlindedScopeID: net1CommitID,
		AuditSeq:       commit1.AuditSeq,
		AuditHash:      commit1.AuditHash,
		LedgerSeq:      commit1.LedgerSeq,
		BackupSeq:      1,
		StateRoot:      commit1.CommitmentHash,
		CreatedAtMs:    nowMs,
	}
	forkedSummary := honestSummary
	forkedSummary.StateRoot = strings.Repeat("a", 64)

	recHonest, err := gCoord.Collect(honestSummary, []disclosure.WitnessCosigner{gw1, gw2})
	if err != nil {
		t.Fatal(err)
	}
	recForked, err := gCoord.Collect(forkedSummary, []disclosure.WitnessCosigner{gw2, gw3})
	if err != nil {
		t.Fatal(err)
	}
	obsHonest, err := disclosure.SignGossipObservation(gw1, recHonest, nowMs+1000)
	if err != nil {
		t.Fatal(err)
	}
	obsForked, err := disclosure.SignGossipObservation(gw3, recForked, nowMs+2000)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONValidates(t, witnessGossipSchema, "R2E2E/GossipObs/Honest", obsHonest)
	assertJSONValidates(t, witnessGossipSchema, "R2E2E/GossipObs/Forked", obsForked)

	gossipRes, err := disclosure.ReconcileWitnessGossip([]disclosure.WitnessGossipObservation{obsHonest, obsForked}, gKeys, 2)
	if err != nil {
		t.Fatalf("ReconcileWitnessGossip: %v", err)
	}
	if gossipRes.Consistent || len(gossipRes.Equivocations) != 1 || gossipRes.Equivocations[0].Kind != disclosure.EquivocationKindStateRoot {
		t.Fatalf("expected 1 state_root_equivocation proof, got %+v", gossipRes)
	}
	eqProof := gossipRes.Equivocations[0]
	assertJSONValidates(t, witnessGossipSchema, "R2E2E/EquivocationProof", eqProof)

	if err := disclosure.VerifyEquivocationProof(eqProof, gKeys, 2); err != nil {
		t.Fatalf("VerifyEquivocationProof failed on valid split-view proof: %v", err)
	}
	// Negative control: identical honest records must be rejected as false accusation.
	falseAccusation := eqProof
	falseAccusation.RecordB = eqProof.RecordA
	if err := disclosure.VerifyEquivocationProof(falseAccusation, gKeys, 2); !errors.Is(err, disclosure.ErrNoEquivocationContradiction) {
		t.Fatalf("false accusation err = %v, want ErrNoEquivocationContradiction", err)
	}
}
