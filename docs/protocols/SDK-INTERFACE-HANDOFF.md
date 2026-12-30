# SDK Interface Handoff — Protocol Integrity Consolidation (Rounds 1 & 2, Swarms A–D)

- **Synced Main Baseline:** `2eca58ed9909488b7e67b04e70c5207dba95ca86` (`origin/main`, including PRs #190, #196, #207, #220, #222, #223, #235)
- **Status:** `recovered-not-approved` (additive protocol formalization & Go verification stack; **zero** edits to `sdk/**`, `cmd/circula/**`, `internal/econ/**`, `internal/web/**`, `internal/api/**`, `internal/netimport/**`, `internal/integrity/check.go`, `internal/integrity/credit_limits.go`, `site/**`, `go.mod`, `go.sum`, `docs/protocols/interface-contract.json`, or any of the 90 files pinned in `interface-contract.json`)
- **Additive Pin Manifest:** [`protocol-integrity-manifest.json`](protocol-integrity-manifest.json) (schema: [`protocol-integrity-manifest.schema.json`](protocol-integrity-manifest.schema.json)) — **35 additive SHA-256 pins** (20 Round 1 + 15 Round 2)
- **Ownership & Coordination Manifest:** [`PROTOCOL-OWNERSHIP.json`](PROTOCOL-OWNERSHIP.json)
- **Discrepancy Register:** [`DISCREPANCY-REGISTER.md`](DISCREPANCY-REGISTER.md)
- **Privacy & Trust Architecture:** [`PRIVACY-TRUST-ARCHITECTURE.md`](PRIVACY-TRUST-ARCHITECTURE.md)

## 1. Compatibility Guarantee

To preserve the existing Rust SDK conformance suite invariant (`sdk/rust/crates/circula-conformance/tests/conformance_suite.rs` asserts `pins == 90` and exact vector counts on existing fixtures), every new artifact in this handoff is **strictly additive**:

1. `docs/protocols/interface-contract.json` and all 90 of its pinned files are **byte-identical** to `main@2eca58ed9909488b7e67b04e70c5207dba95ca86`.
2. New schemas, state machines, rule models, flow graphs, conformance vectors, selective disclosure & blinded witness-gossip vectors, and independent Python conformance suites are pinned in [`protocol-integrity-manifest.json`](protocol-integrity-manifest.json) (**35 additive SHA-256 pins**, strictly disjoint from the 90 legacy pins) and listed in [`machine-readable-coverage.json`](machine-readable-coverage.json).
3. All new JSON files satisfy Circula's `strict_json` wire profile (valid UTF-8, no duplicate keys, no fractional/float numbers, max nesting depth ≤ 64, ≤ 1 MiB) and Draft 2020-12 JSON Schema validation.
4. No open owner decision (`D1`–`D13`, `DEC-072`..`079`, `DEC-005`..`026`, or 2026-12-16 open semantics #1–#5) was silently resolved; every pending decision is explicitly marked `owner-decision-pending`.

---

## 2. Additive Artifacts & Pinned SHA-256 Digests (Round 1 + Round 2: 35 Pins)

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
| `schema` | `protocol-models.schema.json` | CPS-011, CPS-012, CPS-014, CPS-015, CPS-016, CPS-017 | `0b4308450fbad43d763e7f640d3230e9313bdaf7c1d788d0fe1f9a357d529d6f` |
| `model` | `CPS-011-dual-control-model.json` | CPS-011 | `d2da5405cb56ce2a1f2b05058239e1e9f7fb4738617335d80581d42a5a9a44b3` |
| `model` | `CPS-012-dispute-model.json` | CPS-012 | `4fcb87d71d10e65af01d70a20e0c722226d465002549ecc2af29548d5ae0ac39` |
| `model` | `CPS-014-export-model.json` | CPS-014 | `2aae1544f4e98be095dc34e4e4b15c521e1f8e8004099fd22939ea5ca74f4d47` |
| `model` | `CPS-015-network-scope-model.json` | CPS-015 | `77d24f91f566e2b6ec0251ac6a066b2c523508b9bb90248082905cd3dd3889bc` |
| `schema` | `mutual-credit-extended-vectors.schema.json` | CPS-002, CPS-003 | `ebf492a38280083da2ec6da0ba5972deb6cdfeb1d54a8ea2cd3d0960121e0c63` |
| `vectors` | `mutual-credit-extended-vectors.json` | CPS-002, CPS-003 | `67141d1e4a350a444c360199a067be711d18ab1fb54f2b6e27d9cc9c3bd77188` |
| `schema` | `protocol-integrity-manifest.schema.json` | CPS-019 | `48b2a1a9d3e215f987e95d11262ea51049d8a9ba61908c3baa7a79d8ef12c5da` |
| `conformance` | `conformance/test_protocol_integrity.py` | CPS-019 | `ac4ee89c2c5a00247ba4bae3c14c7f9c6b2e091b26f92ebfbb9a8e11a4d469b9` |
| `schema` | `disclosure-bundle.schema.json` | CPS-014 | `660dcce2a2f51951d12e79d419192c7dc20c9ebf3512ed118e96e6d93d6c61a3` |
| `vectors` | `disclosure-vectors.json` | CPS-014 | `548040816ba55f23fb07c1aaff5823e594c982673305eafff0d072c69962f203` |
| `conformance` | `conformance/test_disclosure.py` | CPS-014 | `f942d66b3340969bf3de15a44a03c3fc2bcfadd4a6e576c684e4114f53321e90` |
| `schema` | `state-commitment-v1.schema.json` | CPS-013 | `8fae4c3b8e65827984943335cea462145b2a984ec4ab877497f3d4b8611de5fc` |
| `vectors` | `state-commitment-v1-vectors.json` | CPS-013 | `c641107b748e6da658bfaa4dd35b3cd5de3c84da1dad560dd558bed0e5e5be6f` |
| `schema` | `checkpoint-bundle-v1.schema.json` | CPS-013 | `f592981f16aef6e75e420f6f44db08c1556266e260ab9da5750eea17a4df096c` |
| `vectors` | `checkpoint-bundle-v1-vectors.json` | CPS-013 | `b756350548dd0b41c88c41a0e6c50b06ac30e52112dc161045fb74d077ade0cc` |
| `schema` | `admin-transitions-v1.schema.json` | CPS-013 | `5f797b5e87830ac73ac40d297e3b2c5ab01312bba7cd1eb76d893f234095dc65` |
| `vectors` | `admin-transitions-v1-vectors.json` | CPS-013 | `67de7fd20764265c3d8e168083bec8674634a2cc2fdb13ffe08eefb31c7a5a9f` |
| `schema` | `witness-gossip-v1.schema.json` | CPS-014 | `9b422cbbf2ea4b66c09187cb7d5cd6012c34619b997cb84cdbe8d69855862ca2` |
| `vectors` | `witness-gossip-v1-vectors.json` | CPS-014 | `4c764e754cedd90f2c92edb6e78857474f09fb7287cea82a4fa8d4161204d9bf` |
| `model` | `CPS-016-atomicity-model.json` | CPS-016 | `0bfb15a315330817577347c4e04922ad2f2a99be183c9ddd58beabdab6f26fd8` |
| `model` | `CPS-017-interoperability-model.json` | CPS-017 | `63dc6d821f27dc7004a5e53d1a97a1fcfe8a05916d50014accc203f98b8ab7d5` |
| `schema` | `verification-flows.schema.json` | CPS-019 | `c5c374449e2ca9ab9650e4458819d1697878cb4448ab29c8f85aa47fb4bfdf66` |
| `flow` | `verification-flows.json` | CPS-019 | `72c95761516f2827b1bf2fd45825b8cac9c1e130cda883c3234ef7b930fd1f1c` |
| `conformance` | `conformance/independent_verifier.py` | CPS-013, CPS-019 | `38accb650f5920eda0d966176bebd5cfe39d0915ea0c97125cbe3e079f964a1b` |
| `conformance` | `conformance/test_independent_verifier.py` | CPS-013, CPS-016, CPS-017, CPS-019 | `47d90672d4ab3a4747ccbf84c413c8a4a1b55a6612c684150ebe663e0534917e` |
| `conformance` | `conformance/test_witness_gossip.py` | CPS-014 | `2c902dc8a40de1f84e27fac934d3d3662fbdecdcd8cacfc1541c9a4a5bbb4b56` |
| `manifest` | `protocol-integrity-manifest.json` *(root manifest)* | CPS-019 | `6793aac2f5646e414877a855deaad8943494969eb42573ad7707a0d05d273995` |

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
- **Go reference parity:** All 28 vectors are executed directly against production `internal/statecommit` in `internal/protocolcheck/consolidation_conformance_test.go` (`TestCheckpointV1All28VectorsAgainstStatecommit`), and PR #220 SA-13 `AuditVerifyOptions` + cross-artifact checkpoint/anchor parity is verified in `internal/protocolcheck/pr220_crypto_parity_test.go`.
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
  - Live Go JSON outputs from `internal/verifyevidence` (including Round 2 `VerifyExportPackage`, `VerifySQLiteSnapshot`, `AnalyzeCheckpointForks`, and `DetectChainFork`) are continuously validated against these Draft 2020-12 schemas in `internal/protocolcheck/consolidation_conformance_test.go`.

### E. Selective Disclosure & Blinded External Witnesses (`disclosure-bundle.schema.json`, `disclosure-vectors.json`)
- Adopt `circula.disclosure.v1` and `circula.witness.anchor.v1` from Swarm D (`internal/disclosure`, `docs/protocols/PRIVACY-TRUST-ARCHITECTURE.md`):
  - Domain tags: `circula.field.commit.v1\n`, `circula.disclosure.leaf.v1\n`, `circula.pseudonym.v1\n`, `circula.disclosure.v1\n`, `circula.witness.scope.v1\n`, `circula.witness.anchor.v1\n`.
  - Salted field commitments (mandatory 32-byte non-zero salt), RFC 6962 SHA-256 Merkle field trees, strict global forbidden-field denylist + purpose-specific allowlists, audience-scoped HMAC-SHA256 pairwise pseudonyms, and blinded witness scope IDs.
  - Execute `docs/protocols/disclosure-vectors.json` (valid bundles, negative controls, authorization matrix, and 2-of-3 blinded witness quorum vectors) and verify parity with `docs/protocols/conformance/test_disclosure.py` and `internal/disclosure/vectors_test.go`.

### F. Round 2 Adoption Checklist (`state-commitment-v1`, `checkpoint-bundle-v1`, `admin-transitions-v1`, `witness-gossip-v1`, `independent_verifier.py`, `CPS-016/017`)
When adopting Round 2 protocol artifacts in `sdk/rust`:
1. **`state-commitment-v1.schema.json` + `state-commitment-v1-vectors.json` (34 vectors):**
   - Implement canonical `StateCommitment` (`circula.state.commitment.v1\n`), RFC 6962 SHA-256 Merkle roots (`circula.merkle.empty.v1\n`, `circula.merkle.account.v1\n`, `circula.merkle.entry.v1\n`, `circula.merkle.audit.v1\n`), `InclusionProof` / `ConsistencyProof` (with 64-char lowercase hex JSON serialization), and authenticated `LedgerTransition` chains (`circula.ledger.transition.v1\n`).
   - Verify 100% parity against all 34 vectors (matching Go `internal/statecommit` and Python `independent_verifier.py`).
2. **`checkpoint-bundle-v1.schema.json` + `checkpoint-bundle-v1-vectors.json` (30 vectors, CPS-013 §6.5):**
   - Implement multi-scope aggregated witness bundles under raw domain tag `"circula.checkpoint.bundle.v1\n"`, strictly disjoint from `"circula.checkpoint.v1\n"` and `"circula.state.checkpoint.v1\n"`.
   - Enforce 1-based genesis (`checkpoint_seq >= 1`, `(checkpoint_seq == 1) == (prev_bundle_hash == "")`), 16-char lowercase hex `db_id` (empty allowed ONLY on all-empty genesis), ascending unique UTF-8 `scopes[]`, platform `ledger_seq == 0`, required `"state_commitment_hash"` JSON key, auth-first Ed25519 single-signer & M-of-N quorum checks, hash-chain continuity (`ComputeBundleHash`), tenant non-deletion (`ErrBundleScopeDeleted`), and `state_commitment_hash` non-equivocation / anti-stripping.
   - Verify 100% byte-for-byte parity across all 30 vectors (verified in both Go `TestRound2CheckpointBundleVectorsCryptoAndFraming` and Python `test_independent_verifier.py`).
3. **`admin-transitions-v1.schema.json` + `admin-transitions-v1-vectors.json` (28 vectors):**
   - Wire governance audit verification covering all 4 domains: dual-control thresholds & 24h rolling caps/tenure, break-glass 2-operator / 4h TTL / forbidden value-moving & erasure actions, dispute reviewer independence / 72h recovery cooldown / resetter conflict, and monotonic policy versioning / immutable decimals.
   - Validate every emitted result against `verification-result.schema.json`.
4. **`witness-gossip-v1.schema.json` + `witness-gossip-v1-vectors.json` + `test_witness_gossip.py`:**
   - Adopt peer-signed blinded witness gossip (`circula.witness.gossip.v1\n`) and portable, third-party-verifiable `EquivocationProof` (`circula.witness.equivocation.v1`) covering `audit_hash_equivocation`, `state_root_equivocation`, and `rollback_regression` with fail-closed false-accusation rejection.
5. **`CPS-016-atomicity-model.json`, `CPS-017-interoperability-model.json`, & `verification-flows.json`:**
   - Validate both rule models directly against `protocol-models.schema.json` (now supporting `CPS-011`, `CPS-012`, `CPS-014`, `CPS-015`, `CPS-016`, `CPS-017`) while preserving `D4` and `D5` as `owner-decision-pending`.
   - Use `verification-flows.json` (`verification-flows.schema.json`) as the machine-readable state-flow specification for the 5 end-to-end verification workflows.
6. **`conformance/independent_verifier.py` + `conformance/test_independent_verifier.py`:**
   - Use this zero-Go, pure-Python strict Ed25519 reference verifier as an independent cross-language oracle when implementing any of the above protocols in Rust/WASM.

### G. Go Reference Package Cross-References (Swarms A, B, D — Consolidated DRY Architecture)
- **`internal/statecommit` (Swarm A — single cryptographic & Merkle source of truth):**
  - Strict RFC 8032 Ed25519 key/signature validation (`ParseEd25519PublicKey`, `ParseEd25519PublicKeyHex`, `VerifyStrict`, `Ed25519CheckpointSigner`, `Ed25519CheckpointVerifier`, `Ed25519QuorumVerifier`).
  - Canonical binary length-prefixed framing (`AppendBytes`, `AppendString`, `AppendInt64`, `AppendUint64`, `AppendBool`, `CanonicalCheckpointBytes`, `CanonicalStateCheckpointBytes`, `CanonicalBundleBytes`, `ComputeBundleHash`, `ConstantTimeEqualStrings`, `IsLowerHex16`, `IsLowerHex64`, `DecodeStrictLowerHex`, `IsAllZeroBytes`).
  - RFC 6962 SHA-256 Merkle tree hashing, inclusion proofs, and append-only consistency proofs (`HashMerkleLeaf`, `HashMerkleNode`, `MerkleRoot`, `ComputeInclusionProof`, `VerifyInclusionProof`, `ComputeConsistencyProof`, `VerifyConsistencyProof`, with schema-compliant hex JSON `MarshalJSON`/`UnmarshalJSON`).
  - Full canonical `StateCommitment`, `LedgerTransition`, `SignedStateCheckpoint`/`QuorumStateCheckpoint`, CPS-013 §6.5 multi-scope `SignedCheckpointBundle`/`QuorumCheckpointBundle` (`bundle.go`), and PR #220 SA-13 cross-artifact verification (`cross_verify.go`).
- **`internal/verifyevidence` & `cmd/circula-verify-proto` (Swarm B — offline verification engine & CLI):**
  - Delegates `CanonicalCheckpointBytes`, RFC 6962 Merkle proofs, and strict Ed25519 single/quorum checkpoint verification directly to `internal/statecommit` (`NewSingleKeyCheckpointVerifier`, `NewQuorumCheckpointVerifier`, `NewStatecommitInclusionVerifier`).
  - Delegates `circula.disclosure.v1` verification directly to `internal/disclosure.VerifyBundle` (`VerifyDisclosureBundle`).
  - Round 2 offline capabilities: `VerifyExportPackage` (`export_bridge.go`), strictly read-only `LoadSQLiteSnapshot` / `VerifySQLiteSnapshot` (`sqlite_reader.go`, catching `DISC-22` `networks.ledger_seq < MAX(entries.ledger_seq)`), and order-independent `AnalyzeCheckpointForks` / `DetectChainFork` (`fork_detect.go`).
  - Standalone CLI `cmd/circula-verify-proto` supports `snapshot`, `anchor`, `histories`, `mirror`, `admin-transitions`, `selective`, `state-checkpoint`, `disclosure`, `export`, `sqlite`, `forks`, and `chain-fork`, all emitting schema-valid `circula.verification.result.v1` JSON.
- **`internal/disclosure` (Swarm D — selective disclosure, compartmentalization & blinded witness gossip):**
  - Delegates all strict Ed25519 public-key/signature verification, canonical length-prefixed framing, hex decoding, constant-time equality, and RFC 6962 Merkle tree/proof math directly to `internal/statecommit` (zero duplicated crypto or Merkle code).
  - Round 2 capabilities: `BuildSelectiveEntryDisclosure` / `BuildSelectiveBalanceDisclosure` / `BuildPublicConservationBundle` (`ledger_proof.go`), 5-boundary `ValidateBoundaryCrossing` & pre-release `AnalyzeCorrelationRisk` (`compartment.go`), and peer-signed `SignGossipObservation` / `ReconcileWitnessGossip` / `VerifyEquivocationProof` (`gossip.go`).

### H. Promoting Pins into `docs/protocols/interface-contract.json` & `conformance_suite.rs`
When ready to promote the additive manifest into the primary contract:
1. Add modules (or extend existing modules) in `docs/protocols/interface-contract.json` for the 35 artifacts in Section 2, and update `docs/protocols/conformance-profile.json` with `internal/protocolcheck/extended_conformance_test.go`, `internal/protocolcheck/consolidation_conformance_test.go`, `internal/protocolcheck/round2_conformance_test.go`, `internal/protocolcheck/pr220_crypto_parity_test.go`, `docs/protocols/conformance/test_protocol_integrity.py`, `docs/protocols/conformance/test_disclosure.py`, `docs/protocols/conformance/test_independent_verifier.py`, `docs/protocols/conformance/test_witness_gossip.py`, and Rust test entries.
2. Update the hardcoded pin count assertion in `sdk/rust/crates/circula-conformance/tests/conformance_suite.rs` (`assert_eq!(pins, 90)` -> `90 + N` newly promoted pins) and add suite runners for the promoted vector suites.
3. Verify `PATH="/home/antigravity/.cache/circula-conformance-venv/bin:$PATH" bash scripts/run-protocol-conformance.sh --with-rust` passes end-to-end across Python, Node, Go, Rust, and WebAssembly.

---

## 4. Alignment with Open Owner Decisions (`D1`–`D13`)

Every pending owner decision from merged `sdk/coordination/OWNER-DECISIONS.md` (PR #207) remains **open** (`owner-decision-pending`) in our machine-readable specs, [`PROTOCOL-OWNERSHIP.json`](PROTOCOL-OWNERSHIP.json), and [`DISCREPANCY-REGISTER.md`](DISCREPANCY-REGISTER.md):

| Decision | Impact on New Artifacts / SDK Handoff |
| :--- | :--- |
| **D1** (`\b`/`\f` & Go 1.27 `jsonv2`) | Documented in `canonical-serialization.json` (`audit_anchor_v2`, `backup_manifest_hmac_v2`) and `DISC-01`. Do not silently alter Go or Rust JSON escaping until owner decides. |
| **D2** (Audit-anchor missing MAC fail-closed) | Documented in `canonical-serialization.json` (`audit_anchor_v2`) and `DISC-02`. `internal/verifyevidence.VerifyAuditAnchorV2` fails closed with `E_ANCHOR_MAC_INVALID` when a key is supplied and `mac` is missing, and surfaces explicit `WarnUnkeyedAnchor` warnings when unkeyed. |
| **D3** (`circula.checkpoint.v1` / `checkpoint.bundle.v1` normative scope) | `checkpoint-v1.schema.json`, `checkpoint-v1-vectors.json`, `checkpoint-bundle-v1.schema.json`, `checkpoint-bundle-v1-vectors.json`, `internal/statecommit`, `internal/verifyevidence`, and `independent_verifier.py` match byte-for-byte and explicitly tag `D3` as `owner-decision-pending`. |
| **D4** (Capability negotiation encoding) | Preserved as `owner-decision-pending` in `CPS-017-interoperability-model.json` and `DISCREPANCY-REGISTER.md` (`DISC-04`). |
| **D5** (`circula.idem.v1\x00` & 19 vs 20 `domain.Code` count) | Preserved as `owner-decision-pending` in `canonical-serialization.json`, `CPS-017-interoperability-model.json`, and `DISCREPANCY-REGISTER.md` (`DISC-05`, `DISC-06`). |
| **D6** (`AuditHash` raw `0x1F` & genesis leading `0x1F`) | Documented in `canonical-serialization.json` (`audit_hash_v1`) with `open_decision_ids: ["D6", "DEC-015"]` (`DISC-07`); SA-13 `AuditVerifyOptions` parity with PR #220 is implemented in Go `internal/statecommit/cross_verify.go` and Python `independent_verifier.py`. |
| **D7**–**D9** (Rust error API policy, owner approval status, unapproved domains) | Tracked in `DISCREPANCY-REGISTER.md` (`DISC-08`, `DISC-09`, `DISC-10`); all models remain `"status": "recovered-not-approved"` pending `D8`. |
| **D10**–**D11** (Merge authorization & Rust zeroize dependencies) | Tracked in `DISCREPANCY-REGISTER.md` (`DISC-10`) and `PROTOCOL-OWNERSHIP.json` (`merge_authorized: false`). |
| **D12** (Snapshot verifier witness/policy divergence) | `mutual-credit-extended-vectors.json` (`snapshot_witness_tampering`, 11 cases) and `DISC-22` (`networks.ledger_seq` cross-check) document exact Go live vs offline verifier parity (`DISC-11`, `DISC-22`). |
| **D13** (WASM canonical integer strings & `sdk/rust` workspace isolation) | `sdk/rust/**` preserved 100% untouched; `--with-rust` CI runner passes across all newly merged PR #220/#222/#223 Rust SDK suites. |
