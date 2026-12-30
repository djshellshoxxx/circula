package statecommit

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func makeTestLeaves(n int) [][32]byte {
	leaves := make([][32]byte, n)
	for i := 0; i < n; i++ {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(i))
		leaves[i] = HashMerkleLeaf(MerkleDomainEntryV1, buf[:])
	}
	return leaves
}

func TestEmptyMerkleRootAndDomainSeparation(t *testing.T) {
	wantEmpty := sha256.Sum256(append([]byte{0x00}, []byte("circula.merkle.empty.v1\n")...))
	if got := EmptyMerkleRoot(); got != wantEmpty {
		t.Fatalf("EmptyMerkleRoot = %x, want %x", got, wantEmpty)
	}
	if got := MerkleRoot(nil); got != wantEmpty {
		t.Fatalf("MerkleRoot(nil) = %x, want %x", got, wantEmpty)
	}
	if got := MerkleRoot([][32]byte{}); got != wantEmpty {
		t.Fatalf("MerkleRoot(empty) = %x, want %x", got, wantEmpty)
	}

	// Sub-domain tags must produce disjoint leaf hashes for identical payloads.
	payload := []byte("identical-payload")
	hAcct := HashMerkleLeaf(MerkleDomainAccountV1, payload)
	hEntry := HashMerkleLeaf(MerkleDomainEntryV1, payload)
	hAudit := HashMerkleLeaf(MerkleDomainAuditV1, payload)
	if hAcct == hEntry || hAcct == hAudit || hEntry == hAudit {
		t.Fatalf("expected distinct leaf digests across Merkle sub-domains")
	}

	// Leaf (0x00) vs internal node (0x01) second-preimage separation.
	left := sha256.Sum256([]byte("left"))
	right := sha256.Sum256([]byte("right"))
	node := HashMerkleNode(left, right)
	combined := append(append([]byte(nil), left[:]...), right[:]...)
	leafOfConcat := HashMerkleLeaf("", combined)
	if node == leafOfConcat {
		t.Fatalf("internal node hash collided with leaf hash of concatenated children")
	}

	// Single-leaf tree returns leaf hash directly.
	if got := MerkleRoot([][32]byte{hEntry}); got != hEntry {
		t.Fatalf("MerkleRoot([leaf]) = %x, want %x", got, hEntry)
	}
}

func TestMerkleInclusionProofExhaustiveSizesAndTamperModes(t *testing.T) {
	// Exhaustively verify every index for all tree sizes 1..65.
	for size := 1; size <= 65; size++ {
		leaves := makeTestLeaves(size)
		root := MerkleRoot(leaves)
		for idx := 0; idx < size; idx++ {
			proof, err := ComputeInclusionProof(leaves, idx)
			if err != nil {
				t.Fatalf("ComputeInclusionProof(size=%d, idx=%d): %v", size, idx, err)
			}
			if err := VerifyInclusionProof(proof, root); err != nil {
				t.Fatalf("VerifyInclusionProof(size=%d, idx=%d): %v", size, idx, err)
			}
		}
	}

	// Invalid ComputeInclusionProof inputs.
	if _, err := ComputeInclusionProof(nil, 0); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("empty tree ComputeInclusionProof err = %v, want ErrInvalidMerkleProof", err)
	}
	leaves := makeTestLeaves(11)
	root := MerkleRoot(leaves)
	if _, err := ComputeInclusionProof(leaves, -1); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("negative index err = %v, want ErrInvalidMerkleProof", err)
	}
	if _, err := ComputeInclusionProof(leaves, 11); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("out-of-bounds index err = %v, want ErrInvalidMerkleProof", err)
	}

	// Nil and structurally invalid VerifyInclusionProof inputs.
	if err := VerifyInclusionProof(nil, root); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("nil proof err = %v, want ErrInvalidMerkleProof", err)
	}

	baseProof, err := ComputeInclusionProof(leaves, 5)
	if err != nil {
		t.Fatalf("base ComputeInclusionProof: %v", err)
	}

	// 1. Tampered LeafHash.
	badLeaf := *baseProof
	badLeaf.LeafHash[0] ^= 0x01
	if err := VerifyInclusionProof(&badLeaf, root); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("tampered leaf err = %v, want ErrMerkleProofFailed", err)
	}

	// 2. Wrong expected root.
	wrongRoot := root
	wrongRoot[31] ^= 0x80
	if err := VerifyInclusionProof(baseProof, wrongRoot); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("wrong root err = %v, want ErrMerkleProofFailed", err)
	}

	// 3. Wrong LeafIndex (leaf position swap).
	badIdx := *baseProof
	badIdx.LeafIndex = 4
	if err := VerifyInclusionProof(&badIdx, root); err == nil {
		t.Fatalf("expected error when LeafIndex is mutated")
	}

	// 4. Wrong TreeSize: VerifyInclusionProof rejects structural/right-spine changes,
	// and VerifyInclusionProofAgainst rejects ANY TreeSize mismatch (including
	// opaque-sibling changes like 11 -> 12 for a leaf in the left 8-leaf subtree).
	badSizeBoundary := *baseProof
	badSizeBoundary.TreeSize = 17
	if err := VerifyInclusionProof(&badSizeBoundary, root); err == nil {
		t.Fatalf("expected error when TreeSize crosses power-of-two boundary")
	}
	rightSpineProof, err := ComputeInclusionProof(leaves, 10)
	if err != nil {
		t.Fatalf("right-spine ComputeInclusionProof: %v", err)
	}
	badSizeRightSpine := *rightSpineProof
	badSizeRightSpine.TreeSize = 12
	if err := VerifyInclusionProof(&badSizeRightSpine, root); err == nil {
		t.Fatalf("expected error when right-spine TreeSize is mutated 11 -> 12")
	}
	badSizeOpaque := *baseProof
	badSizeOpaque.TreeSize = 12
	if err := VerifyInclusionProofAgainst(&badSizeOpaque, 11, root); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("VerifyInclusionProofAgainst(11 -> 12) err = %v, want ErrInvalidMerkleProof", err)
	}

	// 5. Truncated AuditPath.
	trunc := *baseProof
	trunc.AuditPath = append([][32]byte(nil), baseProof.AuditPath[:len(baseProof.AuditPath)-1]...)
	if err := VerifyInclusionProof(&trunc, root); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("truncated path err = %v, want ErrInvalidMerkleProof", err)
	}

	// 6. Extra trailing node in AuditPath.
	extra := *baseProof
	extra.AuditPath = append(append([][32]byte(nil), baseProof.AuditPath...), leaves[0])
	if err := VerifyInclusionProof(&extra, root); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("extra path node err = %v, want ErrInvalidMerkleProof", err)
	}

	// 7. Mutated sibling at every depth.
	for i := range baseProof.AuditPath {
		mut := *baseProof
		mut.AuditPath = append([][32]byte(nil), baseProof.AuditPath...)
		mut.AuditPath[i][0] ^= 0xff
		if err := VerifyInclusionProof(&mut, root); !errors.Is(err, ErrMerkleProofFailed) {
			t.Fatalf("mutated path[%d] err = %v, want ErrMerkleProofFailed", i, err)
		}
	}

	// 8. Size-1 tree with spurious AuditPath must fail closed.
	singleLeaves := makeTestLeaves(1)
	singleRoot := MerkleRoot(singleLeaves)
	spurious := &InclusionProof{
		LeafIndex: 0,
		TreeSize:  1,
		LeafHash:  singleLeaves[0],
		AuditPath: [][32]byte{leaves[0]},
	}
	if err := VerifyInclusionProof(spurious, singleRoot); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("size-1 spurious path err = %v, want ErrInvalidMerkleProof", err)
	}
}

func TestMerkleConsistencyProofExhaustiveAndRFC6962Examples(t *testing.T) {
	// Exhaustively test every pair 0 <= oldSize <= newSize <= 33.
	maxN := 33
	allLeaves := makeTestLeaves(maxN)
	for newSize := 0; newSize <= maxN; newSize++ {
		leaves := allLeaves[:newSize]
		newRoot := MerkleRoot(leaves)
		for oldSize := 0; oldSize <= newSize; oldSize++ {
			oldRoot := MerkleRoot(leaves[:oldSize])
			proof, err := ComputeConsistencyProof(leaves, oldSize)
			if err != nil {
				t.Fatalf("ComputeConsistencyProof(%d -> %d): %v", oldSize, newSize, err)
			}
			if err := VerifyConsistencyProof(proof); err != nil {
				t.Fatalf("VerifyConsistencyProof(%d -> %d): %v", oldSize, newSize, err)
			}
			if err := VerifyConsistencyProofAgainst(proof, oldSize, newSize, oldRoot, newRoot); err != nil {
				t.Fatalf("VerifyConsistencyProofAgainst(%d -> %d): %v", oldSize, newSize, err)
			}
		}
	}

	// Explicit RFC 6962 Section 2.1.3 structure check for m=3,4,6 -> n=7.
	leaves7 := makeTestLeaves(7)
	p3to7, err := ComputeConsistencyProof(leaves7, 3)
	if err != nil {
		t.Fatalf("3->7: %v", err)
	}
	if len(p3to7.ProofPath) != 4 {
		t.Fatalf("3->7 path len = %d, want 4", len(p3to7.ProofPath))
	}
	p4to7, err := ComputeConsistencyProof(leaves7, 4)
	if err != nil {
		t.Fatalf("4->7: %v", err)
	}
	if len(p4to7.ProofPath) != 1 {
		t.Fatalf("4->7 (power-of-2) path len = %d, want 1", len(p4to7.ProofPath))
	}
	p6to7, err := ComputeConsistencyProof(leaves7, 6)
	if err != nil {
		t.Fatalf("6->7: %v", err)
	}
	if len(p6to7.ProofPath) != 3 {
		t.Fatalf("6->7 path len = %d, want 3", len(p6to7.ProofPath))
	}
}

func TestMerkleConsistencyProofAdversarialTamperRejection(t *testing.T) {
	leaves := makeTestLeaves(10)
	oldRoot := MerkleRoot(leaves[:6])
	validProof, err := ComputeConsistencyProof(leaves, 6)
	if err != nil {
		t.Fatalf("ComputeConsistencyProof: %v", err)
	}

	// 1. Silent modification of an historical leaf in the old prefix MUST fail
	// consistency verification against the pinned oldRoot.
	modifiedLeaves := append([][32]byte(nil), leaves...)
	modifiedLeaves[2][0] ^= 0x01
	forgedProof, err := ComputeConsistencyProof(modifiedLeaves, 6)
	if err != nil {
		t.Fatalf("ComputeConsistencyProof(modified): %v", err)
	}
	// Pinning against the true oldRoot rejects the rewritten history!
	forgedProof.OldRoot = oldRoot
	if err := VerifyConsistencyProof(forgedProof); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("modified prefix consistency err = %v, want ErrMerkleProofFailed", err)
	}

	// 2. Reordering two historical leaves in the old prefix MUST fail against pinned oldRoot.
	reorderedLeaves := append([][32]byte(nil), leaves...)
	reorderedLeaves[1], reorderedLeaves[2] = reorderedLeaves[2], reorderedLeaves[1]
	reorderedProof, err := ComputeConsistencyProof(reorderedLeaves, 6)
	if err != nil {
		t.Fatalf("ComputeConsistencyProof(reordered): %v", err)
	}
	if err := VerifyConsistencyProofAgainst(reorderedProof, 6, 10, oldRoot, reorderedProof.NewRoot); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("reordered prefix err = %v, want ErrMerkleProofFailed", err)
	}

	// 3. Deleting a leaf from the old prefix (shifting subsequent leaves) fails.
	deletedLeaves := append(append([][32]byte(nil), leaves[:2]...), leaves[3:]...)
	deletedProof, err := ComputeConsistencyProof(deletedLeaves, 6)
	if err != nil {
		t.Fatalf("ComputeConsistencyProof(deleted): %v", err)
	}
	if err := VerifyConsistencyProofAgainst(deletedProof, 6, 9, oldRoot, deletedProof.NewRoot); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("deleted prefix leaf err = %v, want ErrMerkleProofFailed", err)
	}

	// 4. Mutate every proof path element, truncate, and extend.
	for i := range validProof.ProofPath {
		mut := *validProof
		mut.ProofPath = append([][32]byte(nil), validProof.ProofPath...)
		mut.ProofPath[i][15] ^= 0x42
		if err := VerifyConsistencyProof(&mut); !errors.Is(err, ErrMerkleProofFailed) {
			t.Fatalf("mutated consistency path[%d] err = %v, want ErrMerkleProofFailed", i, err)
		}
	}

	trunc := *validProof
	trunc.ProofPath = append([][32]byte(nil), validProof.ProofPath[:len(validProof.ProofPath)-1]...)
	if err := VerifyConsistencyProof(&trunc); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("truncated consistency path err = %v, want ErrInvalidMerkleProof", err)
	}

	extra := *validProof
	extra.ProofPath = append(append([][32]byte(nil), validProof.ProofPath...), leaves[0])
	if err := VerifyConsistencyProof(&extra); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("extra consistency path err = %v, want ErrInvalidMerkleProof", err)
	}

	// 5. Invalid sizes, nil proof, empty-tree bad root, equal-size mismatch.
	if _, err := ComputeConsistencyProof(leaves, -1); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("negative oldSize err = %v, want ErrInvalidMerkleProof", err)
	}
	if _, err := ComputeConsistencyProof(leaves, 11); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("oldSize > newSize err = %v, want ErrInvalidMerkleProof", err)
	}
	if err := VerifyConsistencyProof(nil); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("nil consistency proof err = %v, want ErrInvalidMerkleProof", err)
	}

	badSizes := *validProof
	badSizes.OldSize, badSizes.NewSize = 10, 6
	if err := VerifyConsistencyProof(&badSizes); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("OldSize > NewSize err = %v, want ErrInvalidMerkleProof", err)
	}

	badEmptyOld := &ConsistencyProof{OldSize: 0, NewSize: 4, OldRoot: leaves[0], NewRoot: MerkleRoot(leaves[:4])}
	if err := VerifyConsistencyProof(badEmptyOld); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("bad old_size=0 root err = %v, want ErrMerkleProofFailed", err)
	}
	badEmptyPath := &ConsistencyProof{OldSize: 0, NewSize: 4, OldRoot: EmptyMerkleRoot(), NewRoot: MerkleRoot(leaves[:4]), ProofPath: [][32]byte{leaves[0]}}
	if err := VerifyConsistencyProof(badEmptyPath); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("non-empty path for old_size=0 err = %v, want ErrInvalidMerkleProof", err)
	}

	badEq := &ConsistencyProof{OldSize: 4, NewSize: 4, OldRoot: MerkleRoot(leaves[:4]), NewRoot: MerkleRoot(leaves[:5])}
	if err := VerifyConsistencyProof(badEq); !errors.Is(err, ErrMerkleProofFailed) {
		t.Fatalf("diverging equal-size roots err = %v, want ErrMerkleProofFailed", err)
	}
	badEqPath := &ConsistencyProof{OldSize: 4, NewSize: 4, OldRoot: MerkleRoot(leaves[:4]), NewRoot: MerkleRoot(leaves[:4]), ProofPath: [][32]byte{leaves[0]}}
	if err := VerifyConsistencyProof(badEqPath); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("non-empty path for equal-size err = %v, want ErrInvalidMerkleProof", err)
	}

	// Power-of-two oldSize=4 with missing path must fail closed.
	missingPath := &ConsistencyProof{OldSize: 4, NewSize: 7, OldRoot: MerkleRoot(leaves[:4]), NewRoot: MerkleRoot(leaves[:7])}
	if err := VerifyConsistencyProof(missingPath); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("missing path err = %v, want ErrInvalidMerkleProof", err)
	}
}

func TestMerkleProofJSONRoundTripAndStrictHex(t *testing.T) {
	leaves := makeTestLeaves(5)

	// Single-leaf inclusion proof must encode empty audit_path as [] (not null).
	incSingle, err := ComputeInclusionProof(leaves[:1], 0)
	if err != nil {
		t.Fatal(err)
	}
	rawSingle, err := json.Marshal(incSingle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawSingle), `"audit_path":[]`) {
		t.Fatalf("expected non-null empty audit_path JSON array, got: %s", rawSingle)
	}

	// Multi-leaf inclusion proof round-trip.
	inc, err := ComputeInclusionProof(leaves, 3)
	if err != nil {
		t.Fatal(err)
	}
	rawInc, err := json.Marshal(inc)
	if err != nil {
		t.Fatal(err)
	}
	var incRT InclusionProof
	if err := json.Unmarshal(rawInc, &incRT); err != nil {
		t.Fatalf("Unmarshal InclusionProof: %v", err)
	}
	if incRT.LeafIndex != inc.LeafIndex || incRT.TreeSize != inc.TreeSize || incRT.LeafHash != inc.LeafHash || !slices.Equal(incRT.AuditPath, inc.AuditPath) {
		t.Fatalf("InclusionProof round-trip mismatch:\ngot:  %+v\nwant: %+v", incRT, inc)
	}

	// Reject uppercase hex in InclusionProof.
	var badInc InclusionProof
	if err := json.Unmarshal([]byte(`{"leaf_index":0,"tree_size":1,"leaf_hash":"`+strings.Repeat("A", 64)+`","audit_path":[]}`), &badInc); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("expected ErrInvalidMerkleProof for uppercase leaf_hash, got %v", err)
	}

	// ConsistencyProof empty path + non-empty path round-trip.
	consEq, err := ComputeConsistencyProof(leaves[:3], 3)
	if err != nil {
		t.Fatal(err)
	}
	rawConsEq, err := json.Marshal(consEq)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawConsEq), `"proof_path":[]`) {
		t.Fatalf("expected non-null empty proof_path JSON array, got: %s", rawConsEq)
	}

	cons, err := ComputeConsistencyProof(leaves, 3)
	if err != nil {
		t.Fatal(err)
	}
	rawCons, err := json.Marshal(cons)
	if err != nil {
		t.Fatal(err)
	}
	var consRT ConsistencyProof
	if err := json.Unmarshal(rawCons, &consRT); err != nil {
		t.Fatalf("Unmarshal ConsistencyProof: %v", err)
	}
	if consRT.OldSize != cons.OldSize || consRT.NewSize != cons.NewSize || consRT.OldRoot != cons.OldRoot || consRT.NewRoot != cons.NewRoot || !slices.Equal(consRT.ProofPath, cons.ProofPath) {
		t.Fatalf("ConsistencyProof round-trip mismatch:\ngot:  %+v\nwant: %+v", consRT, cons)
	}

	// Reject invalid hex in ConsistencyProof.
	var badCons ConsistencyProof
	if err := json.Unmarshal([]byte(`{"old_size":1,"new_size":2,"old_root":"`+strings.Repeat("a", 64)+`","new_root":"not-hex","proof_path":[]}`), &badCons); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("expected ErrInvalidMerkleProof for invalid new_root, got %v", err)
	}
}
