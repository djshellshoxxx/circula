# PR #167 preservation after PR #180 merge

December 19, 2026 Pacific. Read-only independent review compared PR head `4a1e58a8a421b297892bc59306d70876bfe79b16` with main `81ffa5719d4e11e0767011a2fa6d9fcdab21e898`, tree `3ebd7ad9f50d1cc3f41613931e4846b46fe3e4e3`. Root independently recalculated all 90 PR-path classifications using the complete, nontruncated main Git tree: **69 identical, five absent, sixteen differing**. File equality and presence are not whole semantic equivalence.

## Five absent historical paths

| Path under docs/protocols | Current disposition |
| --- | --- |
| activity-vector.schema.json | Current activity-model.schema.json supplies the evolved envelope; do not copy the old contract unchanged. |
| conformance/activity_reference.py | Current activity_qualification.py embeds oracle_score. Filename absence is not evaluator loss. |
| audit-hash-vector.schema.json | Current audit-chain-model.schema.json uses numeric safe integers, whereas the historical contract uses decimal strings. |
| audit-hash-vectors.json | Current audit-chain-vectors.json supplies a different corpus; preserve selected historical domain assertions. |
| conformance/audit_reference.py | Current audit_qualification.py embeds functional evaluators. |

## Sixteen differing paths

| Path under docs/protocols | Disposition |
| --- | --- |
| CPS-005-010-economics.md | Historical detailed activity appendix absent; current model/readers represent much behavior; selected fixed assertions remain useful. |
| CPS-011-017-integrity.md | Historical appended subsection absent; current detailed CPS-013 specification is separate. Functional interoperability remains to reconcile. |
| CPS-018-019-conformance.md | Old nonexecution wording is superseded by the dedicated protocol runner and CI. |
| MACHINE-READABLE.md | Historical December 17 execution appendix absent; preserve receipts without importing obsolete pending-status claims. |
| README.md | Expanded current authority, SDK and model index supersedes the historical index. |
| REVIEW-2026-12-14.md | Initial review retained; later historical appendix remains on the source branch. |
| TRACEABILITY.md | Detailed current source/authority/blob inventory supersedes the older small table. |
| activity-vectors.json | Current 24-row request/result corpus replaces old 48-row operation corpus; selected fixed assertions remain unique. |
| conformance/activity_adapter.go | Current scoring request envelope differs; policy error fields/reasons retained. Old operation and informational outputs are superseded. |
| conformance/activity_qualification.py | Embedded oracle, source pins, current schema and 500-request default replace the old separate-reference 3000-case profile. Counts are not additive acceptance. |
| conformance/audit_adapter.go | Current numeric int64 fields and request framing differ from old decimal-string parsing. |
| conformance/audit_qualification.py | Embedded evaluators and current model/source pins replace the separate historical reference; not proof of every old fixed assertion. |
| conformance/controller_math_schema_qualification.py | Current required-volume subset/minimum guard replaces old exact-seven assertion; the old exact count is stale. |
| conformance/math_qualification.py | Same current subset/minimum inventory guard; preserve stronger consistency intent against the current inventory. |
| machine-readable-coverage.json | Current registry contains 17 partial volumes; CPS-008, CPS-009 and CPS-018 pending. Inventory is not full qualification. |
| machine-readable-coverage.schema.json | The additional differing path since the earlier fifteen. Current filename enum preserves money/capacity repairs and adds current models/suites while dropping superseded names. |

## Useful residual assertions

The prior activity map at coordinator f86fa50ab5714ee2cac93035f90539ce8a57876f, reconciliation/2026-12-19-windows-combination/activity-preservation.md remains materially applicable. The current Rust reader explicitly expects 24 rows. Current model/source retains validation of ignored events, listing bonus exclusions, self-trade exclusion, purchase/sale parity, cap counters, unique items after repeat caps and nonmutation. Existing Go/Rust package tests cover broader rules; this inspection is not fresh execution.

Useful missing fixed shared-corpus assertions include minimum/maximum valid policies and omitted boundary cases, simultaneous policy failures and first-error precedence, invalid-policy-before-invalid-event, empty event member, scored-member empty item, explicit case-distinct and simultaneous NFC/NFD counterparties, per-counterparty interleaving with a shared item, and historical aggregate-listing examples. These are fixed-corpus gaps, not demonstrated implementation defects. Current Unicode/listing-before-trade and capped-new-item rows must not be reported lost.

For audit interoperability, root separately read both schemas. Historical sequence/time fields use decimal-string int64 representation; the current shared safe_int definition limits numeric fields to ±9007199254740991. Rust accepting flexible integer representation does not amend that shared schema. The source owner must reconcile the portable input domain before translating historical boundary vectors. This is a functional representation issue, with no cryptographic weakness assessment or attack development.

Keep PR #167 open and its refs intact. Translate selected assertions into current schema, corpus and native readers together under existing source ownership; preserve historical receipts and a stronger current-registry consistency guard if adopted. No edits, runtime tests, jobs, PR mutation or takeover occurred in this review. The 29 inherited historical dispositions retain their uncertainty.
