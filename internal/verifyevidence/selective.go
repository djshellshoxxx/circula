package verifyevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// SelectiveInclusionBundle carries a single selectively disclosed record and
// its RFC 6962-style SHA-256 Merkle inclusion proof against a committed root,
// requiring zero unrelated ledger rows. DisclosedPayload is raw bytes
// (base64-encoded in JSON) so pretty-printing JSON never alters the hashed leaf bytes.
type SelectiveInclusionBundle struct {
	SchemaVersion      string                 `json:"schema_version,omitempty"`
	Scope              string                 `json:"scope"`
	CommittedRoot      string                 `json:"committed_root"`
	LeafIndex          uint64                 `json:"leaf_index"`
	TreeSize           uint64                 `json:"tree_size"`
	LeafDomain         string                 `json:"leaf_domain"`
	DisclosedPayload   []byte                 `json:"disclosed_payload"`
	AuditPath          []string               `json:"audit_path"`
	ExternalCheckpoint *CheckpointObservation `json:"external_checkpoint,omitempty"`
	CheckpointRootHex  string                 `json:"checkpoint_root_hex,omitempty"`
}

// HashMerkleLeaf computes SHA-256(0x00 || domain || payload) for a leaf node
// by delegating to internal/statecommit's single source of truth.
func HashMerkleLeaf(leafDomain string, payload []byte) [32]byte {
	return statecommit.HashMerkleLeaf(leafDomain, payload)
}

// HashMerkleNode computes SHA-256(0x01 || left || right) for an internal node
// by delegating to internal/statecommit's single source of truth.
func HashMerkleNode(left, right [32]byte) [32]byte {
	return statecommit.HashMerkleNode(left, right)
}

// ComputeMerkleRoot computes the RFC 6962 Merkle Tree Hash over leaves (len >= 1)
// by delegating to internal/statecommit.
func ComputeMerkleRoot(leaves [][32]byte) ([32]byte, error) {
	if len(leaves) == 0 {
		return [32]byte{}, fmt.Errorf("merkle tree requires at least one leaf")
	}
	return statecommit.MerkleRoot(leaves), nil
}

// BuildMerkleInclusionProof builds the RFC 6962 inclusion proof (root and
// bottom-up sibling audit path as 64-char lowercase hex strings) for leaves[index]
// by delegating to internal/statecommit.
func BuildMerkleInclusionProof(leaves [][32]byte, index uint64) ([32]byte, []string, error) {
	if len(leaves) == 0 {
		return [32]byte{}, nil, fmt.Errorf("merkle tree requires at least one leaf")
	}
	if index >= uint64(len(leaves)) {
		return [32]byte{}, nil, fmt.Errorf("leaf index %d out of range for tree size %d", index, len(leaves))
	}
	root := statecommit.MerkleRoot(leaves)
	proof, err := statecommit.ComputeInclusionProof(leaves, int(index)) //nolint:gosec // G115: index < len(leaves) fits in int
	if err != nil {
		return [32]byte{}, nil, err
	}
	hexPath := make([]string, len(proof.AuditPath))
	for i, h := range proof.AuditPath {
		hexPath[i] = hex.EncodeToString(h[:])
	}
	return root, hexPath, nil
}

// VerifySelectiveInclusion verifies a selectively disclosed record against its
// CommittedRoot (using proofVerifier if non-nil, otherwise the built-in RFC
// 6962-style SHA-256 verifier) without requiring any unrelated ledger rows.
func VerifySelectiveInclusion(bundle SelectiveInclusionBundle, proofVerifier InclusionProofVerifier) *VerificationResult {
	return VerifySelectiveInclusionWithVerifier(bundle, proofVerifier, nil)
}

// VerifySelectiveInclusionWithVerifier performs VerifySelectiveInclusion and,
// when an ExternalCheckpoint and CheckpointSignatureVerifier are supplied,
// verifies the checkpoint's cryptographic signature before binding the root.
func VerifySelectiveInclusionWithVerifier(
	bundle SelectiveInclusionBundle,
	proofVerifier InclusionProofVerifier,
	sigVerifier CheckpointSignatureVerifier,
) *VerificationResult {
	res := newResult()
	scope := scopeLabel(bundle.Scope)
	entityID := fmt.Sprintf("%s#%d", bundle.LeafDomain, bundle.LeafIndex)

	res.addCheck("selective.bundle_invariants")
	if bundle.SchemaVersion != "" && bundle.SchemaVersion != EvidenceSchemaVersion {
		res.addFailure(ErrSchemaUnsupported, "selective", "critical", scope, "selective_claim", entityID, "CPS-017",
			fmt.Sprintf("unsupported selective bundle schema_version %q", bundle.SchemaVersion))
	}
	if !validLowerHex64(bundle.CommittedRoot) {
		res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "RFC6962",
			"committed_root must be a 64-char lowercase hex SHA-256 digest")
	}
	if bundle.TreeSize == 0 || bundle.LeafIndex >= bundle.TreeSize {
		res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "RFC6962",
			fmt.Sprintf("invalid leaf_index %d for tree_size %d", bundle.LeafIndex, bundle.TreeSize))
	}
	if bundle.LeafDomain == "" {
		res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "RFC6962",
			"leaf_domain must be non-empty")
	}
	if len(bundle.DisclosedPayload) == 0 {
		res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "RFC6962",
			"disclosed_payload must be non-empty")
	}

	res.addCheck("selective.merkle_inclusion_proof")
	if len(res.Failures) == 0 {
		if proofVerifier != nil {
			if err := proofVerifier.VerifyInclusion(bundle); err != nil {
				res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "RFC6962",
					fmt.Sprintf("external inclusion proof verifier rejected claim: %v", err))
			}
		} else {
			if err := verifyRFC6962Inclusion(bundle); err != nil {
				res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "RFC6962", err.Error())
			}
		}
	}

	// Cross-check CommittedRoot against ExternalCheckpoint if supplied.
	okLevel := GuaranteeSelfConsistentOnly
	if bundle.ExternalCheckpoint != nil {
		res.addCheck("selective.external_checkpoint_binding")
		cp := *bundle.ExternalCheckpoint
		if cp.Payload.NetworkID != bundle.Scope {
			res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "checkpoint", checkpointLabel(cp, 0), "CPS-013§6",
				fmt.Sprintf("external checkpoint scope %q does not match selective claim scope %q", cp.Payload.NetworkID, bundle.Scope))
		}
		if sigVerifier != nil {
			sr, err := sigVerifier.VerifyCheckpoint(cp)
			if err != nil || !sr.Verified {
				msg := sr.Detail
				if err != nil {
					msg = err.Error()
				}
				res.addTrustAssumption("selective proof external checkpoint was evaluated against the supplied CheckpointSignatureVerifier")
				res.addFailure(ErrCheckpointSignatureInvalid, "selective", "critical", scope, "checkpoint", checkpointLabel(cp, 0), "CPS-013§6.3",
					fmt.Sprintf("external checkpoint signature verification failed: %s", msg))
			} else if sr.Quorum {
				okLevel = GuaranteeQuorumAttested
				res.addTrustAssumption("selective inclusion root is bound to a quorum-attested external checkpoint verified via the supplied CheckpointSignatureVerifier; security assumes fewer than M witnesses collude with the operator")
			} else {
				okLevel = GuaranteeExternallyCheckpointed
				res.addTrustAssumption("selective inclusion root is bound to an externally signed checkpoint verified via the supplied CheckpointSignatureVerifier; security assumes the witness key is independent of the operator")
				res.addResidualRisk("single-witness checkpoint binding trusts that the witness key was not compromised alongside the operator; use an M-of-N quorum for stronger trust minimization")
			}
		} else {
			res.addTrustAssumption(WarnUnsignedCheckpoint)
			res.addResidualRisk(WarnUnsignedCheckpoint)
		}

		// Compare CommittedRoot against CheckpointRootHex (if provided) or checkpoint AuditHash.
		expectedRoot := bundle.CheckpointRootHex
		if expectedRoot == "" {
			expectedRoot = cp.Payload.AuditHash
		}
		if !validLowerHex64(expectedRoot) || !ctEqualString(bundle.CommittedRoot, expectedRoot) {
			res.addFailure(ErrSelectiveProofInvalid, "selective", "critical", scope, "selective_claim", entityID, "CPS-013§6",
				"committed_root does not match the supplied external checkpoint digest")
		}
	} else {
		res.addTrustAssumption("selective proof verifies inclusion under the self-supplied committed_root only; bind committed_root to an externally signed checkpoint to resist operator equivocation")
		res.addResidualRisk("without a signed external checkpoint, an operator could fabricate a tree containing the disclosed leaf and supply its matching committed_root")
	}

	if bundle.TreeSize <= math.MaxInt64 {
		res.Stats["tree_size"] = int64(bundle.TreeSize)
	}
	res.Stats["audit_path_len"] = int64(len(bundle.AuditPath))
	res.Stats["unrelated_rows_required"] = 0

	return res.finalize(okLevel)
}

func verifyRFC6962Inclusion(bundle SelectiveInclusionBundle) error {
	if bundle.TreeSize == 0 || bundle.TreeSize > uint64(math.MaxInt) || bundle.LeafIndex >= bundle.TreeSize {
		return fmt.Errorf("invalid leaf_index %d for tree_size %d", bundle.LeafIndex, bundle.TreeSize)
	}
	wantRootBytes, err := statecommit.DecodeStrictLowerHex(bundle.CommittedRoot, sha256.Size)
	if err != nil {
		return fmt.Errorf("invalid committed_root hex")
	}
	var wantRoot [32]byte
	copy(wantRoot[:], wantRootBytes)

	path := make([][32]byte, len(bundle.AuditPath))
	for i, sibHex := range bundle.AuditPath {
		sibBytes, err := statecommit.DecodeStrictLowerHex(sibHex, sha256.Size)
		if err != nil {
			return fmt.Errorf("audit_path[%d] must be 64 lowercase hex characters", i)
		}
		copy(path[i][:], sibBytes)
	}
	proof := &statecommit.InclusionProof{
		LeafIndex: int(bundle.LeafIndex), //nolint:gosec // G115: bounded by TreeSize <= math.MaxInt above
		TreeSize:  int(bundle.TreeSize),  //nolint:gosec // G115: bounded by math.MaxInt above
		LeafHash:  statecommit.HashMerkleLeaf(bundle.LeafDomain, bundle.DisclosedPayload),
		AuditPath: path,
	}
	if err := statecommit.VerifyInclusionProof(proof, wantRoot); err != nil {
		return err
	}
	return nil
}
