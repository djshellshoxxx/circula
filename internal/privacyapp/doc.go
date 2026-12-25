// Package privacyapp wires Circula's pure selective disclosure, authorization,
// and blinded witness primitives (internal/disclosure) together with migration
// 0039_privacy_disclosure.sql into operational SQLite-backed application
// services.
//
// # Capabilities
//
//   - Authorized selective disclosure export (disclosure_export.go): evaluates
//     disclosure.AuthorizeDisclosure against live SQLite state (including
//     tenant isolation, MFA, conflict-of-interest, dual-control, and
//     unconditional break-glass refusal), extracts only allowlisted fields,
//     commits them into an RFC 6962 salted Merkle tree, attaches an optional
//     signed delayed-disclosure embargo window, derives audience-scoped
//     pairwise pseudonyms, and records a metadata-minimal row in
//     disclosure_audit_log with zero plaintext values, salts, or PII.
//   - Delayed activity disclosure & public/private summary separation
//     (delayed_disclosure.go): emits aggregate summaries that exclude recent
//     trades within DelayWindow and suppress cohort counts/breakdowns when the
//     active member cohort is below MinCohort.
//   - Forward-secret encrypted ephemeral messaging (ephemeral_msg.go): uses
//     standard Go crypto primitives (crypto/ecdh X25519 +
//     golang.org/x/crypto/hkdf SHA-256 + AES-256-GCM) with per-message fresh
//     ephemeral keys, context-bound AAD, expiration enforcement, best-effort
//     key scrubbing via clear(), and deterministic expiry purging.
//   - Retention enforcement engine (retention.go): prunes caller-specified
//     expired data classes under explicit TTLs (never hardcoding unapproved
//     legal retention policies, per docs/DECISIONS.md §5/§6) with dry-run
//     preview support and append-only count logging in
//     retention_enforcement_runs. Append-only ledger and audit tables are never
//     modified or deleted.
//   - Blinded external witness anchoring bridge (witness_bridge.go): creates
//     privacy-minimized WitnessCheckpointSummary records identified solely by
//     disclosure.BlindedScopeID, coordinates M-of-N witness cosigning, and
//     persists/verifies rollback- and equivocation-resistant anchor logs via
//     disclosure.FileAnchorStore.
//
// # Residual Limitations
//
// This package inherits all threat assumptions (TA-1..TA-11) and residual
// privacy limitations documented in internal/disclosure:
//
//   - Live host compromise and hosted operator visibility (TA-3, TA-5) are
//     outside runtime confidentiality guarantees.
//   - Go's garbage-collected runtime cannot guarantee complete erasure of
//     transient copies or expanded AES key schedules; clear() provides
//     best-effort scrubbing of key byte slices.
//   - Pairwise pseudonyms prevent direct cross-audience linkage, not
//     statistical correlation across colluding audiences using unique amounts
//     or ledger timing metadata.
package privacyapp
