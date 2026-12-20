# CPS-016 migration trace: independent source and hosted review

December 20, 2026 Pacific. The owner merged #182 at `2026-12-20T07:51:10Z` (December 19 Pacific). Current main `182e85be48125684be6547b01c29f5e36cbe0f7f` has parents `ce13853e3078992caeec174ef9e2971420cd04ea` and source head `0ec44c7365a2c27051945576b8f5b82a53824a31`. API and native Git confirm tree `dc525200f33d96635df04c034629f54b390eea02`, matching the source head and tested synthetic merge `d48fd7703b0611f7c2a0fb843826ace55f1d8853` (parents main58 and #182 head). This was an external owner merge; no product mutation occurred in this scope. Remove #182 from the implementation/merge queue. The coordinator must never merge into main.

## Represented compatibility case

Root and independent reviewer read the complete new Go/SQLite test, schema/vector, Python check, Rust kernel integration test, WASM consumer and runner. Ten selected files are pinned in [source manifest](source-manifest.json), with native Git blob/SHA-256/byte counts and full-file API blob readbacks. The fixed trace is internally consistent; no actionable mismatch was found within that represented case.

| Stage | Ledger sequence | Payer / payee | Reserved | Entries | Legacy-unverified / witnessed debits |
|---|---:|---|---:|---:|---|
| Migrated | 1 | -60 / +60 | 40 | 2 | 1 / 0 |
| Forward settled | 2 | -100 / +100 | 0 | 4 | 1 / 1 |

The synthetic schema-23 seed has default credit limit120, legacy amount60, forward amount40, fixed times1000/2000/3000 ms and seven-day retry lifetime. It is not a production database export. Historical posting evidence is deliberately left unverified rather than reconstructed.

| Consumer | What the source checks | Boundary |
|---|---|---|
| Python | Shape/schema, three rejection controls, chronology, retry within lifetime, combined amount within limit and exact projections | Shape schema does not itself express all semantic constraints |
| Go / SQLite | Upgrade schema23 to current; eight historical table snapshots unchanged; original receipt retained; current write-scope refusal and changed-command key reuse refusal; no mutation/publication on replay/collision; one new forward publication; exact projections and partial historical evidence; close/reopen retry unchanged; future schema refused | One synthesized historical fixture; actual service/store boundaries, but not full historical datasets, crash schedules or platforms |
| Rust | Both transfers from genesis, balances/reservation/sequence/status/entries, ledger verification, replay and collision guards with unchanged kernel | In-memory kernel; total credit-check count equals legacy+new counts, without modelling SQLite's historical unverified/witnessed split or durable reopen |
| WASM | Bounded balance arithmetic, posting capacity, proposed-to-completed transition and refusal of a second bare accept | Supplied facts only; no migration/persistence/publication/entry-count or reservation-release assertion. Posting capacity does not independently check reservations. Bare transition refusal is not durable idempotency replay |

Go fixture structs and Rust fixture deserialization do not validate protocol/version envelope fields or reject every unknown field themselves; the combined runner precedes them with Python qualification of the pinned fixture. The schema allows19-digit magnitudes beyond signed-int64 and unbounded integer times/counts; Python uses unrestricted integers, while Go/Rust separately parse typed values. These are limits on generalized coverage, not demonstrated defects in the represented fixture or an exposed input endpoint. No parser probes, generated cases or new execution were run here.

The runner names `TestCPSSettlementMigrationCompatibility` explicitly and requires its `--- PASS:` marker, so absent/skipped matches cannot pass this gate. The distinct atomicity test remains separate evidence; its failure schedules are not additional cases of this migration fixture. CPS-016 remains `recovered-partial` / `partial-machine-model`; no complete protocol volume is promoted.

## Existing hosted execution verified

[Protocol job156114430136, run50594156331](https://github.com/djshellshoxxx/circula/actions/runs/50594156331/job/156114430136) checked out exact synthetic merge d48fd770 and used actual Go1.26.12 linux/amd64. Independent review read all1,597 decoded log lines in bounded chunks:

| Log evidence | Observed result |
|---|---|
| Python settlement compatibility | Named test OK |
| Go migration compatibility | Named test RUN/PASS, normal mode,0.33s |
| Rust settlement integration binary | Named test OK, one passed |
| WASM release build plus actual Node runner |19 checks passed; source settlement callback is included before final reporting and increments only on success |
| Rust CLI summary |11 suites,414 reported checks =90 interface/file pin checks +324 rule cases; not414 semantic cases or a settlement CLI suite |
| Live client workflow in same log |95/95 live2xx operation report and named test PASS; broader client source was not independently audited here |
| Final runner |All protocol suites passed |

Python/Node/rustc/cargo runtime versions are not printed in the inspected log; crate version0.1.0 is not a compiler version. Rust formatting/clippy/no-default-feature and approved licence steps report success. This verifies existing hosted evidence, not local execution or formal approval. It does not qualify all cryptographic operations, production transports, device acceptance, full CPS-016, other storage engines or deployment.

The decoded UTF-8 RAW is128,349 bytes, SHA-256 `e51167d9bd9068b18289cc51041fee6e5439a36a2517d8389bf2e6e7524ff063`, private0600. Full log remains local; published commitment is not durable RAW replay. Python3.12.16 standard library and bounded native Git were ready locally; no Python packages, Go SDK, browser or other runtime was installed or exercised. No Go/GOMOD/stamped-build readiness is claimed for this read-only scope. Prior source/cache/RAW was preserved.

## Integration status and next action

Separate actual-main CI run50598538103 remains pending with no jobs exposed at the inspected snapshot. Its outcomes require separate verification, including native platforms; the prior #182 head's eight ordinary successes/native conditional skip are not a substitute. No workflow was launched, rerun or cancelled here.

Open PRs13 to13. Full213-head census100+100+13+0: no names added/removed versus prior213, only main and expected coordinator movement. Metadata does not newly prove29 inherited dispositions. #181/#182 and equivalent local fixture aid are already integrated; no reimplementation or remerge. #183 remains separately owned at8a007b4a8b34a410ed9aaadfe11fdffed3743fcb, with generated TRACE composition and prior export P2 findings/all-audit-count assertion residual still requiring owner reconciliation. Earlier seven-file aid must not overwrite newer docs or duplicate its adopted assertions. #167/#174 unique work and all policy/future holds remain.

Global codex-autonomous-01a2318d-20261201 remains active/workers_finished=false. Issue157 has two comments/no release, unpublished xSync remains unreconciled; protection configuration remains unknown after prior403, not retried. This task's release transfers no integration authority. Existing owners complete #183 and remaining unique work, qualify the exact intended tree and required formal/protection/native gates, then serialize ordinary guarded integration and separate actual-main checks. Core remains unfinished.

Preserve `/workspace/scratch/7b1543290b2c/circula-cps016-review-20261220`, including checkout, setup/source manifest, private hosted log and publication records, plus all prior roots. No product refs, PRs, closures, merges, CI triggers, activation or deployment were changed by this scope. Source review is not runtime re-execution or blanket protocol completion; do not rerun this closed review for status.
