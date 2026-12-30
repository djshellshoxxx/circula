// Package recoveryapp implements distributed M-of-N (default 2-of-3)
// cryptographic recovery authorization ceremonies, state-commitment-verified
// database restoration, interrupted-restore inspection and safe recovery, and
// privacy-preserving read-only incident investigation and migration checks.
//
// All cryptographic verification delegates to internal/statecommit for strict
// RFC 8032 Ed25519 public-key and signature validation, canonical length-prefixed
// domain framing, and Merkle state commitments. Read-only inspection opens
// SQLite databases with mode=ro, trusted_schema=0, and PRAGMA query_only=ON
// without running migrations or checkpointing write-ahead logs.
package recoveryapp
