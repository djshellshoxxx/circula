# Linked-trade listing correction — 2026-12-13 Pacific

Implemented and locally qualified in an isolated source proposal. **Not merged,
enabled or deployed; UX-047 remains partial.** Foreign source/integration
ownership and all policy/future-module holds remain unchanged.

## Member behavior

A listing archived after trade review previously produced HTTP422 with an error
summary pointing at a nonexistent visible `f-listing_id` control. The listing was
retained only in a hidden input, so a member could not remove it while preserving
the entered trade. A new real HTTP regression failed at the missing control
before this repair.

On a listing field refusal, the proposal now shows a labelled select with the
existing link selected as **Keep linked listing**, and an explicit **Continue
without a listing** choice. The summary targets that select; inline error and
ARIA associations use the shared control template. An unchanged resubmission
still refuses; the adapter never silently removes a listing. An explicit empty
choice survives review, back/edit, review and confirmation, preserving the
counterparty, direction, exact minor-unit amount and escaped note. Idempotent
replay returns the same single proposed, unposted trade.

Three exact `(listing_id, detail)` phrases now dispatch through the catalogue:
unknown listing, wrong counterparty and wrong direction. Their English remains
unchanged. Malformed, missing and paused references retain the same unknown
listing wording; unknown or near-match field/detail pairs remain literal escaped
data. Service/domain/API rules, routes, privacy policy and tenant lookup remain
unchanged. Ordinary linked forms retain their existing hidden input.

## Exact source and application aids

Baseline main: `29a2a2714bf426e642245fa445b905baaa4a36a9`.
Prior prepared20 tree: `e94ec680849d2d26e26eeb85e4910efe50c691e2`.
New prepared24 tree: `2e7dfae0e55cfe5b757b5cad77c49bf38f766e02`, 2,284 tracked
files, 24 changed paths relative to main. Exactly eight paths change above
prepared20; [source-map.json](source-map.json) lists all postimage hashes and paths.

- [complete-main-based24.patch](complete-main-based24.patch): 146,907 bytes,
  SHA256 `c09fe07574be2e6d41469233fbff9ff33fe1dd70f9ad1e745de0507ac0626dc3`.
- [delta-over-prepared20.patch](delta-over-prepared20.patch): 31,897 bytes,
  SHA256 `536229455e28a7adbc52f06bf2d1a2fdb54dc56f4f00a148199a3547140bd6a0`.

An independent 2,284-blob/tree Merkle calculation equals native Git's tree.
Applying the complete patch to main in a separate temporary index/object store
produced the same tree; original source index hash stayed equal. Proof stores
were retained. No product commit or product ref was created.

The recorded source/integration owner must reconcile newer work and use an
appropriate existing candidate: **apply complete24 once, or delta8 once on exact
prepared20**. Never stack complete24 with complete20/19/13/8/4/2 application aids.
Earlier independent repairs remain eligible without gating them on this slice.

## Native execution and evidence

Go1.26.12 Linux/amd64, CGO1, explicit owned Git/GOROOT/GOMOD binding and VCS
stamping: revision main29a, modified=true; race binaries explicitly stamped
race=true. Pinned SDK executable SHA256
`1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f`.
Offline GOPROXY, default sumdb, read-only module mode, GOWORK/GOENV off,
GOTOOLCHAIN local, p1/GOMAXPROCS2/GOGC50/GOMEMLIMIT1GiB soft.

Three controllers produced 33 controlled child-command receipts: 32 exit0 and
one intentional RED test exit1, not 33 tests. Five test-binary compilations
completed (one RED, four GREEN). Controller exits were **0, 1, 0**:

1. RED: real archive-after-review HTTP test failed only at the absent visible
   correction control; exact named failure, no skip/named pass, empty stderr.
   Source/SDK/modules/original-work/Git guards passed. The test was subsequently
   expanded for GREEN; its original source hash is recorded in private manifests,
   but the pre-expansion full source body was not separately archived.
2. Initial GREEN: all 19 child commands exit0, including both web/messages modes,
   formatting, affected vet and TRACE generation/freshness. Strict final index
   hash guard failed; all other preservation guards passed. The runner sampled
   its index hash before its own `write-tree`. Cache-tree refresh is plausible,
   but the original index bytes were not saved, so the exact byte-level cause is
   **unproven**. Original controller, receipts, raw output and failure remain;
   this run is not relabelled an overall pass.
3. Reviewed continuation: computed/checked the tree before freezing the index,
   pinned the entire unchanged source and all four existing binaries, then ran
   nine metadata/runtime commands with no compilation, generation or source edit.
   All preservation guards, including exact index and binary hashes, passed.

Final continuation: **392 package-qualified test identities per normal/race
mode, 784 passing outcomes**, not 784 distinct tests. Web contributes five
top-level tests plus five subtests (10); full messages package contributes382.
Zero failures, skips or race warnings. Includes real archived/malformed/missing/
paused/wrong-owner/wrong-direction refusal, escaped values, unchanged retry,
explicit unlink and idempotent replay; distinct catalogue sentinel also traverses
the actual HTTP path. Existing proposal-template and password-routing regressions
are included. This does not imply full web/service/API/project qualification or
a fresh aggregate of historical565+later test slices.

Refusal checks cover transaction/entry/audit **counts** and payer balance object;
they do not prove whole database, all row bytes, foreign tenant or all account
invariance. Activity signals are asserted disabled in fixtures. Successful
ordinary trade proposal is exercised; successful erasure/MFA enrolment/SMTP and
held SEC026 setup are not. TRACE is a citation inventory, not execution proof.

Admission floors: 1GiB free disk and3.5GiB host MemAvailable; once/second abort
below512MiB disk or2GiB host. Compile/vet600s, metadata30s, runtime180s with
test timeout120s. No aborts. These are sampled bounds on a shared host, not
cgroup hard limits/reservations; GOMEMLIMIT is soft. Full scans are not
interruptible wall-clock bounds. Process-group absence is namespace-local only;
uncatchable controller loss, tiny spawn assignment and repeated signal limits
remain. No cleanup or stale private environment reads occurred.

All66 raw stdout/stderr files and six full before/after manifests remain private
0600 locally, excluded from publication. Local independent review of actual RAW
is not durable RAW reparse proof. All source, SDK/modules/compiler caches,
test binaries, diagnostic citations and proof stores are retained. Any future
execution requires fresh source/environment/ownership/capacity checks.

## Ownership, census and remaining integration

Owned isolated task: `UX047-trade-listing-correction-20261213`, claim
`09f09289ac718aeb005ead96430cee7f710034d3` (parent ae880a1). Independent review
is recorded in [review.md](review.md), not formal approval or integration authority.

Main29a and four PRs163/107/85/83 remain unchanged. Issue157 still has the same
two comments and no ownership release. Actions direct status queries each
returned total_count0 at inventory and final refresh; this does not prove foreign
workers ended. 196 heads paginated100+96+0: durable5204 snapshot comparison shows
zero added/removed names and only the expected coordinator advance. This is
metadata coverage, not all-branch semantic proof. All29 historical dispositions
and unavailable anchors retain their uncertainty; three prior narrow current
preservation proofs stay within their original bounds. No refs were deleted.

Four PRs before/after; no new product branches, PRs, closures, merges, CI dispatch,
release, deployment or activation. GLOBAL integration owner remains active with
workers_finished=false; no foreign record was released. Coordinator branch
must never merge into main.

Next: recorded source/integration owner reconciles candidate/newer work, refreshes
product HANDOFF/TODO under that ownership, qualifies the exact published
combination with required runtime/race/static/security/browser/native-platform
gates and formal review/protection evidence, then performs an ordinary serialized
guarded merge and separately verifies actual-main checks. Current protection
configuration remains unknown from prior403; local agent review is not formal
approval. UX047 partial, SEC026/GOV021/recovery-provenance/closure-policy and
fifteen future-module integration/activation holds remain. Never run held e2e
setup as a shortcut. Keep the engineering task enabled with its schedule unchanged.

Prior prepared20 proof:
[populated-ledger regression](https://github.com/djshellshoxxx/circula/blob/ae880a1e1260055d94939c3cdc8bcfa356138e81/reconciliation/2026-12-13-erasure-posted-ledger/README.md).
It links prior19 static/runtime/CLI-build evidence, environment readiness and
actual-main proof, all closed within their original bounds. None was rerun for
status or transferred wholesale to prepared24.
