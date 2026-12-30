package statecommit

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
)

var (
	// ErrInvalidMerkleProof indicates a structurally invalid Merkle inclusion
	// or consistency proof (out-of-range indices, wrong path length, or nil input).
	ErrInvalidMerkleProof = errors.New("statecommit: invalid merkle proof")

	// ErrMerkleProofFailed indicates that a Merkle inclusion or consistency
	// proof did not match the expected committed root(s).
	ErrMerkleProofFailed = errors.New("statecommit: merkle proof verification failed")
)

var emptyMerkleRoot = computeEmptyMerkleRoot()

func computeEmptyMerkleRoot() [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte{DomainMerkleLeafV1})
	_, _ = h.Write([]byte(MerkleDomainEmptyV1))
	var out [32]byte
	h.Sum(out[:0])
	return out
}

// EmptyMerkleRoot returns SHA-256(0x00 || "circula.merkle.empty.v1\n"), the
// canonical root of an empty Merkle tree.
func EmptyMerkleRoot() [32]byte {
	return emptyMerkleRoot
}

// HashMerkleLeaf computes the RFC 6962-style domain-separated leaf digest
// SHA-256(0x00 || domain || payload).
func HashMerkleLeaf(domain string, payload []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte{DomainMerkleLeafV1})
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(payload)
	var out [32]byte
	h.Sum(out[:0])
	return out
}

// HashMerkleNode computes the RFC 6962-style internal node digest
// SHA-256(0x01 || left || right).
func HashMerkleNode(left, right [32]byte) [32]byte {
	var buf [1 + 32 + 32]byte
	buf[0] = DomainMerkleNodeV1
	copy(buf[1:33], left[:])
	copy(buf[33:65], right[:])
	return sha256.Sum256(buf[:])
}

// largestPowerOfTwoLessThan returns the largest power of two strictly less than n.
// Caller must ensure n >= 2.
func largestPowerOfTwoLessThan(n int) int {
	return 1 << (bits.Len(uint(n-1)) - 1) //nolint:gosec // G115: callers guarantee n >= 2
}

func isPowerOfTwo(n int) bool {
	return n > 0 && (n&(n-1)) == 0
}

// MerkleRoot computes the RFC 6962 Section 2.1 Merkle Tree Hash (MTH) over
// pre-hashed leaf digests.
//
//   - len(leafHashes) == 0 -> EmptyMerkleRoot()
//   - len(leafHashes) == 1 -> leafHashes[0]
//   - len(leafHashes) > 1  -> HashMerkleNode(MTH(D[0:k]), MTH(D[k:n])) where k
//     is the largest power of two strictly less than n.
//
// Splitting at k avoids tail-leaf duplication malleability and enables O(log n)
// append-only consistency proofs.
func MerkleRoot(leafHashes [][32]byte) [32]byte {
	n := len(leafHashes)
	switch n {
	case 0:
		return emptyMerkleRoot
	case 1:
		return leafHashes[0]
	default:
		k := largestPowerOfTwoLessThan(n)
		left := MerkleRoot(leafHashes[:k])
		right := MerkleRoot(leafHashes[k:])
		return HashMerkleNode(left, right)
	}
}

// InclusionProof proves that LeafHash appears at LeafIndex in an RFC 6962
// Merkle tree of size TreeSize.
type InclusionProof struct {
	LeafIndex int        `json:"leaf_index"`
	TreeSize  int        `json:"tree_size"`
	LeafHash  [32]byte   `json:"leaf_hash"`
	AuditPath [][32]byte `json:"audit_path"`
}

// ComputeInclusionProof generates an RFC 6962 Section 2.1.1 inclusion proof
// for leafHashes[leafIndex].
func ComputeInclusionProof(leafHashes [][32]byte, leafIndex int) (*InclusionProof, error) {
	n := len(leafHashes)
	if n == 0 || leafIndex < 0 || leafIndex >= n {
		return nil, fmt.Errorf("%w: leaf_index %d out of range for tree_size %d", ErrInvalidMerkleProof, leafIndex, n)
	}
	var path [][32]byte
	if n > 1 {
		path = buildAuditPath(leafHashes, leafIndex, make([][32]byte, 0, bits.Len(uint(n)))) //nolint:gosec // G115: n > 1
	}
	return &InclusionProof{
		LeafIndex: leafIndex,
		TreeSize:  n,
		LeafHash:  leafHashes[leafIndex],
		AuditPath: path,
	}, nil
}

func buildAuditPath(leaves [][32]byte, idx int, dst [][32]byte) [][32]byte {
	n := len(leaves)
	if n <= 1 {
		return dst
	}
	k := largestPowerOfTwoLessThan(n)
	if idx < k {
		dst = buildAuditPath(leaves[:k], idx, dst)
		return append(dst, MerkleRoot(leaves[k:]))
	}
	dst = buildAuditPath(leaves[k:], idx-k, dst)
	return append(dst, MerkleRoot(leaves[:k]))
}

// VerifyInclusionProof verifies proof against expectedRoot using the fail-closed
// RFC 6962 / RFC 9162 Section 2.1.3.2 verification algorithm and constant-time
// root comparison.
//
// Note: in RFC 6962, an opaque right-subtree sibling hash does not reveal its
// leaf count to a leaf in a completed left subtree, so callers verifying an
// untrusted proof against a StateCommitment should prefer
// VerifyInclusionProofAgainst to pin both TreeSize and Root.
func VerifyInclusionProof(proof *InclusionProof, expectedRoot [32]byte) error {
	if proof == nil {
		return fmt.Errorf("%w: nil proof", ErrInvalidMerkleProof)
	}
	if proof.TreeSize <= 0 || proof.LeafIndex < 0 || proof.LeafIndex >= proof.TreeSize {
		return fmt.Errorf("%w: invalid leaf_index %d for tree_size %d", ErrInvalidMerkleProof, proof.LeafIndex, proof.TreeSize)
	}

	fn := uint64(proof.LeafIndex)    //nolint:gosec // G115: validated >= 0 above
	sn := uint64(proof.TreeSize - 1) //nolint:gosec // G115: validated TreeSize > 0 above
	r := proof.LeafHash

	for _, p := range proof.AuditPath {
		if sn == 0 {
			return fmt.Errorf("%w: unexpected trailing audit path nodes", ErrInvalidMerkleProof)
		}
		if (fn&1) == 1 || fn == sn {
			r = HashMerkleNode(p, r)
			for (fn&1) == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			r = HashMerkleNode(r, p)
		}
		fn >>= 1
		sn >>= 1
	}

	if sn != 0 {
		return fmt.Errorf("%w: incomplete audit path", ErrInvalidMerkleProof)
	}
	if subtle.ConstantTimeCompare(r[:], expectedRoot[:]) != 1 {
		return fmt.Errorf("%w: computed root does not match expected root", ErrMerkleProofFailed)
	}
	return nil
}

// VerifyInclusionProofAgainst pins expectedTreeSize alongside expectedRoot
// before running VerifyInclusionProof.
func VerifyInclusionProofAgainst(proof *InclusionProof, expectedTreeSize int, expectedRoot [32]byte) error {
	if proof == nil {
		return fmt.Errorf("%w: nil proof", ErrInvalidMerkleProof)
	}
	if proof.TreeSize != expectedTreeSize {
		return fmt.Errorf("%w: proof tree_size %d does not match expected %d", ErrInvalidMerkleProof, proof.TreeSize, expectedTreeSize)
	}
	return VerifyInclusionProof(proof, expectedRoot)
}

// ConsistencyProof proves that an RFC 6962 Merkle tree of size OldSize and root
// OldRoot is an append-only prefix of a tree of size NewSize and root NewRoot
// without deletion, modification, or reordering of any prior leaf.
type ConsistencyProof struct {
	OldSize   int        `json:"old_size"`
	NewSize   int        `json:"new_size"`
	OldRoot   [32]byte   `json:"old_root"`
	NewRoot   [32]byte   `json:"new_root"`
	ProofPath [][32]byte `json:"proof_path"`
}

// ComputeConsistencyProof generates an RFC 6962 Section 2.1.2 append-only
// consistency proof from the first oldSize leaves of leafHashes to all leaves.
func ComputeConsistencyProof(leafHashes [][32]byte, oldSize int) (*ConsistencyProof, error) {
	newSize := len(leafHashes)
	if oldSize < 0 || oldSize > newSize {
		return nil, fmt.Errorf("%w: old_size %d out of range for new_size %d", ErrInvalidMerkleProof, oldSize, newSize)
	}

	oldRoot := MerkleRoot(leafHashes[:oldSize])
	newRoot := MerkleRoot(leafHashes)

	var path [][32]byte
	if oldSize > 0 && oldSize < newSize {
		path = buildConsistencySubproof(oldSize, leafHashes, true, make([][32]byte, 0, bits.Len(uint(newSize))+1)) //nolint:gosec // G115: newSize > 0
	}

	return &ConsistencyProof{
		OldSize:   oldSize,
		NewSize:   newSize,
		OldRoot:   oldRoot,
		NewRoot:   newRoot,
		ProofPath: path,
	}, nil
}

// buildConsistencySubproof implements RFC 6962 Section 2.1.2 SUBPROOF(m, D[n], b).
func buildConsistencySubproof(m int, leaves [][32]byte, complete bool, dst [][32]byte) [][32]byte {
	n := len(leaves)
	if m == n {
		if complete {
			return dst
		}
		return append(dst, MerkleRoot(leaves))
	}
	k := largestPowerOfTwoLessThan(n)
	if m <= k {
		dst = buildConsistencySubproof(m, leaves[:k], complete, dst)
		return append(dst, MerkleRoot(leaves[k:]))
	}
	dst = buildConsistencySubproof(m-k, leaves[k:], false, dst)
	return append(dst, MerkleRoot(leaves[:k]))
}

// VerifyConsistencyProof verifies an RFC 6962 Section 2.1.2 / RFC 9162 Section
// 2.1.4.2 append-only consistency proof fail-closed using constant-time root
// comparisons.
func VerifyConsistencyProof(proof *ConsistencyProof) error {
	if proof == nil {
		return fmt.Errorf("%w: nil proof", ErrInvalidMerkleProof)
	}
	if proof.OldSize < 0 || proof.NewSize < 0 || proof.OldSize > proof.NewSize {
		return fmt.Errorf("%w: invalid tree sizes %d -> %d", ErrInvalidMerkleProof, proof.OldSize, proof.NewSize)
	}

	if proof.OldSize == 0 {
		if len(proof.ProofPath) != 0 {
			return fmt.Errorf("%w: empty-tree consistency proof must have empty path", ErrInvalidMerkleProof)
		}
		if subtle.ConstantTimeCompare(proof.OldRoot[:], emptyMerkleRoot[:]) != 1 {
			return fmt.Errorf("%w: old_size 0 root does not match empty tree root", ErrMerkleProofFailed)
		}
		if proof.NewSize == 0 && subtle.ConstantTimeCompare(proof.NewRoot[:], emptyMerkleRoot[:]) != 1 {
			return fmt.Errorf("%w: new_size 0 root does not match empty tree root", ErrMerkleProofFailed)
		}
		return nil
	}

	if proof.OldSize == proof.NewSize {
		if len(proof.ProofPath) != 0 {
			return fmt.Errorf("%w: equal-size consistency proof must have empty path", ErrInvalidMerkleProof)
		}
		if subtle.ConstantTimeCompare(proof.OldRoot[:], proof.NewRoot[:]) != 1 {
			return fmt.Errorf("%w: equal-size roots diverge", ErrMerkleProofFailed)
		}
		return nil
	}

	if len(proof.ProofPath) == 0 {
		return fmt.Errorf("%w: missing consistency proof path", ErrInvalidMerkleProof)
	}

	fn := uint64(proof.OldSize - 1) //nolint:gosec // G115: validated OldSize > 0 above
	sn := uint64(proof.NewSize - 1) //nolint:gosec // G115: validated NewSize > OldSize > 0 above

	var fr, sr [32]byte
	var rest [][32]byte
	if isPowerOfTwo(proof.OldSize) {
		fr = proof.OldRoot
		sr = proof.OldRoot
		rest = proof.ProofPath
	} else {
		fr = proof.ProofPath[0]
		sr = proof.ProofPath[0]
		rest = proof.ProofPath[1:]
	}

	for (fn & 1) == 1 {
		fn >>= 1
		sn >>= 1
	}

	for _, c := range rest {
		if sn == 0 {
			return fmt.Errorf("%w: unexpected trailing consistency path nodes", ErrInvalidMerkleProof)
		}
		if (fn&1) == 1 || fn == sn {
			fr = HashMerkleNode(c, fr)
			sr = HashMerkleNode(c, sr)
			for (fn&1) == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			sr = HashMerkleNode(sr, c)
		}
		fn >>= 1
		sn >>= 1
	}

	if sn != 0 {
		return fmt.Errorf("%w: incomplete consistency path", ErrInvalidMerkleProof)
	}
	oldOK := subtle.ConstantTimeCompare(fr[:], proof.OldRoot[:]) == 1
	newOK := subtle.ConstantTimeCompare(sr[:], proof.NewRoot[:]) == 1
	if !oldOK || !newOK {
		return fmt.Errorf("%w: consistency proof roots do not match", ErrMerkleProofFailed)
	}
	return nil
}

// VerifyConsistencyProofAgainst checks that proof binds the caller's expected
// sizes and pinned roots before verifying the RFC 6962 consistency proof.
func VerifyConsistencyProofAgainst(
	proof *ConsistencyProof,
	expectedOldSize, expectedNewSize int,
	expectedOldRoot, expectedNewRoot [32]byte,
) error {
	if proof == nil {
		return fmt.Errorf("%w: nil proof", ErrInvalidMerkleProof)
	}
	if proof.OldSize != expectedOldSize || proof.NewSize != expectedNewSize {
		return fmt.Errorf("%w: proof sizes (%d -> %d) do not match expected (%d -> %d)",
			ErrInvalidMerkleProof, proof.OldSize, proof.NewSize, expectedOldSize, expectedNewSize)
	}
	oldMatch := subtle.ConstantTimeCompare(proof.OldRoot[:], expectedOldRoot[:]) == 1
	newMatch := subtle.ConstantTimeCompare(proof.NewRoot[:], expectedNewRoot[:]) == 1
	if !oldMatch || !newMatch {
		return fmt.Errorf("%w: proof roots do not match pinned roots", ErrMerkleProofFailed)
	}
	return VerifyConsistencyProof(proof)
}

type inclusionProofJSON struct {
	LeafIndex int      `json:"leaf_index"`
	TreeSize  int      `json:"tree_size"`
	LeafHash  string   `json:"leaf_hash"`
	AuditPath []string `json:"audit_path"`
}

// MarshalJSON encodes InclusionProof with strict 64-char lowercase hex digests
// and a non-null audit_path array matching docs/protocols/state-commitment-v1.schema.json.
func (p InclusionProof) MarshalJSON() ([]byte, error) {
	path := make([]string, len(p.AuditPath))
	for i, h := range p.AuditPath {
		path[i] = hex.EncodeToString(h[:])
	}
	return json.Marshal(inclusionProofJSON{
		LeafIndex: p.LeafIndex,
		TreeSize:  p.TreeSize,
		LeafHash:  hex.EncodeToString(p.LeafHash[:]),
		AuditPath: path,
	})
}

// UnmarshalJSON decodes InclusionProof from strict 64-char lowercase hex JSON.
func (p *InclusionProof) UnmarshalJSON(data []byte) error {
	var wire inclusionProofJSON
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	leafRaw, err := DecodeStrictLowerHex(wire.LeafHash, sha256.Size)
	if err != nil {
		return fmt.Errorf("%w: leaf_hash: %w", ErrInvalidMerkleProof, err)
	}
	var leaf [32]byte
	copy(leaf[:], leafRaw)

	path := make([][32]byte, len(wire.AuditPath))
	for i, h := range wire.AuditPath {
		raw, err := DecodeStrictLowerHex(h, sha256.Size)
		if err != nil {
			return fmt.Errorf("%w: audit_path[%d]: %w", ErrInvalidMerkleProof, i, err)
		}
		copy(path[i][:], raw)
	}
	p.LeafIndex = wire.LeafIndex
	p.TreeSize = wire.TreeSize
	p.LeafHash = leaf
	p.AuditPath = path
	return nil
}

type consistencyProofJSON struct {
	OldSize   int      `json:"old_size"`
	NewSize   int      `json:"new_size"`
	OldRoot   string   `json:"old_root"`
	NewRoot   string   `json:"new_root"`
	ProofPath []string `json:"proof_path"`
}

// MarshalJSON encodes ConsistencyProof with strict 64-char lowercase hex digests
// and a non-null proof_path array matching docs/protocols/state-commitment-v1.schema.json.
func (p ConsistencyProof) MarshalJSON() ([]byte, error) {
	path := make([]string, len(p.ProofPath))
	for i, h := range p.ProofPath {
		path[i] = hex.EncodeToString(h[:])
	}
	return json.Marshal(consistencyProofJSON{
		OldSize:   p.OldSize,
		NewSize:   p.NewSize,
		OldRoot:   hex.EncodeToString(p.OldRoot[:]),
		NewRoot:   hex.EncodeToString(p.NewRoot[:]),
		ProofPath: path,
	})
}

// UnmarshalJSON decodes ConsistencyProof from strict 64-char lowercase hex JSON.
func (p *ConsistencyProof) UnmarshalJSON(data []byte) error {
	var wire consistencyProofJSON
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	oldRaw, err := DecodeStrictLowerHex(wire.OldRoot, sha256.Size)
	if err != nil {
		return fmt.Errorf("%w: old_root: %w", ErrInvalidMerkleProof, err)
	}
	newRaw, err := DecodeStrictLowerHex(wire.NewRoot, sha256.Size)
	if err != nil {
		return fmt.Errorf("%w: new_root: %w", ErrInvalidMerkleProof, err)
	}
	var oldRoot, newRoot [32]byte
	copy(oldRoot[:], oldRaw)
	copy(newRoot[:], newRaw)

	path := make([][32]byte, len(wire.ProofPath))
	for i, h := range wire.ProofPath {
		raw, err := DecodeStrictLowerHex(h, sha256.Size)
		if err != nil {
			return fmt.Errorf("%w: proof_path[%d]: %w", ErrInvalidMerkleProof, i, err)
		}
		copy(path[i][:], raw)
	}
	p.OldSize = wire.OldSize
	p.NewSize = wire.NewSize
	p.OldRoot = oldRoot
	p.NewRoot = newRoot
	p.ProofPath = path
	return nil
}
