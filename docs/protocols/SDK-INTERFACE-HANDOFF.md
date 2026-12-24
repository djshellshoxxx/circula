# SDK Interface Handoff — Protocol Integrity Consolidation (Swarms A–D)

- **Baseline Commit:** `fa291037c5cbb1d76d8f19ba80466a812760d45c`
- **Status:** `recovered-not-approved` (additive protocol formalization & Go verification stack; **zero** edits to `sdk/rust/**`, `sdk/coordination/**`, `cmd/circula/**`, `internal/econ/**`, `internal/web/**`, `internal/api/**`, `site/**`, `go.mod`, `go.sum`, `docs/protocols/interface-contract.json`, or any of the 90 files pinned in `interface-contract.json`)
- **Additive Pin Manifest:** [`protocol-integrity-manifest.json`](protocol-integrity-manifest.json) (schema: [`protocol-integrity-manifest.schema.json`](protocol-integrity-manifest.schema.json))
- **Ownership & Coordination Manifest:** [`PROTOCOL-OWNERSHIP.json`](PROTOCOL-OWNERSHIP.json)
- **Discrepancy Register:** [`DISCREPANCY-REGISTER.md`](DISCREPANCY-REGISTER.md)
- **Privacy & Trust Architecture:** [`PRIVACY-TRUST-ARCHITECTURE.md`](PRIVACY-TRUST-ARCHITECTURE.md)

## 1. Compatibility Guarantee

To preserve the existing Rust SDK conformance suite invariant (`sdk/rust/crates/circula-conformance/tests/conformance_suite.rs` asserts `pins == 90` and exact vector counts on existing fixtures), every new artifact in this handoff is **strictly additive**:

1. `docs/protocols/interface-contract.json` and all 90 of its pinned files are **byte-identical** to `main@fa291037c5cbb1d76d8f19ba80466a812760d45c`.
2. New schemas, state machines, rule models, conformance vectors, selective disclosure vectors, and Python conformance suites are pinned in [`protocol-integrity-manifest.json`](protocol-integrity-manifest.json) (20 additive SHA-256 pins, strictly disjoint from the 90 legacy pins) and listed in [`machine-readable-coverage.json`](machine-readable-coverage.json).
3. All new JSON files satisfy Circula's `strict_json` wire profile (valid UTF-8, no duplicate keys, no fractional/float numbers, max nesting depth ≤ 64, ≤ 1 MiB) and Draft 2020-12 JSON Schema validation.
4. No open owner decision (`D1`–`D13`, `DEC-072`..`079`, `DEC-005`..`026`, or 2026-12-16 open semantics #1–#5) was silently resolved; every pending decision is explicitly marked `owner-decision-pending`.

---

## 2. Additive Artifacts & Pinned SHA-256 Digests

| Kind | Path (relative to `docs/protocols/`) | CPS Volumes | SHA-256 Digest |
| :--- | :--- | :--- | :--- |
| `schema` | `state-machines.schema.json` | CPS-003, CPS-011, CPS-012, CPS-013, CPS-015 | `60c3666f3b44a8176272135ed03c2fd8082778749a8cd2ee3123c65f2d90b327` |
| `model` | `state-machines.json` | CPS-003, CPS-011, CPS-012, CPS-013, CPS-015 | `12f016739ffb3f8f7d94c998784b8038247e42abe9dbeaab09dc76b8f74047f8` |
| `schema` | `canonical-serialization.schema.json` | CPS-002, CPS-013, CPS-017 | `09e4b68b6acf25e5ecaa77d887a95219de5fef34fcc0133415e64d6405f92275` |
| `model` | `canonical-serialization.json` | CPS-002, CPS-013, CPS-017 | `7497a5bb183dcfb2e95b20a906c9a8c3b7b1eb0a380b2c9810aa72fab03eb049` |
| `schema` | `checkpoint-v1.schema.json` | CPS-013 | `94208bc080b8f828c2b58d49605f02b1b043a5787bc3aa00f83a8b0da98a25e5` |
| `vectors` | `checkpoint-v1-vectors.json` | CPS-013 | `a63e1a3d6ebd809b25b69723c562439a0270f9fba742ff91ecedab8cd048df5a` |
| `schema` | `verification-evidence.schema.json` | CPS-013, CPS-017 | `92cf4bc4fc9458c36a033231be3842ae11159ebc7d4e0624b8c9f833a99c6c73` |
| `schema` | `verification-result.schema.json` | CPS-013, CPS-017 | `0ab102901d0606683e7fa0a3f9e8c3bddf136ea0ea4073dfee2912505ca9ae08` |
| `schema` | `protocol-models.schema.json` | CPS-011, CPS-012, CPS-014, CPS-015 | `2997946ea563e9415fc74658643cd2e1a721531d528402016fe8afb20cde19fc` |
| `model` | `CPS-011-dual-control-model.json` | CPS-011 | `d2da5405cb56ce2a1f2b05058239e1e9f7fb4738617335d80581d42a5a9a44b3` |
| `model` | `CPS-012-dispute-model.json` | CPS-012 | `4fcb87d71d10e65af01d70a20e0c722226d465002549ecc2af29548d5ae0ac39` |
| `model` | `CPS-014-export-model.json` | CPS-014 | `2aae1544f4e98be095dc34e4e4b15c521e1f8e8004099fd22939ea5ca74f4d47` |
| `model` | `CPS-015-network-access-model.json` | CPS-015 | `77d24f91f566e2b6ec0251ac6a066b2c523508b9bb90248082905cd3dd3889bc` |
| `schema` | `mutual-credit-extended-vectors.schema.json` | CPS-002, CPS-003 | `ebf492a38280083da2ec6da0ba5972deb6cdfeb1d54a8ea2cd3d0960121e0c63` |
| `vectors` | `mutual-credit-extended-vectors.json` | CPS-002, CPS-003 | `67141d1e4a350a444c360199a067be711d18ab1fb54f2b6e27d9cc9c3bd77188` |
| `schema` | `protocol-integrity-manifest.schema.json` | CPS-019 | `c79843152ad6ad46088b04693b3433a54bb9242e1170da5c892477cb88fae3c2` |
| `conformance` | `conformance/test_protocol_integrity.py` | CPS-019 | `4d51f1d33169668915fa0db6bfba1b640b7d5304e3698c65a6e273417bbe1bb1` |
| `schema` | `disclosure-bundle.schema.json` | CPS-014 | `660dcce2a2f51951d12e79d419192c7dc20c9ebf3512ed118e96e6d93d6c61a3` |
| `vectors` | `disclosure-vectors.json` | CPS-014 | `017796cbe85e8faaa4a4f820354d6b97ba81e373f1d71ee5405c7f7105d3c061` |
| `conformance` | `conformance/test_disclosure.py` | CPS-014 | `33e216c574e7f8dcd7c3cf29a1b03cff489b4c15621e3ba4f6a8d98655541107` |
| `manifest` | `protocol-integrity-manifest.json` *(root manifest)* | CPS-019 | `0807bfa7bf472da6806ec3d01284e976020233abcbd432e98d39299bda4bc2da` |

---

## 3. Concrete Adoption Steps for the Rust SDK Owner

When the Rust SDK owner is ready to adopt these artifacts into `sdk/rust` and promote them into `interface-contract.json` (in a coordinated PR):

### A. `circula-crypto` — Checkpoint v1 Vectors (`checkpoint-v1-vectors.json`)
- Wire `docs/protocols/checkpoint-v1-vectors.json` into `circula-conformance` against `circula_crypto::checkpoint`:
  - `preimage_vectors` (3 vectors): verify `canonical_checkpoint_bytes(&payload)` matches `canonical_preimage_hex` verbatim (genesis, active network, platform scope).
  - `public_key_vectors` (4 vectors): verify `CheckpointPublicKey::from_bytes` accepts canonical `y=3` and rejects identity point (`0x01 || 0x00*31`), order-8 torsion point, and non-canonical `y + (2^255 - 19)`.
  - `single_signer_vectors` (6 vectors): verify `verify_checkpoint` accepts the 3 valid checkpoints and rejects bit-flip (`InvalidSignature`), malleable `S + L` (`InvalidSignature`), and untrusted `rogue-witness` (`UnknownSigner`).
  - `quorum_vectors` (5 vectors): verify `verify_quorum_checkpoint` handles 2-of-3 quorum, `DuplicateSigner`, `InsufficientQuorum`, `UnknownSigner`, and forged 3rd attestation (`InvalidSignature`).
  - `progression_vectors` (10 vectors): verify `verify_checkpoint_progression` enforces monotonic `audit_seq` / `ledger_seq` / `backup_seq`, `AuditHashEquivocation`, `NetworkIdMismatch`, `NegativeSequence`, and `InvalidAuditHashState`.
- **Go reference parity:** All 28 vectors are executed directly against production `internal/statecommit` in `internal/protocolcheck/consolidation_conformance_test.go` (`TestCheckpointV1All28VectorsAgainstStatecommit`).
- **Owner decision dependency:** See **D3** below before making `circula.checkpoint.v1` mandatory in the Go server or tightening `audit_hash` 64-hex / platform `ledger_seq==0` payload validation.

### B. `circula-ledger` / `circula-conformance` — Extended Mutual-Credit Vectors (`mutual-credit-extended-vectors.json`)
- Wire all 4 vector groups into `circula-conformance`:
  1. `proposal_gates` (9 cases): verify exact Go `ProposeTransaction` §5.3 gate precedence:
     - **CRITICAL FINDING (`DISC-13`):** In live Go (`internal/service/transactions.go:55` vs `:124`), `requireTerms` (`terms-acceptance-required`) runs **before** `DefaultFlagBlocksPayer` (`forbidden`), followed by `MaxOpenProposalsPerMember` (`200`), `MaxOpenRequestsPerPair` (`5`), and `coversProposal`. Align PR #205's `propose_transfer_guarded` to check published terms before `DefaultFlagBlocksPayer` (tested by `gate-terms-precedes-default-flag`).
  2. `decline_cancel_replay` (6 scenarios): `tx.decline` & `tx.cancel` idempotent replay, payload conflict (`idempotency-key-reused`), 7-day TTL expiry (`604800000` ms), SA-01 non-party `not-found`, wrong-party verb `forbidden`, admin cancel requiring non-empty reason, and suspended-party exit (`DOM-039`).
  3. `reversal_guards` (6 scenarios): `proposed`/`disputed` rejection (`DEC-052`), party-admin `forbidden` (`DOM-037`), cumulative partial cap + reversal-of-reversal rejection (`DEC-040`), break-glass admin `forbidden` (`A3-F02`), and LED-5 `insufficient-available-credit`.
  4. `snapshot_witness_tampering` (11 cases): `CPS-002` §9.1(5) `posting_credit_checks` witness tamper cases covering missing witness, `balance_before` mismatch, `effective_limit` mismatch, expired override boundary (`until == checked_at`), `checked_at` & `is_system` binding mismatch, missing `policy_version`, spurious witness on credit leg, and `limit_override > 2^50` (`MaxPolicyAmount`).

### C. `circula-crypto` / `circula-client` — Service Idempotency Payloads (`canonical-serialization.json`)
- **CRITICAL FINDING (`DISC-15`):** `canonical-serialization.json` documents all 12 Go service idempotency payload structs and exact Go `encoding/json` field orders (verified byte-for-byte in `TestCanonicalSerializationServiceIdempotencyParity`). Note specifically that `tx.decline` routes through `Service.exit` with an anonymous `struct { TxRef; Reason string }`, so its hashed JSON is `{"TxID":"...","Reason":""}` — **not** `{"TxID":"..."}` like `tx.accept`.
- Update `tx.decline` fingerprint computation in any Rust client/verifier helper to include `"Reason":""`.

### D. `circula-domain` / `circula-types` — State Machines & Unified Verification Envelopes
- Cross-check Rust enums and transition tables against `state-machines.json` (6 formal lifecycles + `dispute_re_review` submachine). Note exact Go persisted strings:
  - `dispute_lifecycle` persists `"resolved"` (spec prose alias `"decided"`).
  - `break_glass_lifecycle` reports `"open"`, `"closed"`, `"expired"` (spec prose alias `"active"` -> `"open"`).
  - `member_lifecycle` persists 4 statuses (`pending`, `active`, `suspended`, `departed`) with `AccountStateFor` mapping `active -> active`, `suspended -> frozen`, `pending|departed -> closed`, and distinguishes `denied` / `erased` via audit/erasure records.
- Adopt the unified `verification-evidence.schema.json` (`circula.verification.evidence.v1`, matching `internal/verifyevidence.EvidenceBundle` verbatim) and `verification-result.schema.json` (`circula.verification.result.v1`, matching `internal/verifyevidence.VerificationResult` verbatim):
  - `guarantee_level` enum: `failed`, `self_consistent_only`, `hmac_anchored`, `externally_checkpointed`, `quorum_attested`.
  - 30-code `FailureCode` enum (`E_*` taxonomy covering ledger, credit witness, audit chain, audit anchor, checkpoint signature, rollback, equivocation, mirror divergence, admin dual-control/break-glass/dispute/policy, selective Merkle proof, disclosure bundle `E_DISCLOSURE_INVALID`, and state commitment `E_STATE_COMMITMENT_INVALID`).
  - Required non-empty `checks_executed` and `trust_assumptions`, explicit `residual_risks`, `failure_summary`, `failures`, and optional `account_digest`, `stats`, and `historical_limit_coverage`.
  - Live Go JSON outputs from `internal/verifyevidence` are continuously validated against these Draft 2020-12 schemas in `internal/protocolcheck/consolidation_conformance_test.go` (`TestLiveSerializedOutputsValidateAgainstDraft202012Schemas`).

### E. Selective Disclosure & Blinded External Witnesses (`disclosure-bundle.schema.json`, `disclosure-vectors.json`)
- Adopt `circula.disclosure.v1` and `circula.witness.anchor.v1` from Swarm D (`internal/disclosure`, `docs/protocols/PRIVACY-TRUST-ARCHITECTURE.md`):
  - Domain tags: `circula.field.commit.v1\n`, `circula.disclosure.leaf.v1\n`, `circula.pseudonym.v1\n`, `circula.disclosure.v1\n`, `circula.witness.scope.v1\n`, `circula.witness.anchor.v1\n`.
  - Salted field commitments (mandatory 32-byte non-zero salt), RFC 6962 SHA-256 Merkle field trees, strict global forbidden-field denylist + purpose-specific allowlists, audience-scoped HMAC-SHA256 pairwise pseudonyms, and blinded witness scope IDs.
  - Execute `docs/protocols/disclosure-vectors.json` (valid bundles, negative controls, authorization matrix, and 2-of-3 blinded witness quorum vectors) and verify parity with `docs/protocols/conformance/test_disclosure.py` and `internal/disclosure/vectors_test.go`.

### F. Go Reference Package Cross-References (Swarms A, B, D — Consolidated DRY Architecture)
- **`internal/statecommit` (Swarm A — single cryptographic & Merkle source of truth):**
  - Strict RFC 8032 Ed25519 key/signature validation (`ParseEd25519PublicKey`, `ParseEd25519PublicKeyHex`, `VerifyStrict`, `Ed25519CheckpointSigner`, `Ed25519CheckpointVerifier`, `Ed25519QuorumVerifier`).
  - Canonical binary length-prefixed framing (`AppendBytes`, `AppendString`, `AppendInt64`, `AppendUint64`, `AppendBool`, `CanonicalCheckpointBytes`, `CanonicalStateCheckpointBytes`, `ConstantTimeEqualStrings`, `IsLowerHex64`, `DecodeStrictLowerHex`, `IsAllZeroBytes`).
  - RFC 6962 SHA-256 Merkle tree hashing, inclusion proofs, and append-only consistency proofs (`HashMerkleLeaf`, `HashMerkleNode`, `MerkleRoot`, `ComputeInclusionProof`, `VerifyInclusionProof`, `ComputeConsistencyProof`, `VerifyConsistencyProof`).
  - Full canonical `StateCommitment`, `LedgerTransition`, and `SignedStateCheckpoint` / `QuorumStateCheckpoint` verification.
- **`internal/verifyevidence` & `cmd/circula-verify-proto` (Swarm B — offline verification engine & CLI):**
  - Delegates `CanonicalCheckpointBytes`, RFC 6962 Merkle proofs, and strict Ed25519 single/quorum checkpoint verification directly to `internal/statecommit` (`NewSingleKeyCheckpointVerifier`, `NewQuorumCheckpointVerifier`, `NewStatecommitInclusionVerifier`).
  - Delegates `circula.disclosure.v1` verification directly to `internal/disclosure.VerifyBundle` (`VerifyDisclosureBundle`).
  - Standalone zero-database CLI `cmd/circula-verify-proto` supports `snapshot`, `anchor`, `histories` (with optional `-checkpoint-keys`), `mirror`, `admin-transitions`, `selective` (with optional `-checkpoint-keys`), `state-checkpoint`, and `disclosure`, all emitting schema-valid `circula.verification.result.v1` JSON.
- **`internal/disclosure` (Swarm D — selective disclosure & blinded witnesses):**
  - Delegates all strict Ed25519 public-key/signature verification, canonical length-prefixed framing, hex decoding, constant-time equality, and RFC 6962 Merkle tree/proof math directly to `internal/statecommit` (zero duplicated crypto or Merkle code).

### G. Promoting Pins into `docs/protocols/interface-contract.json` & `conformance_suite.rs`
When ready to promote the additive manifest into the primary contract:
1. Add modules (or extend existing modules) in `docs/protocols/interface-contract.json` for the 20 artifacts in Section 2, and update `docs/protocols/conformance-profile.json` with `internal/protocolcheck/extended_conformance_test.go`, `internal/protocolcheck/consolidation_conformance_test.go`, `docs/protocols/conformance/test_protocol_integrity.py`, `docs/protocols/conformance/test_disclosure.py`, and Rust test entries.
2. Update the hardcoded pin count assertion in `sdk/rust/crates/circula-conformance/tests/conformance_suite.rs` (`assert_eq!(pins, 90)` -> `90 + N` newly promoted pins) and add suite runners for `checkpoint-v1-vectors.json`, `mutual-credit-extended-vectors.json`, and `disclosure-vectors.json`.
3. Verify `PATH="/home/antigravity/.cache/circula-conformance-venv/bin:$PATH" bash scripts/run-protocol-conformance.sh --with-rust` passes end-to-end across Python, Node, Go, Rust, and WebAssembly.

---

## 4. Alignment with Open Owner Decisions (`D1`–`D13`)

Every pending owner decision from PR #207 (`sdk/coordination/OWNER-DECISIONS.md`) remains **open** (`owner-decision-pending`) in our machine-readable specs, [`PROTOCOL-OWNERSHIP.json`](PROTOCOL-OWNERSHIP.json), and [`DISCREPANCY-REGISTER.md`](DISCREPANCY-REGISTER.md):

| Decision | Impact on New Artifacts / SDK Handoff |
| :--- | :--- |
| **D1** (`\b`/`\f` & Go 1.27 `jsonv2`) | Documented in `canonical-serialization.json` (`audit_anchor_v2`, `backup_manifest_hmac_v2`) and `DISC-01`/`DISC-02`. Do not silently alter Go or Rust JSON escaping until owner decides. |
| **D2** (Audit-anchor missing MAC fail-closed) | Documented in `canonical-serialization.json` (`audit_anchor_v2`) and `DISC-03`. `internal/verifyevidence.VerifyAuditAnchorV2` fails closed with `E_ANCHOR_MAC_INVALID` when a key is supplied and `mac` is missing, and surfaces explicit `WarnUnkeyedAnchor` warnings when unkeyed. |
| **D3** (`circula.checkpoint.v1` normative scope & §6.2 vs §6.4) | `checkpoint-v1.schema.json`, `checkpoint-v1-vectors.json`, `internal/statecommit`, and `internal/verifyevidence` match `circula-crypto::checkpoint` binary framing verbatim and explicitly tag `D3` as `owner-decision-pending`. |
| **D4** (`circula-crypto::key_rotation`) | Tracked as `owner-decision-pending` in `DISCREPANCY-REGISTER.md` (`DISC-04`); no unapproved key-rotation wire format added. |
| **D5** (`circula.idem.v1\x00` in `circula-crypto::replay`) | Listed in `canonical-serialization.json` `domain_separation_tags` with `status: "owner-decision-pending"` and `open_decision_id: "D5"` (`DISC-05`). |
| **D6** (`AuditHash` raw `0x1F` & genesis leading `0x1F`) | Documented in `canonical-serialization.json` (`audit_hash_v1`) with `open_decision_ids: ["D6", "DEC-015"]` (`DISC-07`). |
| **D7**–**D9** (Rust client error mapping, `422` code, client/WASM wire helpers) | Tracked in `DISCREPANCY-REGISTER.md` (`DISC-08`, `DISC-09`, `DISC-10`); `DISC-06` also notes Go has 20 `domain.Code` values vs 19 in `INTERFACE-CONTRACT.md`. |
| **D10**–**D11** (`circula-ledger` trade direction `receive` vs `request` & Rust API shape) | `mutual-credit-extended-vectors.json` uses Go's wire enum `"pay"` / `"request"` (`DISC-11`, `DISC-12`). |
| **D12** (Snapshot verifier witness/policy divergence) | `mutual-credit-extended-vectors.json` (`snapshot_witness_tampering`, 11 cases) provides exact Go `integrity.CheckLedger` oracle cases to resolve PR #203 snapshot verifier drift once `D12` is decided (`DISC-14`). |
| **D13** (`sdk/rust` workspace & CI wiring) | Preserved 100% untouched; `--with-rust` CI runner passes without modifying `sdk/rust`. |
