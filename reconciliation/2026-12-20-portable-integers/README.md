# Portable integer domains: PR167 preservation review

Read-only selected source reconciliation. Main **182e85be48125684be6547b01c29f5e36cbe0f7f**, PR167 head **4a1e58a8a421b297892bc59306d70876bfe79b16**. Protocol implementation and integration stay with their recorded owners. Coordinator must NEVER merge main. This review supplies no runtime/build/schema-validator/endpoint/formal qualification and makes no contract or policy change.

## Resolved distinction

Safe numeric JSON, canonical money strings and native int64 are different boundaries, not mutually exclusive contracts. The four selected money paths are byte-identical in main and PR167: money-model.schema.json, conformance/money_qualification.py, conformance/money_adapter.go and conformance/strict_json_qualification.mjs. They are already preserved and need no separate adoption. [verification.json](verification.json) and [source-manifest.json](source-manifest.json) bind all23 selected files.

| Boundary | Actual domain | Source on main182 |
|---|---|---|
| Portable offline JS/Rust raw reader | Integer numeric tokens within ±9007199254740991; no fractions/exponents. Wider strings remain strings for downstream validation. Numeric−0 normalizes to0. | docs/protocols/conformance/strict_json_qualification.mjs; sdk/rust/crates/circula-conformance/src/strict.rs |
| Money fixture schema | Canonical signed decimal **strings**, at most19digits; pattern alone is not a full int64 range check. | docs/protocols/money-model.schema.json |
| Money Python semantics | Same lexical strings plus −9223372036854775808..9223372036854775807; bounded addition additionally uses ±4611686018427387904. | conformance/money_qualification.py:integer/oracle |
| Trusted Go money adapter | A/B decode as strings, then strconv.ParseInt(...,64); decimals decode as Go int. Not a hardened public transport reader. | conformance/money_adapter.go |
| Rust client wire amounts | Strings exclusively, explicit canonical lexical checks and range parsing. Unsigned amounts0..i64MAX; signed amounts all i64. | sdk/rust/crates/circula-client/src/types.rs |
| WASM flexible evaluator | Numeric i64/convertible u64 or parseable i64 string. No offline safe-number ceiling or explicit canonical round-trip guard in this visitor; eval_json uses serde_json directly. | sdk/rust/crates/circula-wasm/src/eval.rs:134–161,1394 |
| WASM advisory preflight | Money strings must round-trip canonically as nonnegative i64; milliseconds have separate safe-number checks. Never write authorization. | sdk/rust/crates/circula-wasm/src/eval/preflight.rs |

These distinctions matter when citing evidence: Python strict JSON functions do not enforce the JavaScript safe-integer magnitude limit, while activity schemas supply its numeric bound. The strict JS/Rust offline readers cap raw numeric magnitude during parsing. A typed/native fixture result is not proof that a public transport is strict. The WASM flexible visitor's error-description word “canonical” does not establish canonical validation; its string branch only calls parse::<i64>(). This is a source-level documentation/coverage caveat, not a newly demonstrated endpoint defect. No native invalid-input probe was run.

## Boundary examples (source-derived, not executed interoperability tests)

| JSON value at a money minor-unit field | Offline JS/Rust raw reader | Money schema/semantics |
|---|---|---|
| 9007199254740991 | Numeric accepted | Wrong field type: money requires string |
| 9007199254740992 | Numeric refused | A typed i64 evaluator is a separate domain |
| "9007199254740992" | String preserved | Canonical and within i64 |
| "-9223372036854775808" | String preserved | Valid signed i64; unsigned client amount rejects negativity |
| "9223372036854775808" | String preserved | Lexical pattern accepts; semantic range check rejects |
| "-0" | String preserved | Canonical money validators reject |

Human amount parsing is separate again: decimal text may trim the exact allowed whitespace and retain leading zeros, but rejects signs/exponents and scales precision0..4 into nonnegative i64. Therefore leading-zero human input and canonical wire-string rejection are not a contradiction.

## Activity migration and remaining unique work

The absent historical activity-vector.schema.json is not evidence of missing activity implementation. Its numeric int/count definitions equal current activity-model.schema.json safe_int/nonneg_safe_int exactly (stdlib JSON structural comparison). Both have the same ±9007199254740991 numeric and nonnegative count limits. Semantic policy rules also retain maxweights2^31−1/maxcaps2^20, listing<trade and0<numerator<denominator. Current oracle and source-blob binding remain in activity_qualification.py.

The envelope DID change: old validate/score operations, ok/aggregate flags and snake_case error fields versus current input/expected rows, breakdown success and policy field+reason errors. Translate useful old validation-only assertions into the current reader contract; do not copy the old schema or mistake filename absence for absent logic. Prior48-row-to24-row preservation mapping retains its original bounds and was not rerun here. Selected23-file review does not prove all old assertions integrated.

The complete90path metadata comparison remains69identical/16differing/5absent at these exact unchanged heads. This is ancestry/content metadata context, not proof that the16differing or5absent paths are all missing features or safely redundant. PR167 stays open under its source owner. Other unique corpus/history work and all29 inherited historical dispositions retain uncertainty. No blanket closure recommendation.

## Owner action and bounds

1. Remove the four already-identical CPS001 paths from any missing-adoption queue.
2. Keep each transport boundary explicit; do not replace flexible eval, strict client wire and offline fixture schemas interchangeably. Native typed tests do not establish JS Number losslessness.
3. Preserve selected historical activity assertions by translating envelopes and error expectations to current contracts.
4. If canonical validation is intended for flexible WASM inputs, reconcile compatibility/documentation and add owner-scoped native negative coverage; this review does not narrow or approve that contract.

Only Python3.12.16stdlib JSON parsing, byte/hash comparisons and explicit main Git-object reads were executed. No new dependencies needed. No Go/Rust/Node/browser/build/test/CI, secret-environment reads, source edits, product refs/PR changes, activation or deployment. Unchanged QA041/timer/browser profiles remain closed. Preserve /workspace/scratch/7b1543290b2c/circula-integer-review-20261220 and all prior roots. Public source commitments are not durable RAW reparsing promises. No independent publication Merkle claim. Main/global ownership/holds/protection unknown remain as recorded; quiet CI is not worker termination.
