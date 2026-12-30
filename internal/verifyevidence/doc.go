// Package verifyevidence provides portable, offline, zero-database, zero-HTTP
// independent verification for Circula ledger snapshots, audit chains,
// off-host audit anchors, externally retained checkpoints, best-effort audit
// mirrors, administrative governance transitions, and selective Merkle
// inclusion proofs.
//
// # Trust Model and Guarantee Taxonomy
//
// Independent verification MUST distinguish what a check actually proves from
// what remains an unverified trust assumption. Every VerificationResult
// classifies its strongest achieved guarantee using GuaranteeLevel:
//
//   - failed: One or more invariant, cryptographic, consistency, or governance
//     checks failed. No guarantee is asserted.
//
//   - self_consistent_only: Locally supplied ledger invariants and/or an
//     unkeyed SHA-256 audit hash chain and audit_heads passed. A local hash
//     chain alone detects accidental corruption, silent row edits, or partial
//     tail deletion without head updates. It does NOT protect against a
//     malicious operator with database write access who can rewrite the entire
//     database, hash chain, and audit_heads consistently from scratch.
//
//   - hmac_anchored: Verified against an off-host HMAC-SHA256 audit-anchor v2
//     file (CPS-013 §4.1) using a supplied symmetric key. This defends against
//     a storage-only adversary who lacks the HMAC key, but does NOT defend
//     against an operator who holds the symmetric key and can rewrite both the
//     database and anchor file.
//
//   - externally_checkpointed: Verified against externally retained
//     checkpoint observation(s) authenticated by an independent asymmetric
//     signature verifier (CPS-013 §6, e.g., Ed25519 via CheckpointSignatureVerifier).
//     This detects single-operator history rewrite, database rollback, and
//     split-view equivocation relative to the verified witness(es).
//
//   - quorum_attested: Verified against externally retained checkpoint
//     observation(s) attested by a verified M-of-N threshold quorum of
//     independent witnesses (as confirmed by CheckpointSignatureVerifier). This
//     eliminates single-witness trust and detects operator rewrite, rollback,
//     and split-view equivocation up to the quorum's corruption threshold.
//
// Every VerificationResult always populates TrustAssumptions and ResidualRisks
// explicitly so downstream auditors, tools, and members never mistake local
// self-consistency for operator-resistant finality.
package verifyevidence
