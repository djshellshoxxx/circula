# Core recovery and form corrections — December 2, 2026 Pacific

## Source and ownership

This record accompanies [PR #149](https://github.com/djshellshoxxx/circula/pull/149).
The owner requested actual Core engineering, consolidation, independent review,
verification and ordinary integration. Work reuses `codex/complete-api-features`.
Task `CORE-owner-request-20261202-fe4ccc` on
[`automation/circula-coordinator`](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json)
records subsequent exact-head and actual-main results. That task does not assume
or release the older global owner or its Windows-local L9 sync work.

The starting main was `c00bcb71084e609853132f874939711e6b8fca15`. Its
[original CI run](https://github.com/djshellshoxxx/circula/actions/runs/46855367811)
failed four jobs after the CDL addition: catalogue injection/resource/footer
checks on Linux, Windows and macOS, plus one browser colour-token check. The
preceding `91905df494392680d8737fd53cf6c31423bc56c3` passed all nine jobs in
[run 46679833367](https://github.com/djshellshoxxx/circula/actions/runs/46679833367).

The 180-head census found one new unique Core candidate beyond the established
dispositions: API `005d7585750314887b972e33d85b017d43dc5f2a`. Four other newly
recorded product heads were already main ancestors. Historical, policy-held and
future-module branches were preserved; this was not a new semantic audit of
every unchanged historical branch.

## Recovered implementation

The original API branch and current main histories are both parents of the
published recovery commit `a69ab6513b80b4df352fca8f61b33d232fd321f4`. Its tree
`08c38b502afd1835478cac355d8c23ca7b2dab47` exactly matches the prior prepared
composition. The former prepared worktree no longer existed; source was recovered
from coordinator patches and verified against their hashes and recorded trees.

| Area | Behavior recovered | Verification boundary |
|---|---|---|
| Membership API | Required `If-Match`, rechecked inside the service write transaction; strong membership ETags | Clients read the current ETag before a status write. Missing headers return 428; stale or weak matches return 412. Wildcard existence checking and idempotent replay retain their contracts. |
| Voluntary departure | Bodyless self-removal remains valid; another member's removal still requires its reason code | OpenAPI and contract regressions cover the distinction. |
| Temporary authority | Conditional self-removal compares the stored membership revision while authorization and departure guards keep the effective principal | No recovery-policy decision is made. |
| CDL branding | Local decorative SVG, existing theme tokens, credits/help order and protected homepage navigation | Production CSP, escaping assertions, remote-resource and inline-code restrictions remain enforced. |
| Traceability | Explicit repository roots override inherited Git repository selectors | A disposable decoy-repository regression covers configuration/index isolation. |
| Browser colour reader | Recognize only canonical transparent RGBA as equivalent to `transparent` | Opaque, translucent and gradient-literal controls remain. |
| Export fixture | Use existing small test Argon parameters for unrelated dummy-password setup | Production authentication defaults and all export/migration/checksum assertions remain unchanged. |

Independent API/service and branding/security reviews found no blocking source
issue. Earlier native results remain evidence for their recorded source scopes;
they are not described as newly executed verification of later commits.

## Additional Core corrections

### Network forms

Suspend, resume, close and cancellation retain the wire field `reason`, but now
use distinct control/hint/error IDs. Retained values and errors belong only to
the submitted operation. The error summary targets its actual field, labels
describe that operation, and each visible form retains the existing CSRF token.

`TestNetworkActionFormIsolationHTTP` and the updated network catalogue test cover
initial and refused-page uniqueness, error targeting, values, escaping, sibling
CSRF controls, unchanged refused state and corrected retries. These changes do
not alter service authority or network transition rules.

### Listing edits

The edit handler reads the authorized listing and confirms ownership before
redisplaying it. The kind comes from stored immutable data, so omitted or forged
`type` values cannot relabel an offer as a request after another field fails.
The final update retains its service-owned transactional validation and authority.

`TestListingEditRefusalKeepsStoredType` covers offers and requests, missing/forged
kinds, price/title refusals, retained values, unchanged stored data and correction.

### Closure notice input

Nonempty malformed and overflowing notice periods are refused before scheduling.
Empty/whitespace input and explicit zero keep the existing default; valid values
still pass through the service's bounds. The refusal uses the generic field-error
summary rather than falsely reporting that a correct network confirmation failed.

`TestNetworkClosureMalformedNoticeHTTP` checks state, audit, notification and
ledger preservation and a corrected 45-day request.
`TestNetworkClosureNoticeDefaultsAndBoundsHTTP` covers existing defaults and limits.

Two scenarios in `e2e/tests/core-form-corrections.spec.js` use independent real
instances for keyboard correction, closure refusal/safe retry/cancellation and
offer edit recovery. They do not modify the shared browser seed. Independent
review corrected the screen-reader error-prefix assertion and scoped the closure
reason locator before source approval.

### Malformed form decoding

A follow-up audit found a shared request-decoding defect. Reading the CSRF field
through `PostFormValue` implicitly parsed the form and discarded its decoding
error. A malformed raw pair such as `amount=%zz` could disappear while valid
CSRF and reason fields survived; a later `ParseForm` returned nil because the
partial result was already cached. The credit-limit handler interpreted the
missing amount as an intentional override reset. The closure handler similarly
interpreted a dropped `notice_days` field as the documented default.

The standard-library-only reproduction executed successfully for malformed
percent escapes, semicolon separators and query strings. The product effects
were independently traced through the authorized handlers; they were not
executed against a local database. This is a data-integrity defect involving an
authorized caller, not a CSRF or authorization bypass. Ordinary browser encoding
of literal `%zz` sends `%25zz` and does not reproduce the malformed transport.

The repair validates the first POST form parse before CSRF field lookup, retains
the early cross-origin refusal and ordinary multipart handling, and cleans up
multipart state on the request used by the handler. Malformed decoding receives
a generic localized 400 response; an exposed body-limit error receives 413.
Validly decoded field errors, intentionally empty defaults and existing CSRF
validation retain their contracts. Focused HTTP qualification must establish
unchanged credit/network state, audit events, notifications and ledger data after
refusal, together with successful ordinary form and multipart submissions.

`TestFormDecodingBoundary` covers raw percent/semicolon/query errors, invalid
content type, missing/truncated multipart data, body limits, both CSRF channels,
bodyless header-token requests and cross-origin refusal order.
`TestMalformedFormPreservesCreditLimitHTTP` and
`TestMalformedFormPreservesNetworkClosureHTTP` check the actual authorized
routes, retained revisions/state and side-effect counts, followed by valid
correction. The shared error-page cases also check the new 400/413 statuses,
localized titles, request correlation and response headers.

Both independent reviewers approved the seven-file repair after an isolated
helper probe caught an unreliable multipart test fixture. Cutting an arbitrary
midpoint can end in a MIME header where Go accepts EOF; the corrected fixture
removes the final delimiter after a complete value and reliably produces a
decoding error. The initial failed fixture receipt is retained separately from
the corrected twelve-case helper pass. No application HTTP pass is inferred
from that standard-library-only check.

## Verification at this source checkpoint

| Check | Actual result |
|---|---|
| Official Go 1.26.11 archive and dependencies | Installed; official SHA-256 verified; `go mod download` completed |
| Baseline message catalogue | `go test -count=1 -p 1 ./internal/web/messages` passed |
| New form-decoding catalogue | The same focused package command passed after adding the four localized 400/413 entries; all existing catalogue entries were preserved |
| Malformed-form mechanism | Standalone Go standard-library probe passed; this does not execute Circula handlers or persistence |
| Exact form-parser helper | Twelve isolated standard-library cases passed after correcting the multipart fixture; the original failed fixture receipt is preserved |
| Python export reader, property runner, threshold and migration checks | 49 + 4 + 8 + 4 tests passed |
| Node progressive-message and keyboard helper tests | 26 passed, no failures/skips |
| Action pins, repository hygiene, formatting, whitespace and browser syntax | Passed |
| Deterministic traceability generation/check | Passed; 531 IDs, no unknown or duplicate IDs |
| Independent source review | API/service, branding/guards, all three new form fixes, browser scenarios and the shared POST decoder reviewed; review corrections applied |
| New native HTTP baseline | Cancelled during cold compilation with exit 130 after severe memory pressure; zero test events, no assertion failure claimed |
| Queued native API and corrected HTTP runs | Cancelled with exit 130 before execution; no pass claimed |
| Local Chromium | Pinned download returned HTTP 403; installed wrapper had no usable binary; no local browser pass claimed |

The initial recovered head has its own
[hosted run 47020862760](https://github.com/djshellshoxxx/circula/actions/runs/47020862760).
Its results do not qualify a later combined head. The live coordinator records
the final candidate's required checks and separate resulting-main qualification.
Cancelled local stdout/stderr contained no test events; resource interruption is
not evidence that a regression assertion failed or passed.

## Remaining gates and continuation

Finish all applicable final-head hosted jobs, including the added HTTP/browser
regressions, lint/security, complete Linux race tests, target builds,
reproducibility, fuzz and API/load checks. Repair actual failures without changing
the contracts or weakening assertions. Integrate with an expected-head ordinary
merge only after qualification and independent review, then verify actual main's
Linux/Windows/macOS and browser jobs separately.

UX-047 and broader storage qualification remain partial. The Windows-local L9
sync successor, policy-held #83/#85/#86/#94/#107 and all fifteen future modules
are unchanged. Licence, policy, manual screen-reader, external security, release
threshold and publication decisions are not inferred from these checks.
