// Package disclosure implements Circula's portable, standard-library-only
// privacy-preserving selective disclosure, explicit disclosure authorization,
// and blockchain-agnostic blinded external witness primitives
// (`circula.disclosure.v1` and `circula.witness.anchor.v1`).
//
// # Architectural Boundary
//
// This package is a pure verification and authorization library with zero
// third-party module dependencies and zero blockchain or consensus coupling.
// It does not modify Circula's single-writer embedded SQLite ledger
// architecture and does not wire runtime HTTP or API endpoints (optional trade
// receipts/certificates remain future/unwired under FNET-203 until separately
// approved by the project owner).
//
// # Protocol-Level Privacy Guarantees
//
//   - Separation of public verification evidence from private transaction data:
//     PublicVerificationContext and WitnessCheckpointSummary carry only
//     sequence counters, cryptographic digests/roots, and aggregate verification
//     flags—never member names, raw member/person IDs, counterparty IDs, notes,
//     or individual balances.
//   - Salted domain-separated field commitments: CommitField binds each field
//     name, value, and mandatory 32-byte non-zero high-entropy salt under
//     "circula.field.commit.v1\n", resisting offline rainbow and dictionary
//     attacks against low-entropy ledger fields (amounts, statuses, enums).
//   - Selective disclosure via RFC 6962-style SHA-256 Merkle proofs:
//     BuildFieldTree commits sorted fields into FieldsRoot with leaf domain
//     0x00 || "circula.disclosure.leaf.v1\n" and internal node domain 0x01,
//     allowing holders to disclose only a minimal subset of fields while
//     keeping omitted fields (such as counterparty_id or note) hidden behind
//     cryptographically verified inclusion proofs.
//   - Correlation and metadata resistance: DeriveScopedPseudonym produces
//     audience-scoped HMAC-SHA256 pairwise pseudonyms that are unlinkable across
//     distinct verifier audiences without the scope key; BlindedScopeID hides
//     internal network UUIDv7s and slugs from external witnesses; purpose-bound
//     field allowlists and a fail-closed global forbidden-field denylist prevent
//     accidental disclosure of credentials, tokens, contact data, IP addresses,
//     request IDs, idempotency references, or activity signals.
//   - Fail-closed authorization policy: AuthorizeDisclosure enforces subject
//     consent, tenant isolation (CPS-015), unconditional break-glass exclusion
//     (A3-F02), membership status restrictions, MFA, conflict-of-interest
//     exclusion (CPS-014), and dual-control elevation for sensitive
//     network-scoped disclosures.
//   - Strict Ed25519 authentication and witness non-equivocation: both
//     DisclosureBundle and WitnessRecord verification reject non-canonical
//     compressed curve coordinates (y >= 2^255 - 19), all eight Curve25519
//     small-order torsion points, non-canonical x=0 sign encodings, malleable
//     scalars (S >= L), rollbacks, and split-view equivocation.
//
// # Compartmentalized Trust Boundaries
//
// This package complements Circula's six runtime boundaries (TB1 HTTP edge,
// TB2 service authorization and domain core, TB3 persistence and local
// integrity, TB4 host/backups/configuration, TB5 platform operator break-glass,
// TB6 cross-network isolation) by formalizing TB7: an external blinded witness
// and verifier plane that authenticates monotonic integrity without access to
// private ledger payloads or internal network identifiers.
//
// # Explicit Threat Assumptions (TA-1 .. TA-11)
//
//   - TA-1 (Tenant distrust): networks are mutually distrusting tenants.
//   - TA-2 (Untrusted clients): clients and verifiers cannot assert authority.
//   - TA-3 (Host compromise limit): live host root/memory compromise is outside
//     runtime confidentiality guarantees; post-hoc tampering detection depends
//     on off-host/TB7 witness separation.
//   - TA-4 (Transport security): TLS termination protects data in transit.
//   - TA-5 (Hosted operator visibility): a hosted platform operator with live
//     host access can technically read stored database data; this package does
//     not provide client-side end-to-end encryption against the host.
//   - TA-6 / TA-7 (Real-world claims and collusion): cryptographic proofs verify
//     ledger commitments, not off-ledger delivery or absence of wash trading.
//   - TA-8 (CSPRNG integrity): OS entropy (crypto/rand) is assumed uncompromised
//     and failures must fail closed.
//   - TA-9 (Key separation): external witness guarantees hold only when witness
//     signing keys and anchor stores are separated from the database host.
//   - TA-10 (Asymmetric witness separation): Ed25519 signatures separate
//     signing authority from public verification authority.
//   - TA-11 (Storage durability): witness anchoring complements, and does not
//     replace, host SQLite durability configuration.
//
// # Documented Residual Limitations (No Unconditional Anonymity Claim)
//
// This package does NOT claim unconditional anonymity, zero-knowledge hiding
// from a live host operator, or completion of an independent external security
// audit. Residual privacy surfaces include:
//
//   - Hosted operator visibility (TA-5) and live host memory exposure (TA-3),
//     including Go's garbage-collected runtime semantics where clear() provides
//     best-effort scrubbing of signer key buffers rather than hardware-enforced
//     erasure of all transient memory copies.
//   - Post-erasure graph, amount, and timing metadata correlation: if two
//     distinct audiences collude out-of-band and compare unique transaction
//     amounts, exact timestamps, or ledger sequence numbers, pairwise pseudonyms
//     alone cannot prevent statistical linkage; network-level traffic analysis
//     is likewise outside this layer.
//   - Residual personal-data surfaces PRIV-01 through PRIV-05 tracked in
//     Circula's privacy inventory and audits: PRIV-01 (person_activity
//     last_seen_at and person_prefs time_zone), PRIV-02 (challenge free text),
//     PRIV-03 (SQLite WAL frames retaining pre-erasure bytes after a PASSIVE
//     checkpoint, also tracked as A3-F07), PRIV-04 (pre-erasure encrypted
//     backup retention windows), and PRIV-05 (immutable audit reason strings).
package disclosure
