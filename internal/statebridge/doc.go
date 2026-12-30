// Package statebridge connects Circula's operational SQLite ledger tables
// (networks, network_policies, accounts, transactions, entries,
// posting_credit_checks, audit_events, audit_subjects, audit_heads) to the
// pure cryptographic commitment engine (internal/statecommit) and offline
// evidence verifier (internal/verifyevidence).
//
// SQLite is treated strictly as untrusted storage rather than an authority:
// every extraction runs inside a read-only SQL snapshot transaction, every
// account balance is independently reconstructed from raw entries using exact
// arbitrary-precision math/big.Int arithmetic, and all commitments, transitions,
// RFC 6962 Merkle proofs, credit-limit witnesses, and audit chains are verified
// independently of SQLite triggers or cached columns.
//
// # Separation of Prevention, Detection, and Recovery
//
//   - Prevention: strict read-only queries, fail-closed canonical Ed25519 key
//     and signature checks, M-of-N threshold quorum policy validation, symlink
//     and non-regular file rejection, and atomic fsynced checkpoint writes.
//   - Detection: exact big.Int balance and conservation checks, LED-5 witness
//     replay, interrupted/orphan transaction anomaly checks, RFC 6962 inclusion
//     and consistency proofs across checkpoints, deterministic transition chain
//     replay, and rollback/truncation/equivocation detection against externally
//     retained signed checkpoints.
//   - Recovery: cryptographic verification detects tampering but cannot heal
//     corrupted state automatically. Operators must freeze network writes,
//     preserve forensic evidence, restore from an authenticated backup whose
//     verified commitment progresses monotonically from externally retained
//     witness anchors, and rotate compromised keys.
//
// # Trust Model Limitation
//
// Operator-only signatures and local hash chains do NOT prevent a malicious
// operator with database write access (or signing-key custody) from rewriting
// history. Resistance to host-level rewrite, rollback, and split-view
// equivocation requires witness signing keys and checkpoint logs retained
// independently of the database host, ideally under an M-of-N quorum where
// fewer than M signers collude.
package statebridge
