// Package sdkbridge provides the application-layer interoperability boundary
// between Circula's Go packages (domain, statecommit, verifyevidence, SQLite
// snapshots) and the portable Rust SDK / WebAssembly verification artifacts
// (circula-core, circula-crypto, circula-verify, and circula-wasm).
//
// It implements four protocol surfaces without modifying the frozen Rust SDK or
// docs/protocols/interface-contract.json:
//
//  1. Canonical CPS-017 wire minor-unit codecs matching
//     docs/protocols/minor-unit-vectors.json byte-for-byte, plus strict decimal
//     and ±MaxBalance-bounded helpers.
//  2. Complete RFC 9457 Problem Details / CPS-017 error-code mappings covering
//     all 20 Go domain.Code constants (noting DISC-06 and DISC-19 / D-06),
//     all 14 HTTP adapter codes, and the reserved member-has-open-balance code.
//  3. Versioned protocol negotiation (semver major-compatibility matching
//     circula-core::version) and canonical transaction/checkpoint envelopes.
//  4. Export adapters converting Go domain, SQLite, verifyevidence,
//     statecommit, audit-anchor v2, backup manifest v2, and CIRCBK1 header
//     structures into the exact JSON and binary formats consumed by
//     circula-verify and circula-wasm.
package sdkbridge
