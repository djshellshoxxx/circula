# Core reconciliation — 2026-12-01 Pacific / 2026-12-02 UTC

## Verified results, not a takeover

Fresh main: `91905df494392680d8737fd53cf6c31423bc56c3`, tree `e63636ece6a3c63782aeba5f468d3d9bc7680a98`.
PR148's normal merge has parents `28caef7b0db59a3133df044cb4b3ce21cc296bc9` and reviewed source `69dc932c0f94a4c53c6416b717c76df876632d67`; native ancestry and tree verified.
Source run46674312058 passed seven applicable jobs. ORIGINAL push run [46679833367](https://github.com/djshellshoxxx/circula/actions/runs/46679833367) passed all nine jobs on attempt1, including native Windows/non-race and macOS Intel/race. Do not confuse the later nightly46743442967 with this push.
Independent original Linux ZIP15508805376:141449bytes,SHA256fe7aff527a48d32724ba7bf0a4c4f82f07bea764037c2bfd59f26d9ac71990d2; clean main, exit0, uncached full race,3399 named passes,6 skips,0 failures,16 passing+2 no-test packages. New WAL-truncate and existing checkpoint-write parents pass. Browser600 passes. Windows/macOS each16 passing+2 no-test packages. These are hosted results independently read, not local reruns.

PR145/146/147/148 are already merged. Completed role-list/inbox/session/title/join/truncate source work must not be repeated. L9 remains partial: deterministic truncate evidence does not establish read/fsync/device/power-loss durability.

## Useful work prepared

The isolated docs proposal corrects stale active queues in HANDOFF/TODO and the L9 matrix, marks PR148 integration/native qualification done, and keeps broader L9 partial. It is an APPLY-READY PROPOSAL against main91905df, not product-published or merged. Native diff whitespace and reverse-application checks passed. Independent review approved provider facts; its two wording recommendations were applied (past tense; unrelated API mention removed from product preamble). No Go/browser test was run for these documentation changes.

The unique API branch `codex/complete-api-features`, head `005d7585750314887b972e33d85b017d43dc5f2a`, is three commits ahead of main and has no PR. Its implementation is NOT part of main. Independent source review found a concrete schema mismatch: own-member removal accepts/documents no body, but OpenAPI requestBody.required is true. A one-line optional-body proposal is preserved against that exact head. It was mechanically checked to change only that flag; not full schema/HTTP validation. Required next regressions: bodyless self-removal with current If-Match and idempotency key succeeds/replays once; administrator bodyless removal of another member still rejects missing reason_code. Author local evidence is separate from independently executed results; no API tests were run by this review lane. No branch takeover or publication was performed.

## Incremental census and limits

The complete paginated current listing contains180 heads, compared with177 baseline heads:173 exact unchanged tips,5 new heads,2 changed existing heads,2 absent maintenance names. Four new feature heads are verified main ancestors (#145–148). The fifth is the unique API branch above. Other changed heads are main and coordinator metadata (including our claim). The two absent maintenance refs were already recorded after their integration; no branch was deleted here.

Reuse29 unchanged historical semantic dispositions, not fresh equivalence proof. The old local-only anchor remains unavailable. Future/policy source was not inspected or executed. This receipt does not recertify every old branch, every acceptance criterion, or overall Core completion. Current five open PRs are all held policy PRs; before/after count5. This run created0 PRs,0 remote branches,0 product commits/merges and1 isolated local worktree. It performed independent qualification/review and prepared two correction patches.

## Ownership and binding

Root claimed only additive task `L9-independent-main-reconciliation-20261202` by guarded child commit `2cac3119fa73868efec74bc30d3b6ac5a8a9bd80`. Integration owner `codex-autonomous-01a2318d-20261201` and all other task records remain untouched. Global record still says active/workers_finished=false. We cannot establish that the Windows-local sync successor writer ended or reconcile its unpublished files here. Age alone is not recovery evidence. This receipt releases ONLY our independent review task; it grants no integration authority.

Existing local `circula` had seven dirty UI files, left untouched by this lane. A fresh exact-main detached worktree `circula-reconcile-20261202` has only the three proposed docs edits. HEAD/top-level/absolute Git dir were verified. No Go build/stamping/import result is claimed; /usr/bin/go is GNU Go and no heavy SQLite compile was attempted. Python standard-library tooling only was needed.

## Resume

Read PROTOCOL/state at the latest coordinator ref and claim only idle/released scope with CAS. The integration owner should reconcile the verified PR148 main gate and its local-only sync successor before continuing L9. Apply/review the prepared documentation patch through its serialized candidate. The separate consolidation lane should establish API-branch ownership, address the exact schema mismatch, add missing regression coverage and qualify the actual candidate before routine integration. Do not create duplicate feature implementations, unnecessary refresh branches or a status-only CI loop.

Preserve SEC026/GOV021/reviewer-recovery decisions, five held policy PRs, fifteen standalone future-module integration/activation holds, manual/external/locale limits, licence/deploy/release/history/privacy/security constraints. Keep continuation enabled; existing ownership is unresolved, not proof all engineering is exhausted.

## Preserved artifacts

Provider archive:180375bytes,SHA25648215a444a1e1fca44c12a2f06e86417b94ffa82795149ebb149cded24e41cce; six original artifacts/logs plus manifest. Companion files contain the exact independent provider/API/doc reviews, completed-records patch, API schema proposal and incremental census receipt. Canonical coordination branch must NEVER merge into main; apply only reviewed product proposals to their exact bases.
