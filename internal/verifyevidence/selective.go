package verifyevidence

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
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

// HashMerkleLeaf computes SHA-256(0x00 || domain || payload) for a leaf node.
func HashMerkleLeaf(leafDomain string, payload []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte{0x00})
	_, _ = h.Write([]byte(leafDomain))
	_, _ = h.Write(payload)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// HashMerkleNode computes SHA-256(0x01 || left || right) for an internal node.
func HashMerkleNode(left, right [32]byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte{0x01})
	_, _ = h.Write(left[:])
	_, _ = h.Write(right[:])
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// largestPowerOfTwoLessThan returns the greatest power of two strictly less than n (n >= 2).
func largestPowerOfTwoLessThan(n uint64) uint64 {
	k := uint64(1)
	for k<<1 < n {
		k <<= 1
	}
	return k
}

// ComputeMerkleRoot computes the RFC 6962 Merkle Tree Hash over leaves (len >= 1).
func ComputeMerkleRoot(leaves [][32]byte) ([32]byte, error) {
	if len(leaves) == 0 {
		return [32]byte{}, fmt.Errorf("merkle tree requires at least one leaf")
	}
	return computeMerkleSubtree(leaves), nil
}

func computeMerkleSubtree(leaves [][32]byte) [32]byte {
	n := len(leaves)
	if n == 1 {
		return leaves[0]
	}
	k := int(largestPowerOfTwoLessThan(uint64(n)))
	left := computeMerkleSubtree(leaves[:k])
	right := computeMerkleSubtree(leaves[k:])
	return HashMerkleNode(left, right)
}

// BuildMerkleInclusionProof builds the RFC 6962 inclusion proof (root and
// bottom-up sibling audit path as 64-char lowercase hex strings) for leaves[index].
func BuildMerkleInclusionProof(leaves [][32]byte, index uint64) ([32]byte, []string, error) {
	if len(leaves) == 0 {
		return [32]byte{}, nil, fmt.Errorf("merkle tree requires at least one leaf")
	}
	if index >= uint64(len(leaves)) {
		return [32]byte{}, nil, fmt.Errorf("leaf index %d out of range for tree size %d", index, len(leaves))
	}
	root := computeMerkleSubtree(leaves)
	rawPath := buildAuditPath(leaves, index)
	hexPath := make([]string, len(rawPath))
	for i, h := range rawPath {
		hexPath[i] = hex.EncodeToString(h[:])
	}
	return root, hexPath, nil
}

func buildAuditPath(leaves [][32]byte, index uint64) [][32]byte {
	n := uint64(len(leaves))
	if n <= 1 {
		return nil
	}
	k := largestPowerOfTwoLessThan(n)
	if index < k {
		path := buildAuditPath(leaves[:k], index)
		return append(path, computeMerkleSubtree(leaves[k:]))
	}
	path := buildAuditPath(leaves[k:], index-k)
	return append(path, computeMerkleSubtree(leaves[:k]))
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
				res.addFailure(ErrCheckpointSignatureInvalid, "selective", "critical", scope, "checkpoint", checkpointLabel(cp, 0), "CPS-013§6.3",
					fmt.Sprintf("external checkpoint signature verification failed: %s", msg))
			} else if sr.Quorum {
				okLevel = GuaranteeQuorumAttested
			} else {
				okLevel = GuaranteeExternallyCheckpointed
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

	res.Stats["tree_size"] = int64(bundle.TreeSize)
	res.Stats["audit_path_len"] = int64(len(bundle.AuditPath))
	res.Stats["unrelated_rows_required"] = 0

	return res.finalize(okLevel)
}

func verifyRFC6962Inclusion(bundle SelectiveInclusionBundle) error {
	wantRootBytes, err := hex.DecodeString(bundle.CommittedRoot)
	if err != nil || len(wantRootBytes) != sha256.Size {
		return fmt.Errorf("invalid committed_root hex")
	}
	fn := bundle.LeafIndex
	sn := bundle.TreeSize - 1
	r := HashMerkleLeaf(bundle.LeafDomain, bundle.DisclosedPayload)

	for i, sibHex := range bundle.AuditPath {
		if sn == 0 {
			return fmt.Errorf("audit_path has unexpected extra sibling at index %d", i)
		}
		if !validLowerHex64(sibHex) {
			return fmt.Errorf("audit_path[%d] must be 64 lowercase hex characters", i)
		}
		sibBytes, err := hex.DecodeString(sibHex)
		if err != nil || len(sibBytes) != sha256.Size {
			return fmt.Errorf("audit_path[%d] hex decode failed", i)
		}
		var sib [32]byte
		copy(sib[:], sibBytes)

		if (fn&1) == 1 || fn == sn {
			r = HashMerkleNode(sib, r)
			for (fn&1) == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			r = HashMerkleNode(r, sib)
		}
		fn >>= 1
		sn >>= 1
	}
	if sn != 0 {
		return fmt.Errorf("audit_path is incomplete for leaf_index=%d tree_size=%d", bundle.LeafIndex, bundle.TreeSize)
	}
	if subtle.ConstantTimeCompare(r[:], wantRootBytes) != 1 {
		return fmt.Errorf("recomputed Merkle root does not match committed_root")
	}
	return nil
}
