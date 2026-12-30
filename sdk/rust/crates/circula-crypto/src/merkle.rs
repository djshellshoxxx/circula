//! RFC 6962 SHA-256 Merkle trees, inclusion proofs, and append-only consistency proofs.
//!
//! Matches Go `internal/statecommit/merkle.go` byte-for-byte:
//! - Leaf digests use prefix byte `0x00` plus an explicit sub-domain tag
//!   (`SHA-256(0x00 || domain || payload)`).
//! - Internal node digests use prefix byte `0x01`
//!   (`SHA-256(0x01 || left || right)`), preventing second-preimage
//!   leaf/internal-node confusion.
//! - Non-empty trees split at the largest power of two strictly less than `n`
//!   (RFC 6962 Section 2.1 MTH), eliminating tail-duplication malleability and
//!   enabling O(log n) append-only consistency proofs (RFC 6962 Section 2.1.2).
//! - Empty trees commit to [`EMPTY_MERKLE_ROOT`] =
//!   `SHA-256(0x00 || "circula.merkle.empty.v1\n")`.
//! - All root comparisons use constant-time equality ([`crate::secret::ct_eq_slices`]).
//!
//! # Example
//!
//! ```
//! use circula_crypto::merkle::{
//!     compute_consistency_proof, compute_inclusion_proof, hash_merkle_leaf, merkle_root,
//!     verify_consistency_proof_against, verify_inclusion_proof_against, MERKLE_DOMAIN_ENTRY_V1,
//! };
//!
//! let leaves: Vec<[u8; 32]> = (0u64..7)
//!     .map(|i| hash_merkle_leaf(MERKLE_DOMAIN_ENTRY_V1, &i.to_be_bytes()))
//!     .collect();
//! let root_3 = merkle_root(&leaves[..3]);
//! let root_7 = merkle_root(&leaves);
//!
//! let inc = compute_inclusion_proof(&leaves, 3).expect("inclusion proof");
//! verify_inclusion_proof_against(&inc, 7, &root_7).expect("inclusion verified");
//!
//! let cons = compute_consistency_proof(&leaves, 3).expect("consistency proof");
//! verify_consistency_proof_against(&cons, 3, 7, &root_3, &root_7)
//!     .expect("append-only consistency verified");
//! ```

use crate::secret::ct_eq_slices;
use alloc::vec::Vec;
use core::fmt;
use serde::{Deserialize, Deserializer, Serialize};
use sha2::{Digest, Sha256};

/// RFC 6962 leaf prefix byte (`0x00`) separating leaf preimages from internal nodes.
pub const DOMAIN_MERKLE_LEAF_V1: u8 = 0x00;

/// RFC 6962 internal node prefix byte (`0x01`) separating internal nodes from leaves.
pub const DOMAIN_MERKLE_NODE_V1: u8 = 0x01;

/// Sub-domain tag bound into account-state Merkle leaves.
pub const MERKLE_DOMAIN_ACCOUNT_V1: &str = "circula.merkle.account.v1\n";

/// Sub-domain tag bound into ledger-entry Merkle leaves.
pub const MERKLE_DOMAIN_ENTRY_V1: &str = "circula.merkle.entry.v1\n";

/// Sub-domain tag bound into audit-anchor Merkle leaves.
pub const MERKLE_DOMAIN_AUDIT_V1: &str = "circula.merkle.audit.v1\n";

/// Sub-domain tag bound into the canonical empty-tree Merkle root.
pub const MERKLE_DOMAIN_EMPTY_V1: &str = "circula.merkle.empty.v1\n";

/// Canonical SHA-256 root of an empty Merkle tree:
/// `SHA-256(0x00 || "circula.merkle.empty.v1\n")`.
pub const EMPTY_MERKLE_ROOT: [u8; 32] = [
    0x6b, 0x5a, 0xbe, 0xa9, 0x58, 0x96, 0x56, 0x4d, 0xac, 0x01, 0xf1, 0xb9, 0xaf, 0xfb, 0xa1, 0x38,
    0x4e, 0xbc, 0x46, 0x1a, 0x51, 0xf7, 0x37, 0x8c, 0x07, 0xad, 0x3f, 0x79, 0x38, 0x4a, 0xfc, 0xc1,
];

/// Returns [`EMPTY_MERKLE_ROOT`], the canonical root of an empty Merkle tree.
#[inline]
pub const fn empty_merkle_root() -> [u8; 32] {
    EMPTY_MERKLE_ROOT
}

/// Errors produced when building or verifying RFC 6962 Merkle proofs.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum MerkleError {
    /// Proof structure, tree size, leaf index, or path length was invalid.
    InvalidProof(&'static str),
    /// Recomputed Merkle root(s) did not match the expected committed root(s).
    ProofFailed(&'static str),
}

impl fmt::Display for MerkleError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidProof(msg) => write!(f, "invalid merkle proof: {msg}"),
            Self::ProofFailed(msg) => write!(f, "merkle proof verification failed: {msg}"),
        }
    }
}

impl core::error::Error for MerkleError {}

/// Computes the domain-separated RFC 6962 leaf digest
/// `SHA-256(0x00 || domain || payload)`.
pub fn hash_merkle_leaf(domain: &str, payload: &[u8]) -> [u8; 32] {
    let mut hasher = Sha256::new();
    hasher.update([DOMAIN_MERKLE_LEAF_V1]);
    hasher.update(domain.as_bytes());
    hasher.update(payload);
    hasher.finalize().into()
}

/// Computes the RFC 6962 internal node digest
/// `SHA-256(0x01 || left || right)`.
pub fn hash_merkle_node(left: &[u8; 32], right: &[u8; 32]) -> [u8; 32] {
    let mut buf = [0u8; 1 + 32 + 32];
    buf[0] = DOMAIN_MERKLE_NODE_V1;
    buf[1..33].copy_from_slice(left);
    buf[33..65].copy_from_slice(right);
    Sha256::digest(buf).into()
}

/// Returns the largest power of two strictly less than `n`.
///
/// Caller must ensure `n >= 2`.
#[inline]
fn largest_power_of_two_less_than(n: usize) -> usize {
    debug_assert!(n >= 2);
    let shift = usize::BITS - 1 - (n - 1).leading_zeros();
    1usize << shift
}

#[inline]
fn bit_len_usize(n: usize) -> usize {
    (usize::BITS - n.leading_zeros()) as usize
}

/// Computes the RFC 6962 Section 2.1 Merkle Tree Hash (MTH) over pre-hashed
/// leaf digests.
///
/// - `leaf_hashes.is_empty()` -> [`EMPTY_MERKLE_ROOT`]
/// - `leaf_hashes.len() == 1` -> `leaf_hashes[0]`
/// - `leaf_hashes.len() > 1` -> `hash_merkle_node(MTH(D[..k]), MTH(D[k..]))`
///   where `k` is the largest power of two strictly less than `n`.
pub fn merkle_root(leaf_hashes: &[[u8; 32]]) -> [u8; 32] {
    match leaf_hashes.len() {
        0 => EMPTY_MERKLE_ROOT,
        1 => leaf_hashes[0],
        n => {
            let k = largest_power_of_two_less_than(n);
            let left = merkle_root(&leaf_hashes[..k]);
            let right = merkle_root(&leaf_hashes[k..]);
            hash_merkle_node(&left, &right)
        }
    }
}

/// Deserializes a JSON `null` or missing array as an empty `Vec`, matching Go's
/// `encoding/json` representation of `nil` slices on size-1 / empty proofs.
fn deserialize_null_default<'de, D, T>(deserializer: D) -> Result<Vec<T>, D::Error>
where
    D: Deserializer<'de>,
    T: Deserialize<'de>,
{
    Ok(Option::<Vec<T>>::deserialize(deserializer)?.unwrap_or_default())
}

/// RFC 6962 Section 2.1.1 Merkle inclusion proof proving that `leaf_hash`
/// appears at `leaf_index` in a tree of size `tree_size`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct InclusionProof {
    /// Zero-based index of the proven leaf (`0 <= leaf_index < tree_size`).
    pub leaf_index: u64,
    /// Total number of leaves in the committed Merkle tree (`>= 1`).
    pub tree_size: u64,
    /// Pre-hashed 32-byte digest of the leaf at `leaf_index`.
    pub leaf_hash: [u8; 32],
    /// Sibling node hashes from the leaf up to the tree root.
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub audit_path: Vec<[u8; 32]>,
}

/// Generates an RFC 6962 Section 2.1.1 inclusion proof for `leaf_hashes[leaf_index]`.
pub fn compute_inclusion_proof(
    leaf_hashes: &[[u8; 32]],
    leaf_index: usize,
) -> Result<InclusionProof, MerkleError> {
    let n = leaf_hashes.len();
    if n == 0 || leaf_index >= n {
        return Err(MerkleError::InvalidProof(
            "leaf_index out of range for tree_size",
        ));
    }
    let mut path = Vec::with_capacity(if n > 1 { bit_len_usize(n) } else { 0 });
    if n > 1 {
        build_audit_path(leaf_hashes, leaf_index, &mut path);
    }
    Ok(InclusionProof {
        leaf_index: leaf_index as u64,
        tree_size: n as u64,
        leaf_hash: leaf_hashes[leaf_index],
        audit_path: path,
    })
}

fn build_audit_path(leaves: &[[u8; 32]], idx: usize, dst: &mut Vec<[u8; 32]>) {
    let n = leaves.len();
    if n <= 1 {
        return;
    }
    let k = largest_power_of_two_less_than(n);
    if idx < k {
        build_audit_path(&leaves[..k], idx, dst);
        dst.push(merkle_root(&leaves[k..]));
    } else {
        build_audit_path(&leaves[k..], idx - k, dst);
        dst.push(merkle_root(&leaves[..k]));
    }
}

/// Verifies `proof` against `expected_root` using the fail-closed RFC 6962 /
/// RFC 9162 Section 2.1.3.2 verification algorithm and constant-time root comparison.
///
/// Callers verifying untrusted proofs against a committed state root should
/// prefer [`verify_inclusion_proof_against`] to pin both `tree_size` and
/// `expected_root`.
pub fn verify_inclusion_proof(
    proof: &InclusionProof,
    expected_root: &[u8; 32],
) -> Result<(), MerkleError> {
    if proof.tree_size == 0 || proof.leaf_index >= proof.tree_size {
        return Err(MerkleError::InvalidProof(
            "leaf_index out of range for tree_size",
        ));
    }

    let mut fn_idx = proof.leaf_index;
    let mut sn = proof.tree_size - 1;
    let mut r = proof.leaf_hash;

    for p in &proof.audit_path {
        if sn == 0 {
            return Err(MerkleError::InvalidProof(
                "unexpected trailing audit path nodes",
            ));
        }
        if (fn_idx & 1) == 1 || fn_idx == sn {
            r = hash_merkle_node(p, &r);
            while (fn_idx & 1) == 0 && fn_idx != 0 {
                fn_idx >>= 1;
                sn >>= 1;
            }
        } else {
            r = hash_merkle_node(&r, p);
        }
        fn_idx >>= 1;
        sn >>= 1;
    }

    if sn != 0 {
        return Err(MerkleError::InvalidProof("incomplete audit path"));
    }
    if !ct_eq_slices(&r, expected_root) {
        return Err(MerkleError::ProofFailed(
            "computed root does not match expected root",
        ));
    }
    Ok(())
}

/// Verifies `proof` while pinning both `expected_tree_size` and `expected_root`.
pub fn verify_inclusion_proof_against(
    proof: &InclusionProof,
    expected_tree_size: u64,
    expected_root: &[u8; 32],
) -> Result<(), MerkleError> {
    if proof.tree_size != expected_tree_size {
        return Err(MerkleError::InvalidProof(
            "proof tree_size does not match expected tree_size",
        ));
    }
    verify_inclusion_proof(proof, expected_root)
}

/// RFC 6962 Section 2.1.2 append-only consistency proof proving that a Merkle
/// tree of size `old_size` and root `old_root` is an immutable prefix of a
/// tree of size `new_size` and root `new_root`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ConsistencyProof {
    /// Size of the older committed Merkle tree (`0 <= old_size <= new_size`).
    pub old_size: u64,
    /// Size of the newer committed Merkle tree.
    pub new_size: u64,
    /// 32-byte Merkle root of the older tree.
    pub old_root: [u8; 32],
    /// 32-byte Merkle root of the newer tree.
    pub new_root: [u8; 32],
    /// RFC 6962 Section 2.1.2 consistency subproof path hashes.
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub proof_path: Vec<[u8; 32]>,
}

/// Generates an RFC 6962 Section 2.1.2 append-only consistency proof from the
/// first `old_size` leaves of `leaf_hashes` to all leaves in `leaf_hashes`.
pub fn compute_consistency_proof(
    leaf_hashes: &[[u8; 32]],
    old_size: usize,
) -> Result<ConsistencyProof, MerkleError> {
    let new_size = leaf_hashes.len();
    if old_size > new_size {
        return Err(MerkleError::InvalidProof(
            "old_size out of range for new_size",
        ));
    }

    let old_root = merkle_root(&leaf_hashes[..old_size]);
    let new_root = merkle_root(leaf_hashes);

    let mut path = Vec::with_capacity(if old_size > 0 && old_size < new_size {
        bit_len_usize(new_size) + 1
    } else {
        0
    });
    if old_size > 0 && old_size < new_size {
        build_consistency_subproof(old_size, leaf_hashes, true, &mut path);
    }

    Ok(ConsistencyProof {
        old_size: old_size as u64,
        new_size: new_size as u64,
        old_root,
        new_root,
        proof_path: path,
    })
}

/// Implements RFC 6962 Section 2.1.2 `SUBPROOF(m, D[n], b)`.
fn build_consistency_subproof(
    m: usize,
    leaves: &[[u8; 32]],
    complete: bool,
    dst: &mut Vec<[u8; 32]>,
) {
    let n = leaves.len();
    if m == n {
        if !complete {
            dst.push(merkle_root(leaves));
        }
        return;
    }
    let k = largest_power_of_two_less_than(n);
    if m <= k {
        build_consistency_subproof(m, &leaves[..k], complete, dst);
        dst.push(merkle_root(&leaves[k..]));
    } else {
        build_consistency_subproof(m - k, &leaves[k..], false, dst);
        dst.push(merkle_root(&leaves[..k]));
    }
}

/// Verifies an RFC 6962 Section 2.1.2 / RFC 9162 Section 2.1.4.2 append-only
/// consistency proof fail-closed using constant-time root comparisons.
///
/// Callers verifying untrusted proofs against externally pinned roots should
/// prefer [`verify_consistency_proof_against`].
pub fn verify_consistency_proof(proof: &ConsistencyProof) -> Result<(), MerkleError> {
    if proof.old_size > proof.new_size {
        return Err(MerkleError::InvalidProof("old_size exceeds new_size"));
    }

    if proof.old_size == 0 {
        if !proof.proof_path.is_empty() {
            return Err(MerkleError::InvalidProof(
                "empty-tree consistency proof must have empty path",
            ));
        }
        if !ct_eq_slices(&proof.old_root, &EMPTY_MERKLE_ROOT) {
            return Err(MerkleError::ProofFailed(
                "old_size 0 root does not match empty tree root",
            ));
        }
        if proof.new_size == 0 && !ct_eq_slices(&proof.new_root, &EMPTY_MERKLE_ROOT) {
            return Err(MerkleError::ProofFailed(
                "new_size 0 root does not match empty tree root",
            ));
        }
        return Ok(());
    }

    if proof.old_size == proof.new_size {
        if !proof.proof_path.is_empty() {
            return Err(MerkleError::InvalidProof(
                "equal-size consistency proof must have empty path",
            ));
        }
        if !ct_eq_slices(&proof.old_root, &proof.new_root) {
            return Err(MerkleError::ProofFailed("equal-size roots diverge"));
        }
        return Ok(());
    }

    if proof.proof_path.is_empty() {
        return Err(MerkleError::InvalidProof("missing consistency proof path"));
    }

    let mut fn_idx = proof.old_size - 1;
    let mut sn = proof.new_size - 1;

    let (mut fr, mut sr, rest) = if proof.old_size.is_power_of_two() {
        (proof.old_root, proof.old_root, proof.proof_path.as_slice())
    } else {
        (
            proof.proof_path[0],
            proof.proof_path[0],
            &proof.proof_path[1..],
        )
    };

    while (fn_idx & 1) == 1 {
        fn_idx >>= 1;
        sn >>= 1;
    }

    for c in rest {
        if sn == 0 {
            return Err(MerkleError::InvalidProof(
                "unexpected trailing consistency path nodes",
            ));
        }
        if (fn_idx & 1) == 1 || fn_idx == sn {
            fr = hash_merkle_node(c, &fr);
            sr = hash_merkle_node(c, &sr);
            while (fn_idx & 1) == 0 && fn_idx != 0 {
                fn_idx >>= 1;
                sn >>= 1;
            }
        } else {
            sr = hash_merkle_node(&sr, c);
        }
        fn_idx >>= 1;
        sn >>= 1;
    }

    if sn != 0 {
        return Err(MerkleError::InvalidProof("incomplete consistency path"));
    }

    let old_ok = ct_eq_slices(&fr, &proof.old_root);
    let new_ok = ct_eq_slices(&sr, &proof.new_root);
    if !old_ok || !new_ok {
        return Err(MerkleError::ProofFailed(
            "consistency proof roots do not match",
        ));
    }
    Ok(())
}

/// Verifies `proof` while pinning both sizes and both committed roots in
/// constant time.
pub fn verify_consistency_proof_against(
    proof: &ConsistencyProof,
    expected_old_size: u64,
    expected_new_size: u64,
    expected_old_root: &[u8; 32],
    expected_new_root: &[u8; 32],
) -> Result<(), MerkleError> {
    if proof.old_size != expected_old_size || proof.new_size != expected_new_size {
        return Err(MerkleError::InvalidProof(
            "proof sizes do not match expected sizes",
        ));
    }
    let old_match = ct_eq_slices(&proof.old_root, expected_old_root);
    let new_match = ct_eq_slices(&proof.new_root, expected_new_root);
    if !old_match || !new_match {
        return Err(MerkleError::ProofFailed(
            "proof roots do not match pinned roots",
        ));
    }
    verify_consistency_proof(proof)
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;

    fn make_test_leaves(n: usize) -> Vec<[u8; 32]> {
        (0..n)
            .map(|i| hash_merkle_leaf(MERKLE_DOMAIN_ENTRY_V1, &(i as u64).to_be_bytes()))
            .collect()
    }

    #[test]
    fn empty_root_matches_formula_and_domain_separation() {
        let computed = hash_merkle_leaf(MERKLE_DOMAIN_EMPTY_V1, &[]);
        assert_eq!(EMPTY_MERKLE_ROOT, computed);
        assert_eq!(empty_merkle_root(), computed);
        assert_eq!(merkle_root(&[]), computed);

        // Sub-domain tags yield disjoint leaf digests for identical payloads.
        let payload = b"identical-payload";
        let h_acct = hash_merkle_leaf(MERKLE_DOMAIN_ACCOUNT_V1, payload);
        let h_entry = hash_merkle_leaf(MERKLE_DOMAIN_ENTRY_V1, payload);
        let h_audit = hash_merkle_leaf(MERKLE_DOMAIN_AUDIT_V1, payload);
        assert_ne!(h_acct, h_entry);
        assert_ne!(h_acct, h_audit);
        assert_ne!(h_entry, h_audit);

        // Leaf (0x00) vs internal node (0x01) second-preimage separation.
        let left: [u8; 32] = Sha256::digest(b"left").into();
        let right: [u8; 32] = Sha256::digest(b"right").into();
        let node = hash_merkle_node(&left, &right);
        let mut combined = [0u8; 64];
        combined[..32].copy_from_slice(&left);
        combined[32..].copy_from_slice(&right);
        assert_ne!(node, hash_merkle_leaf("", &combined));

        // Single-leaf tree returns leaf hash verbatim.
        assert_eq!(merkle_root(&[h_entry]), h_entry);
    }

    #[test]
    fn inclusion_proof_exhaustive_sizes_1_to_33_and_tamper_modes() {
        for size in 1..=33 {
            let leaves = make_test_leaves(size);
            let root = merkle_root(&leaves);
            for idx in 0..size {
                let proof = compute_inclusion_proof(&leaves, idx).expect("inclusion proof");
                assert_eq!(proof.leaf_index, idx as u64);
                assert_eq!(proof.tree_size, size as u64);
                assert_eq!(verify_inclusion_proof(&proof, &root), Ok(()));
                assert_eq!(
                    verify_inclusion_proof_against(&proof, size as u64, &root),
                    Ok(())
                );

                // Every bit flip in leaf hash must fail verification.
                let mut bad_leaf = proof.clone();
                bad_leaf.leaf_hash[0] ^= 0x01;
                assert!(matches!(
                    verify_inclusion_proof(&bad_leaf, &root),
                    Err(MerkleError::ProofFailed(_))
                ));
            }
        }

        // Invalid generation inputs.
        assert!(matches!(
            compute_inclusion_proof(&[], 0),
            Err(MerkleError::InvalidProof(_))
        ));
        let leaves = make_test_leaves(11);
        let root = merkle_root(&leaves);
        assert!(matches!(
            compute_inclusion_proof(&leaves, 11),
            Err(MerkleError::InvalidProof(_))
        ));

        let base = compute_inclusion_proof(&leaves, 5).expect("base proof");

        // Wrong expected root.
        let mut wrong_root = root;
        wrong_root[31] ^= 0x80;
        assert!(matches!(
            verify_inclusion_proof(&base, &wrong_root),
            Err(MerkleError::ProofFailed(_))
        ));

        // Wrong leaf index.
        let mut bad_idx = base.clone();
        bad_idx.leaf_index = 4;
        assert!(verify_inclusion_proof(&bad_idx, &root).is_err());

        // Wrong tree size crossing power-of-two boundary.
        let mut bad_size = base.clone();
        bad_size.tree_size = 17;
        assert!(verify_inclusion_proof(&bad_size, &root).is_err());

        // Right-spine tree size mutation 11 -> 12.
        let mut right_spine = compute_inclusion_proof(&leaves, 10).expect("right spine");
        right_spine.tree_size = 12;
        assert!(verify_inclusion_proof(&right_spine, &root).is_err());

        // Opaque-sibling tree size mutation pinned by verify_inclusion_proof_against.
        let mut bad_opaque = base.clone();
        bad_opaque.tree_size = 12;
        assert!(matches!(
            verify_inclusion_proof_against(&bad_opaque, 11, &root),
            Err(MerkleError::InvalidProof(_))
        ));

        // Truncated path.
        let mut trunc = base.clone();
        trunc.audit_path.pop();
        assert!(matches!(
            verify_inclusion_proof(&trunc, &root),
            Err(MerkleError::InvalidProof(_))
        ));

        // Extra trailing node.
        let mut extra = base.clone();
        extra.audit_path.push(leaves[0]);
        assert!(matches!(
            verify_inclusion_proof(&extra, &root),
            Err(MerkleError::InvalidProof(_))
        ));

        // Mutated sibling at every depth.
        for i in 0..base.audit_path.len() {
            let mut mutated = base.clone();
            mutated.audit_path[i][0] ^= 0xff;
            assert!(matches!(
                verify_inclusion_proof(&mutated, &root),
                Err(MerkleError::ProofFailed(_))
            ));
        }

        // Size-1 tree with spurious audit_path fails closed.
        let single = make_test_leaves(1);
        let single_root = merkle_root(&single);
        let spurious = InclusionProof {
            leaf_index: 0,
            tree_size: 1,
            leaf_hash: single[0],
            audit_path: vec![leaves[0]],
        };
        assert!(matches!(
            verify_inclusion_proof(&spurious, &single_root),
            Err(MerkleError::InvalidProof(_))
        ));
    }

    #[test]
    fn consistency_proof_exhaustive_pairs_0_to_33_and_rfc6962_examples() {
        let all = make_test_leaves(33);
        for new_size in 0..=33 {
            let leaves = &all[..new_size];
            let new_root = merkle_root(leaves);
            for old_size in 0..=new_size {
                let old_root = merkle_root(&leaves[..old_size]);
                let proof = compute_consistency_proof(leaves, old_size).expect("consistency proof");
                assert_eq!(verify_consistency_proof(&proof), Ok(()));
                assert_eq!(
                    verify_consistency_proof_against(
                        &proof,
                        old_size as u64,
                        new_size as u64,
                        &old_root,
                        &new_root,
                    ),
                    Ok(())
                );
            }
        }

        // RFC 6962 Section 2.1.3 structure lengths for m=3,4,6 -> n=7.
        let leaves7 = &all[..7];
        assert_eq!(
            compute_consistency_proof(leaves7, 3)
                .unwrap()
                .proof_path
                .len(),
            4
        );
        assert_eq!(
            compute_consistency_proof(leaves7, 4)
                .unwrap()
                .proof_path
                .len(),
            1
        );
        assert_eq!(
            compute_consistency_proof(leaves7, 6)
                .unwrap()
                .proof_path
                .len(),
            3
        );
    }

    #[test]
    fn consistency_proof_adversarial_split_view_and_tamper_rejection() {
        let leaves = make_test_leaves(10);
        let old_root = merkle_root(&leaves[..6]);
        let valid = compute_consistency_proof(&leaves, 6).expect("valid consistency");

        // 1. Silent historical prefix leaf rewrite fails against pinned old_root.
        let mut modified = leaves.clone();
        modified[2][0] ^= 0x01;
        let mut forged = compute_consistency_proof(&modified, 6).unwrap();
        forged.old_root = old_root;
        assert!(matches!(
            verify_consistency_proof(&forged),
            Err(MerkleError::ProofFailed(_))
        ));

        // 2. Reordering historical leaves fails against pinned old_root.
        let mut reordered = leaves.clone();
        reordered.swap(1, 2);
        let reordered_proof = compute_consistency_proof(&reordered, 6).unwrap();
        assert!(matches!(
            verify_consistency_proof_against(
                &reordered_proof,
                6,
                10,
                &old_root,
                &reordered_proof.new_root
            ),
            Err(MerkleError::ProofFailed(_))
        ));

        // 3. Deleting a leaf from the historical prefix fails against pinned old_root.
        let mut deleted = leaves[..2].to_vec();
        deleted.extend_from_slice(&leaves[3..]);
        let deleted_proof = compute_consistency_proof(&deleted, 6).unwrap();
        assert!(matches!(
            verify_consistency_proof_against(
                &deleted_proof,
                6,
                9,
                &old_root,
                &deleted_proof.new_root
            ),
            Err(MerkleError::ProofFailed(_))
        ));

        // 4. Mutate every proof path element, truncate, and extend.
        for i in 0..valid.proof_path.len() {
            let mut mutated = valid.clone();
            mutated.proof_path[i][15] ^= 0x42;
            assert!(matches!(
                verify_consistency_proof(&mutated),
                Err(MerkleError::ProofFailed(_))
            ));
        }

        let mut trunc = valid.clone();
        trunc.proof_path.pop();
        assert!(matches!(
            verify_consistency_proof(&trunc),
            Err(MerkleError::InvalidProof(_))
        ));

        let mut extra = valid.clone();
        extra.proof_path.push(leaves[0]);
        assert!(matches!(
            verify_consistency_proof(&extra),
            Err(MerkleError::InvalidProof(_))
        ));

        // 5. Structural errors.
        assert!(matches!(
            compute_consistency_proof(&leaves, 11),
            Err(MerkleError::InvalidProof(_))
        ));
        let mut bad_sizes = valid.clone();
        bad_sizes.old_size = 10;
        bad_sizes.new_size = 6;
        assert!(matches!(
            verify_consistency_proof(&bad_sizes),
            Err(MerkleError::InvalidProof(_))
        ));

        let bad_empty_old = ConsistencyProof {
            old_size: 0,
            new_size: 4,
            old_root: leaves[0],
            new_root: merkle_root(&leaves[..4]),
            proof_path: Vec::new(),
        };
        assert!(matches!(
            verify_consistency_proof(&bad_empty_old),
            Err(MerkleError::ProofFailed(_))
        ));

        let bad_empty_new = ConsistencyProof {
            old_size: 0,
            new_size: 0,
            old_root: EMPTY_MERKLE_ROOT,
            new_root: leaves[0],
            proof_path: Vec::new(),
        };
        assert!(matches!(
            verify_consistency_proof(&bad_empty_new),
            Err(MerkleError::ProofFailed(_))
        ));

        let bad_empty_path = ConsistencyProof {
            old_size: 0,
            new_size: 4,
            old_root: EMPTY_MERKLE_ROOT,
            new_root: merkle_root(&leaves[..4]),
            proof_path: vec![leaves[0]],
        };
        assert!(matches!(
            verify_consistency_proof(&bad_empty_path),
            Err(MerkleError::InvalidProof(_))
        ));

        let bad_eq = ConsistencyProof {
            old_size: 4,
            new_size: 4,
            old_root: merkle_root(&leaves[..4]),
            new_root: merkle_root(&leaves[..5]),
            proof_path: Vec::new(),
        };
        assert!(matches!(
            verify_consistency_proof(&bad_eq),
            Err(MerkleError::ProofFailed(_))
        ));

        let bad_eq_path = ConsistencyProof {
            old_size: 4,
            new_size: 4,
            old_root: merkle_root(&leaves[..4]),
            new_root: merkle_root(&leaves[..4]),
            proof_path: vec![leaves[0]],
        };
        assert!(matches!(
            verify_consistency_proof(&bad_eq_path),
            Err(MerkleError::InvalidProof(_))
        ));

        let missing_path = ConsistencyProof {
            old_size: 4,
            new_size: 7,
            old_root: merkle_root(&leaves[..4]),
            new_root: merkle_root(&leaves[..7]),
            proof_path: Vec::new(),
        };
        assert!(matches!(
            verify_consistency_proof(&missing_path),
            Err(MerkleError::InvalidProof(_))
        ));

        // Pinned size mismatch fails closed.
        assert!(matches!(
            verify_consistency_proof_against(&valid, 5, 10, &valid.old_root, &valid.new_root),
            Err(MerkleError::InvalidProof(_))
        ));
    }

    #[test]
    fn property_randomized_large_trees_inclusion_consistency_and_split_view() {
        // Deterministic xorshift64* PRNG for repeatable no_std property checks.
        let mut state: u64 = 0x2026_1230_51a7_ec01;
        let mut next_u64 = || {
            state ^= state >> 12;
            state ^= state << 25;
            state ^= state >> 27;
            state.wrapping_mul(0x2545_f491_4f6c_dd1d)
        };

        let pool = make_test_leaves(129);
        for _ in 0..120 {
            let new_size = 1 + (next_u64() as usize % 129);
            let old_size = next_u64() as usize % (new_size + 1);
            let idx = next_u64() as usize % new_size;
            let leaves = &pool[..new_size];
            let old_root = merkle_root(&leaves[..old_size]);
            let new_root = merkle_root(leaves);

            // Inclusion round-trip and random bit-flip rejection.
            let inc = compute_inclusion_proof(leaves, idx).expect("inc");
            assert_eq!(
                verify_inclusion_proof_against(&inc, new_size as u64, &new_root),
                Ok(())
            );
            let byte_pos = next_u64() as usize % 32;
            let bit_mask = 1u8 << (next_u64() % 8);
            let mut bad_inc = inc.clone();
            bad_inc.leaf_hash[byte_pos] ^= bit_mask;
            assert!(verify_inclusion_proof(&bad_inc, &new_root).is_err());

            // Consistency round-trip and split-view prefix rewrite rejection.
            let cons = compute_consistency_proof(leaves, old_size).expect("cons");
            assert_eq!(
                verify_consistency_proof_against(
                    &cons,
                    old_size as u64,
                    new_size as u64,
                    &old_root,
                    &new_root,
                ),
                Ok(())
            );
            if old_size > 0 && old_size < new_size {
                let target = next_u64() as usize % old_size;
                let mut forked = leaves.to_vec();
                forked[target][byte_pos] ^= bit_mask;
                let forked_cons = compute_consistency_proof(&forked, old_size).expect("forked");
                assert!(verify_consistency_proof_against(
                    &forked_cons,
                    old_size as u64,
                    new_size as u64,
                    &old_root,
                    &forked_cons.new_root,
                )
                .is_err());
            }
        }
    }

    #[test]
    fn serde_roundtrip_and_go_null_slice_compatibility() {
        let leaves = make_test_leaves(1);
        let inc = compute_inclusion_proof(&leaves, 0).unwrap();
        let json = serde_json::to_string(&inc).unwrap();
        let back: InclusionProof = serde_json::from_str(&json).unwrap();
        assert_eq!(back, inc);

        // Go serializes nil slice AuditPath as JSON null.
        let go_null_json = json.replace("\"audit_path\":[]", "\"audit_path\":null");
        let from_go: InclusionProof = serde_json::from_str(&go_null_json).unwrap();
        assert_eq!(from_go, inc);

        let cons = compute_consistency_proof(&leaves, 1).unwrap();
        let cjson = serde_json::to_string(&cons).unwrap();
        let go_null_cjson = cjson.replace("\"proof_path\":[]", "\"proof_path\":null");
        let cfrom_go: ConsistencyProof = serde_json::from_str(&go_null_cjson).unwrap();
        assert_eq!(cfrom_go, cons);
    }
}
