package verifyevidence

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestVerifySelectiveInclusionAllTreeSizesAndIndices(t *testing.T) {
	const domainTag = "circula.entry.v1"
	for _, treeSize := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 13} {
		payloads := make([][]byte, treeSize)
		leaves := make([][32]byte, treeSize)
		for i := 0; i < treeSize; i++ {
			payloads[i] = []byte(fmt.Sprintf(`{"entry_id":"ent-%d","amount":%d}`, i, (i+1)*10))
			leaves[i] = HashMerkleLeaf(domainTag, payloads[i])
		}
		wantRoot, err := ComputeMerkleRoot(leaves)
		if err != nil {
			t.Fatalf("treeSize=%d ComputeMerkleRoot: %v", treeSize, err)
		}
		for idx := 0; idx < treeSize; idx++ {
			root, path, err := BuildMerkleInclusionProof(leaves, uint64(idx))
			if err != nil {
				t.Fatalf("treeSize=%d idx=%d build proof: %v", treeSize, idx, err)
			}
			if root != wantRoot {
				t.Fatalf("treeSize=%d idx=%d root mismatch", treeSize, idx)
			}
			bundle := SelectiveInclusionBundle{
				SchemaVersion:    EvidenceSchemaVersion,
				Scope:            "net-1",
				CommittedRoot:    hex.EncodeToString(root[:]),
				LeafIndex:        uint64(idx),
				TreeSize:         uint64(treeSize),
				LeafDomain:       domainTag,
				DisclosedPayload: payloads[idx],
				AuditPath:        path,
			}
			res := VerifySelectiveInclusion(bundle, nil)
			if !res.OK {
				t.Fatalf("treeSize=%d idx=%d failed: %+v", treeSize, idx, res.Failures)
			}
			if res.Stats["unrelated_rows_required"] != 0 {
				t.Errorf("unrelated_rows_required = %d, want 0", res.Stats["unrelated_rows_required"])
			}
		}
	}
}

func TestVerifySelectiveInclusionTamperingAndCheckpoints(t *testing.T) {
	const domainTag = "circula.entry.v1"
	payloads := [][]byte{
		[]byte(`{"entry_id":"ent-0","amount":-100}`),
		[]byte(`{"entry_id":"ent-1","amount":100}`),
		[]byte(`{"entry_id":"ent-2","amount":-50}`),
		[]byte(`{"entry_id":"ent-3","amount":50}`),
		[]byte(`{"entry_id":"ent-4","amount":-25}`),
	}
	leaves := make([][32]byte, len(payloads))
	for i, p := range payloads {
		leaves[i] = HashMerkleLeaf(domainTag, p)
	}
	root, path, err := BuildMerkleInclusionProof(leaves, 2)
	if err != nil {
		t.Fatal(err)
	}
	rootHex := hex.EncodeToString(root[:])

	baseBundle := func() SelectiveInclusionBundle {
		return SelectiveInclusionBundle{
			SchemaVersion:    EvidenceSchemaVersion,
			Scope:            "net-1",
			CommittedRoot:    rootHex,
			LeafIndex:        2,
			TreeSize:         uint64(len(payloads)),
			LeafDomain:       domainTag,
			DisclosedPayload: append([]byte(nil), payloads[2]...),
			AuditPath:        append([]string(nil), path...),
		}
	}

	t.Run("tampered_payload", func(t *testing.T) {
		b := baseBundle()
		b.DisclosedPayload = []byte(`{"entry_id":"ent-2","amount":-51}`)
		res := VerifySelectiveInclusion(b, nil)
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected E_SELECTIVE_PROOF_INVALID, got %+v", res)
		}
	})

	t.Run("wrong_leaf_domain", func(t *testing.T) {
		b := baseBundle()
		b.LeafDomain = "circula.other.v1"
		res := VerifySelectiveInclusion(b, nil)
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected E_SELECTIVE_PROOF_INVALID, got %+v", res)
		}
	})

	t.Run("wrong_leaf_index", func(t *testing.T) {
		b := baseBundle()
		b.LeafIndex = 3
		res := VerifySelectiveInclusion(b, nil)
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected E_SELECTIVE_PROOF_INVALID, got %+v", res)
		}
	})

	t.Run("truncated_audit_path", func(t *testing.T) {
		b := baseBundle()
		b.AuditPath = b.AuditPath[:len(b.AuditPath)-1]
		res := VerifySelectiveInclusion(b, nil)
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected E_SELECTIVE_PROOF_INVALID, got %+v", res)
		}
	})

	t.Run("extra_sibling_in_audit_path", func(t *testing.T) {
		b := baseBundle()
		b.AuditPath = append(b.AuditPath, strings.Repeat("a", 64))
		res := VerifySelectiveInclusion(b, nil)
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected E_SELECTIVE_PROOF_INVALID, got %+v", res)
		}
	})

	t.Run("bound_to_quorum_checkpoint_achieves_quorum_attested", func(t *testing.T) {
		b := baseBundle()
		b.ExternalCheckpoint = &CheckpointObservation{
			Source: "quorum-witness",
			Payload: CheckpointPayload{
				NetworkID: "net-1", AuditSeq: 5, AuditHash: rootHex, LedgerSeq: 3, BackupSeq: 1,
			},
		}
		res := VerifySelectiveInclusionWithVerifier(b, nil, stubSigVerifier{quorum: true})
		if !res.OK || res.GuaranteeLevel != GuaranteeQuorumAttested {
			t.Fatalf("expected OK quorum_attested, got %+v", res)
		}
	})

	t.Run("mismatched_external_checkpoint_root", func(t *testing.T) {
		b := baseBundle()
		b.ExternalCheckpoint = &CheckpointObservation{
			Source: "quorum-witness",
			Payload: CheckpointPayload{
				NetworkID: "net-1", AuditSeq: 5, AuditHash: strings.Repeat("0", 64), LedgerSeq: 3, BackupSeq: 1,
			},
		}
		res := VerifySelectiveInclusionWithVerifier(b, nil, stubSigVerifier{quorum: true})
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected E_SELECTIVE_PROOF_INVALID on checkpoint root mismatch, got %+v", res)
		}
	})

	t.Run("injected_inclusion_verifier_hook", func(t *testing.T) {
		b := baseBundle()
		res := VerifySelectiveInclusion(b, stubInclusionVerifier{err: errors.New("custom verifier rejected")})
		if res.OK || res.FailureSummary[ErrSelectiveProofInvalid] == 0 {
			t.Fatalf("expected injected verifier failure, got %+v", res)
		}
	})
}

type stubInclusionVerifier struct{ err error }

func (s stubInclusionVerifier) VerifyInclusion(SelectiveInclusionBundle) error { return s.err }

func TestVerifyEvidenceBundleComposite(t *testing.T) {
	snap := buildValidSnapshot()
	cp := CheckpointObservation{
		Source: "witness-1",
		Payload: CheckpointPayload{
			NetworkID: snap.NetworkID,
			AuditSeq:  1,
			AuditHash: snap.AuditEvents[0].Hash,
			LedgerSeq: 1,
			BackupSeq: 1,
		},
	}
	adm := buildValidAdminEvidence()
	bundle := EvidenceBundle{
		SchemaVersion:       EvidenceSchemaVersion,
		Snapshot:            &snap,
		ExternalCheckpoints: []CheckpointObservation{cp},
		AdminEvidence:       &adm,
	}
	res := VerifyEvidenceBundle(bundle, BundleVerifyOptions{
		SignatureVerifier: stubSigVerifier{quorum: true},
	})
	if !res.OK || res.GuaranteeLevel != GuaranteeQuorumAttested {
		t.Fatalf("composite bundle failed: ok=%v level=%q failures=%+v", res.OK, res.GuaranteeLevel, res.Failures)
	}
}
