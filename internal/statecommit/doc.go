// Package statecommit implements portable, fail-closed, cryptographically
// verifiable state commitments, append-only Merkle proofs, authenticated ledger
// transition chains, and externally signed checkpoints (CPS-013 §6).
//
// This package depends exclusively on the Go standard library (SHA-256,
// RFC 8032 Ed25519, constant-time comparisons, and arbitrary-precision big.Int
// arithmetic) and introduces zero custom cryptographic primitives.
//
// # Cryptographic Integrity Guarantees vs. Trust Assumptions
//
// Cryptographic primitives establish mathematical integrity over data; they do
// not replace operational trust boundaries or key custody. Callers and auditors
// must distinguish what this package guarantees from what it assumes:
//
// Cryptographic Integrity Guarantees (assuming SHA-256 collision resistance
// and Ed25519 EUF-CMA unforgeability):
//
//   - Canonical state commitments (StateCommitment) bind DomainContext
//     (ProtocolVersion, InstanceID, NetworkID), sequence heads (LedgerSeq,
//     AuditSeq, AuditHash), and three domain-separated RFC 6962-style SHA-256
//     Merkle roots (AccountsRoot, EntriesRoot, AuditRoot) under a single
//     length-prefixed CommitmentHash.
//   - Exact arbitrary-precision (big.Int) conservation verification rejects
//     unauthorized cached balance adjustments, non-zero network totals,
//     single-sided or unbalanced transactions, duplicate or missing sequence
//     numbers, unknown accounts, and malformed audit anchors.
//   - RFC 6962 inclusion proofs verify membership of a specific leaf at its
//     exact index in a committed tree, and RFC 6962 Section 2.1.2 consistency
//     proofs verify that a newer entries or audit tree preserves an older tree
//     as an immutable append-only prefix without deletion, modification, or
//     reordering.
//   - Authenticated ledger transition chains (LedgerTransition) bind each
//     transition's DomainContext, PrevCommitmentHash, NextCommitmentHash,
//     transaction details, EntriesDigest, and audit head continuity so deleted,
//     reordered, duplicated, substituted, or cross-network/cross-instance
//     replayed transitions fail verification.
//   - Externally signed checkpoints (circula.checkpoint.v1, byte-for-byte
//     compatible with Rust circula-crypto, and circula.state.checkpoint.v1)
//     enforce strict RFC 8032 Ed25519 verification rejecting non-canonical
//     keys (y >= 2^255 - 19), all 8 small-order Curve25519 torsion points,
//     small-order signature R components, and malleable scalars (S >= L), as
//     well as fail-closed M-of-N threshold witness quorums.
//   - All commitment, root, audit hash, and key equality checks use constant-
//     time comparison (crypto/subtle.ConstantTimeCompare).
//
// Explicit Trust Assumptions (what cryptography alone CANNOT guarantee):
//
//   - Local-only chain limitation: A local hash chain, local Merkle tree, or
//     local StateCommitment stored solely alongside the database does NOT
//     defend against a malicious operator or compromised host capable of
//     rewriting the database and recomputing all local hashes from genesis.
//     Detecting full-database rollback, silent history rewrite, or split-view
//     equivocation against a host-level adversary requires anchoring state
//     commitments against externally retained signed checkpoints or
//     independent external witnesses.
//   - Public key authenticity: Verifying public keys and M-of-N quorum sets
//     must be distributed and pinned through an authenticated out-of-band
//     channel.
//   - Key separation and honesty threshold: Witness signing keys must remain
//     isolated from the live database host and backup storage media. For an
//     M-of-N quorum, security assumes fewer than M signers are compromised;
//     M colluding signers can sign an arbitrary checkpoint.
//   - Go memory zeroization boundary: Ed25519CheckpointSigner.Close scrubs its
//     private key slice via clear as defense-in-depth, but Go's garbage
//     collector and immutable strings prevent strict RAM zeroization against
//     a live-host memory adversary; high-assurance custody requires isolated
//     witness hosts or HSM/KMS signers.
//   - Off-ledger truthfulness: State commitments verify internal accounting
//     conservation and history continuity, not real-world delivery of goods or
//     absence of participant collusion.
//
// # Separation of Prevention, Detection, and Recovery
//
//   - Prevention (pre-acceptance enforcement): Strict domain validation,
//     fail-closed canonical Ed25519 key and signature validation, M-of-N quorum
//     policy checks (forbidding threshold 0 or > N, duplicate signer IDs,
//     aliased public keys, unknown signers, and any invalid signature), and
//     exact big.Int accounting checks reject malformed or unauthorized inputs
//     before acceptance.
//   - Detection (independent offline verification): Recomputing
//     StateCommitment detects balance drift, entry tampering, and conservation
//     violations; RFC 6962 consistency proofs detect silent prefix rewrites;
//     and VerifyMonotonicProgression / VerifyQuorumProgression /
//     VerifyStateCheckpointProgression compare a candidate checkpoint against
//     a trusted prior externally retained checkpoint to detect audit_seq,
//     ledger_seq, or backup_seq rollback, cross-network/cross-instance
//     substitution, and split-view equivocation.
//   - Recovery (operational containment): Cryptography detects violations but
//     cannot automatically heal corrupted state. Upon verification failure,
//     operators must freeze writes for the affected network, investigate root
//     cause, restore from an authenticated backup whose verified commitment
//     and checkpoint advance monotonically from externally retained witness
//     anchors, and rotate any compromised keys via MultiKeyCheckpointVerifier
//     or an updated M-of-N quorum policy.
package statecommit
