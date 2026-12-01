# UX-047 follow-up integration — 2026-11-29 UTC

## Scope and integration order

This follow-up preserves the completed Core and maintenance candidates and adds
bounded, reviewed presentation corrections. UX-047 remains partial. Ordinary
eligible source integrations are authorized; policy-held #83/#85/#86/#94/#107,
SEC-026/GOV-021 choices, all fifteen isolated future modules, and licence,
locale, manual/external, release and deployment decisions retain their gates.

The updated integration record pins the source identities below. Candidate CI
and actual-main qualification are separate. At this source checkpoint,
[actual-main run 46241577603](https://github.com/djshellshoxxx/circula/actions/runs/46241577603)
has seven of nine jobs passed, including native Windows and browser checks;
Linux and macOS race jobs remain pending.

| Source | Exact commit | Tree | Recorded state |
| --- | --- | --- | --- |
| Core #143, preserving #142 | `aed9ee9d834e6e3a478e989199f5334178d7a316` | `2b7258b8b479a5b2afcde6643b6b5075b53f1ea8` | Preserved through #140 |
| Maintenance #140, including Core | `1128db8a8c7b321c1ebf3d2e4ec1835f6ef2084e` | `e0cef5ed8a590a847037a4c88ba96dedf8cd6f74` | All seven applicable candidate jobs passed |
| Actual `main`, normal #140 merge | `a6a8231947bcc90ea28914a282067678df7b2a88` | `e0cef5ed8a590a847037a4c88ba96dedf8cd6f74` | Merged 2026-11-29 08:13:30 UTC; seven of nine main jobs passed, Linux/macOS race pending |

The coordinator normally merged the qualified combined #140 directly to `main`
after retargeting it and checking fresh provider gates. Independent review
confirmed that this tree exactly matches the qualified combination: the
coordinator recorded 3,328 named Go passes, six explicit skips, zero failures,
598 browser passes and all seven applicable jobs passed. All original
#140/#141/#142/#143 heads are ancestors; the coordinator owns their PR
reconciliation. No intermediate #143 merge on the old SQLite dependency is
needed. Publish and qualify this follow-up against `main`; never merge it into a
feature base. Refresh provider state before each action and record actual-main
checks separately. The coordinator owns remote publication and merges. This
local preparation preserved all original commits and source history. The
coordinator verified every original/final #140/#141/#142/#143 source commit in
main. The two Dependabot refs for #140/#141 are absent after merge without an
explicit branch-delete action by the coordinator; feature refs for #142/#143
remain. Source-history preservation does not claim that every branch name remains.

## Shared-page session-warning display zone (UX-024)

The initial warning on `/account/time-zone` and `/account/password` used UTC
despite a saved display zone; the authenticated extension response already used
the saved zone. Shared public pages viewed with a valid session had the same
missing viewer-context boundary. The correction reuses the authentication
already performed for the shared shell's security-notice banner. When no viewer
context was supplied, the shell uses that resolved actor to read the display
preference; the banner receives the same actor.

No authentication call is added. Numeric expiry, timers, extension policy, CSRF,
authentication gates and security-notice behavior retain their contracts. Public
pages remain available anonymously. Invalid or revoked cookies cannot load the
former member's preference; failed preference reads retain the UTC fallback.
No preference retention, schema, API, locale or policy decision changes.

The independently reviewed source is
`2c1b5a6208d86d80ef98ba4847479bacbc8fa2bf` (tree
`8ab0b706d9f1ac61b46caf2e96f33ab7db3e9a6c`), based on the Core candidate above.
Local merge `b635798854650c43a8fd5b61874fefd0444ac8d7` (tree
`a953f288196b27b11d8d654d721d40a2c0192e4a`) has first parent `1128db8` and second
parent `2c1b5a6`; the merge required no conflict resolution. Its four changed
implementation/test blobs exactly match the reviewed source:

| Path under `internal/web/` | Git blob |
| --- | --- |
| `render.go` | `4b8805ecbd4cdd8c8cbca8b220765282d8edc690` |
| `h_security.go` | `b9e3914b63b9a187748404111a96f366fb1250bc` |
| `session_warning_zone_test.go` | `f8e14929665b2768fc06b8e8495821a53e61d3a0` |
| `shared_shell_zone_test.go` | `c1a68b9373b2b85c552c9d0baf73483e0d617897` |

Local merge `915267f6e04f15a98d73ce5e52cfec55e96b62f4` then preserves actual
main `a6a8231947bcc90ea28914a282067678df7b2a88` as its second parent, with
`b635798854650c43a8fd5b61874fefd0444ac8d7` as first parent. Its tree remains
`a953f288196b27b11d8d654d721d40a2c0192e4a`: the main-history merge changes no
source or test bytes. Direct tree comparison also confirms that main `a6a8231`
has exactly the qualified `1128db8` tree.

### Preserved source execution evidence

The source worker and independent reviewer established the following under Go
1.26.11 with the race detector, uncached execution, one package worker and a
bounded timeout. The evidence below preserves the reviewed bytes; the baseline
failure log is gzip-wrapped to retain its original HTML whitespace.
Counts are top-level tests, not subtest totals or complete-suite claims.

| Source/check | Observed result | Evidence |
| --- | --- | --- |
| Unchanged `aed9ee9` production with the final HTTP regressions | All three targeted tests failed as expected; package 9.862s | [Baseline failure, gzip](evidence/shared-shell-zone-2026-11-29/baseline-failure.log.gz) |
| Corrected `2c1b5a6` source, same three HTTP regressions | 3 passed, package 11.719s | [Corrected HTTP run](evidence/shared-shell-zone-2026-11-29/corrected-http.log) |
| Corrected source, affected authentication/session/time-zone checks | 23 web tests passed, package 45.866s; four message tests passed, package 1.052s | [Affected race run](evidence/shared-shell-zone-2026-11-29/affected-race.log) |

The three failing/passing tests are
`TestSessionWarningHTTPUsesSavedDisplayZone`,
`TestSharedShellWarningRetainsSavedZoneOnValidation`, and
`TestSharedShellWarningAuthenticationAndFallbacks`. They exercise real handlers,
authentication, services and SQLite: initial versus extended text; unchanged
numeric expiry and extendability; half-hour, winter and summer zones; saved and
cleared preferences; account-form validation; rejected CSRF; another member's
default zone; anonymous and forced-password routes; revoked cookies; and the
UTC fallback when the isolated fixture's preference table is unavailable.

The affected source checks also cover password changes and throttling, recovery,
administrator reset, MFA, security notices, session ownership and confirmation,
cookies, authentication observation, fixed session lifetime and escaped time-zone
catalogue content. The individual test names remain in the preserved log.

### Execution on the maintenance combination

Maintenance changes the SQLite dependency from 1.62.0 to 1.63.0. Because the new
HTTP regressions use that real store, the follow-up runs a bounded combined check
on immutable merge `b635798854650c43a8fd5b61874fefd0444ac8d7` rather than assuming
the original source pass qualifies the changed dependency. Exactly seven
top-level tests passed (11 named passes including subtests), with zero failures
or skips; the web package completed in 20.545s. Stderr was empty.

[Captured Go JSON events](evidence/shared-shell-zone-2026-11-29/combined-http.jsonl)
retain timestamps, test identities and observed results. The executed command,
with line wrapping only, was:

```sh
env GIT_DIR=/workspace/scratch/f95305ace72c/circula/.git/worktrees/circula-followup-integration \
  GIT_WORK_TREE=/workspace/scratch/f95305ace72c/circula-followup-integration \
  GOMODCACHE=/workspace/scratch/f95305ace72c/runtime/gomod \
  GOCACHE=/workspace/scratch/f95305ace72c/runtime/gocache \
  GOTOOLCHAIN=local GOGC=20 GOMAXPROCS=1 \
  /workspace/scratch/f95305ace72c/runtime/go/bin/go test \
  -json -race -count=1 -p=1 -timeout=5m \
  -run '^(TestSessionWarningHTTPUsesSavedDisplayZone|TestSharedShellWarningRetainsSavedZoneOnValidation|TestSharedShellWarningAuthenticationAndFallbacks|TestSessionExpiryWarning|TestWebSecurityNoticesAndDisable|TestTimeZoneDisplay|TestPasswordChange)$' \
  ./internal/web \
  > /workspace/scratch/f95305ace72c/circula-followup-integration-http.jsonl \
  2> /workspace/scratch/f95305ace72c/circula-followup-integration-http.stderr
```

The working directory was the explicitly bound follow-up worktree. Python 3.12.14
standard-library tooling checked event totals and copied evidence; no additional
Python package was needed. No full store suite or browser install was repeated.
The prior browser download attempt was blocked by CDN HTTP 403 before assertions;
it supplies no browser qualification for this candidate.

## Announcement validation (UX-021 / UX-022 / UX-047)

Announcement refusals previously named the `body` field “Terms text”, although
the announcement editor labels it “Message”. Its known 1–4000-character detail
also bypassed the catalogue. The correction adds one exact field/detail mapping
to `validation.detail.announcement_body_length` and a form-scoped label override
at the announcement handler. The default refusal path and terms editor retain
their existing labels; field identifiers and the original domain error remain
unchanged. The service's trimming, Unicode length boundaries, authorization,
publication/audit behavior, API contract and arbitrary-detail fallback remain
unchanged. Source review confirms catalogue delegation; runtime checks establish
the visible label, boundary and escaping behavior.

The independently reviewed source is
`1e30dc6bd78b266798bc3ce91458073d536ede0f`, tree
`427c3ca31ed9854e7115079e798211bb5b23d3cf`, with parent
`1128db8a8c7b321c1ebf3d2e4ec1835f6ef2084e`. Its five files retain these exact
blobs in the combined candidate:

| Path under `internal/web/` | Git blob |
| --- | --- |
| `announcement_validation_catalog_test.go` | `48cabe5b76093b5b505bf56c33116c5ea1386dff` |
| `h_admin_f2.go` | `70ce854e60b53825ae30fc254b04e931e085e191` |
| `messages/en.json` | `5b06be78a88eef10acc3e051a416d7fbbafbd0f8` |
| `messages/validation_test.go` | `dcc7bbb5944acd98265dc227f4181cfbb5e91fce` |
| `refusal.go` | `16426d4414ea66f92ec5bf653c8c0868b14d3562` |

Independent review approved the immutable source, its evidence and preservation
in the combined product merge. All 1,485 previous catalogue entries retain
their values; exactly one entry is added and duplicate-key checking passed.

The unchanged [source receipt](evidence/announcement-validation-2026-11-29/receipt.json)
contains exact commands, per-test results, runtime settings and SHA-256 evidence
hashes. Every copied source evidence file was rehashed against that receipt.
The regression patch is gzip-wrapped to retain its original diff whitespace;
its receipt hash applies to the decompressed bytes.
All source runs used Go 1.26.11, `-race -p=1 -count=1`, explicit worktree binding,
the same isolated caches, and default `go test` vet checks.

| Source check | Observed result | Evidence |
| --- | --- | --- |
| Unchanged `1128db8` production with the recorded regression-only patch | Four invalid HTTP subcases failed on the old label; the message test failed because the new catalogue key was absent | [Regression patch, gzip](evidence/announcement-validation-2026-11-29/red-tests.patch.gz), [baseline events](evidence/announcement-validation-2026-11-29/red.jsonl) |
| Corrected complete messages package | 50 top-level and 318 subtest passes, 1.275s | [Message events](evidence/announcement-validation-2026-11-29/green-messages.jsonl) |
| Corrected affected web selection | 15 top-level and 25 subtest passes, 17.884s | [Regression events](evidence/announcement-validation-2026-11-29/green-regressions.jsonl) |
| Corrected announcement service selection | Two top-level passes, 4.166s | Same regression events |
| Corrected announcement API selection | One top-level pass, 2.606s | Same regression events |

The corrected runs have zero failures and skips. The real HTTP regression
rejects empty, whitespace-only and 4,001-character bodies, including a
4,001-character body containing markup, with HTTP 422, matching summary/inline
Message errors, escaped retained
input and no announcement or audit publication. It accepts trimmed one- and
4,000-character Unicode boundaries and verifies stored text. The same fixture
proves terms still uses “Terms text”; additional refusal tests cover unknown
fields/details, default-label isolation and unmodified domain errors. Existing
listing-title, terms, announcement, refusal, service and API tests also pass.

## Final combined product and execution

Normal merge `3eec7c1dee14e7a11711d9ad7b8c84ae9dfdb8ed`, tree
`683cedc9d8c5e9e100c4b3ec8c8dee29872c9328`, has first parent
`915267f6e04f15a98d73ce5e52cfec55e96b62f4` and second parent
`1e30dc6bd78b266798bc3ce91458073d536ede0f`. It preserves actual main and both
reviewed source commits. The only implementation/test differences from actual
main are the four time-zone files and five announcement files listed above.
All nine blobs match the reviewed sources; no product conflict resolution or
additional implementation change was needed.

The bounded combined run exercises both corrections together under the final
dependency set. All four top-level HTTP tests passed, with 15 named passes
including subtests, zero failures/skips, one passing package and exit code zero.
The [execution receipt](evidence/UX047-followup-combined-http-2026-11-29.json)
records the exact command, HEAD, terminal event timestamps and source digest:

```sh
go test -json -count=1 -race -p=1 -timeout=5m \
  -run '^(TestSessionWarningHTTPUsesSavedDisplayZone|TestSharedShellWarningRetainsSavedZoneOnValidation|TestSharedShellWarningAuthenticationAndFallbacks|TestAnnouncementBodyValidationCatalogueHTTP)$' \
  ./internal/web
```

The repository's `scripts/traceability -record-results` recorder invoked that
command using the explicitly bound follow-up `GIT_DIR`/`GIT_WORK_TREE`, official
Go 1.26.11, `GOTOOLCHAIN=local`, `GOGC=20`, `GOMAXPROCS=1` and the isolated caches
shown above. The recorder verified that HEAD and its source fingerprint remained
stable throughout execution. The receipt honestly records `dirty: true` for the
uncommitted documentation/evidence being prepared; implementation and module
inputs matched the immutable product merge. The source digest for that recorded
snapshot is `dba7cb36cada2899380467dcfc1a363d204e9421731e92221690b31814b44de3`.
Subsequent candidate changes are documentation/evidence only. This historical
execution receipt does not claim clean final-head CI and is separate from the
committed citation-only traceability inventory.

## Requirement traceability and final static checks

The deterministic inventory is regenerated from this worktree with explicit
`GIT_DIR` and `GIT_WORK_TREE`, `-root` set to the same absolute worktree, and
`-head 3eec7c1dee14e7a11711d9ad7b8c84ae9dfdb8ed`. Its recorded HEAD is the
product merge used as the caller-supplied base, not a tested-build claim.
Generation and `-check` are run without `-evidence`; dated execution results stay
in the separate receipts. Generation reported 531 requirement IDs, 13 built
requirements without test citations, zero unknown IDs, zero duplicates, and
895 of 906 legacy citations still resolving. `-check` passed with the inventory
up to date. These are inventory results, not new requirement-completion claims.

Formatting of all eight affected Go files and `git diff --check` passed.
`scripts/check-hygiene.sh` passed, including its four Python regressions.
Catalogue duplicate-key/preservation checks passed. Explicit Git comparisons
confirmed all nine reviewed blobs and ancestry of actual main, the maintenance
candidate and both independently reviewed source commits.

## Acceptance limits

Focused local results and independent source review do not replace required
final-head CI or actual-main checks. No complete browser run, native Windows or
macOS run, full store suite, manual screen-reader pass, external security review,
whole UX-047 completion, release, deployment or licence decision is claimed here.
The existing completed member-role, inbox, expiry-message and title-detail work
must not be repeated. Continue from these preserved candidates and their current
provider records.
