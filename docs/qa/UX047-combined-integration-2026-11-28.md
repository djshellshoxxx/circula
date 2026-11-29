# UX-047 combined integration — 2026-11-28 Pacific

## Scope and provenance

Compose existing platform-notice PR #142 and session-warning PR #143 in the
existing #143 workstream, after the owner explicitly authorized normal merges
of completed existing work. Retain all source history. The initial composition
adds no product behavior. A subsequent bounded change completes the already
documented title-length catalogue gap after shared-file ownership was resolved.

- Starting main: `fc34afbe96da80d4b03690e83037bc01ba4d619f`.
- #142 source: `78e254f4f1b8283c124274e0a6a1ba2b82959a0f`.
- #143 source: `bfbfb79020942394457966c1e72b329e65bb06dd`.
- Shared source base: `3faeed76c41467a75b09bc75e7185a98a92f8219`.

Main was merged into #143, then #142 was merged into that candidate. Product,
test and catalogue changes merged without conflicts. `HANDOFF.md` and
`docs/TODO.md` were resolved as a union, preserving both dated records and adding
an explicit current checkpoint so obsolete ownership and permission notes do
not cause repeated work. The source histories remain ancestors of the candidate.

## Independent source and integration review

Review found no actionable integration blocker in the bounded changes.

The inbox adapter recognizes only the exact known platform-suspension producer
format with its expected kind, title, empty link and absent event-date context.
The producer trims the nonempty reason before storage; the adapter preserves
that reason literally and only substitutes known catalogue category labels.
Unknown, modified and erased records retain stored text. The rendered strings
remain ordinary escaped template data. Neither storage nor API representation
is modified. Existing integration tests exercise real producer/history/API
behavior and the fallback records.

Session warnings use a catalogue-formatted server timestamp with the saved
viewer zone where available. The extension handler loads that preference through
its existing authenticated context. Numeric expiry, scheduling, extension policy
and CSRF handling remain unchanged. JavaScript writes the visible message through
`textContent`; old cached response/page fallbacks remain. Go tests cover stored
preferences, timezone changes and UTC fallback; Node tests cover the literal
message, rescheduling and retained drafts. The #144 member-role implementation
is unchanged by either candidate.

A byte comparison against the original Git blobs verified all five #142,
six #143 and six #144 implementation/test paths are preserved exactly. The
catalogue retains every main entry/value and adds exactly the two #142 entries;
JSON duplicate-key checking passed. No product conflict resolution was needed.

## Executed on the combined checkout

| Check | Observed result |
| --- | --- |
| `node --test scripts/test_app_messages.cjs scripts/test_e2e_kbd.cjs` | 26 passed, zero failures/skips |
| `python3 -m unittest discover -s scripts -p 'test_read_export.py'` | 49 passed |
| `python3 -m unittest discover -s scripts -p 'test_run_qa001.py'` | 4 passed |
| `python3 -m unittest discover -s scripts -p 'test_check_thresholds.py'` | 8 passed |
| `bash scripts/check-action-pins.sh` | Passed |
| `bash scripts/check-hygiene.sh` | Passed, including its four Python regressions |
| Source-byte/catalogue preservation checks | Passed |
| `git diff --check --cached` | Passed |

The coordinator then prepared official checksum-verified Go 1.26.11 and isolated
module/build caches. On initial combined commit `3049383c6b4008112757b0a99237c7a51aed6097`,
the following focused race command passed both packages (messages 1.076s,
web 15.039s):

```sh
go test -race -count=1 -p=1 -timeout=5m \
  -run '^(Test.*Platform.*|Test.*SessionWarning.*|TestProgressiveCatalogueTemplate|TestEveryCatalogueEntryFormats|TestMemberRolesAreSemanticLists)$' \
  ./internal/web/messages ./internal/web
```

These are focused local checks. Full hosted CI, browser qualification and later
actual-main checks remain required; none is inferred from the local results.

## Shared title-length catalogue completion

Local commit `5393c1cd7828783771a8233b556b592c5eddbab4` adds an exact
`Field == "title"` and `Detail == "must be 1 to 120 characters"` mapping to
`validation.detail.title_length`. The identical announcement-title producer
intentionally shares that catalogue wording. Current English, domain/service/API
validation, arbitrary unknown details and normal template escaping are preserved.
This is English catalogue preparation, not a new supported language.

A separate reviewer approved the exact committed four-file delta without source
blockers, after inspecting the real producers, refusal adapter and HTTP fixtures.
The new HTTP cases use actual login, cookies, CSRF, services and SQLite. Both
create and edit reject blank and 121-rune titles with HTTP 422, accessible field
errors, retained escaped values and unchanged stored listings. The known original
boundary investigation was reused. Because English is unchanged, these runtime
checks establish compatibility; direct source review establishes the catalogue
delegation. No new failing-baseline runtime result is claimed.

On that commit the following race command passed 25 named tests with no failures
or skips (messages 1.091s, web 3.740s), including all four real HTTP boundary cases:

```sh
go test -json -race -count=1 -p=1 -timeout=5m \
  -run '^(TestValidationMessages|TestEveryCatalogueEntryFormats|TestListingTitleValidationCatalogueHTTP|TestListingTitleValidationDetailFallbacks|TestValidationCatalogueRendersEscapedFieldDetails|TestFieldCorrections)$' \
  ./internal/web/messages ./internal/web
```

Native gofmt, whitespace, duplicate-key and catalogue-preservation checks passed.
The title change adds exactly one catalogue key and preserves every previous value.
Requirement traceability is regenerated on the final candidate before publication.

## Provider evidence and next step

The coordinator independently verified actual-main run
[46139205212](https://github.com/djshellshoxxx/circula/actions/runs/46139205212)
at starting main above: all nine jobs passed on attempt 1. This completes #144's
prior integration qualification. Source PR runs
[45836478829](https://github.com/djshellshoxxx/circula/actions/runs/45836478829)
and [46099555002](https://github.com/djshellshoxxx/circula/actions/runs/46099555002)
passed their seven applicable jobs, but do not qualify this new combination.

Publish by fast-forwarding the existing #143 branch only after rechecking its
remote head. Obtain all applicable checks on the final combined revision, then
normally merge under the owner's authorization. Verify that main includes both
original heads, reconcile the two existing PRs, and verify actual-main checks.
Record source/tree/run identities and any failures honestly. Preserve the six
existing skips and manual/external/locale limitations; whole UX-047 is incomplete.
Policy-held #83/#85/#86/#94/#107 and all fifteen isolated future modules remain
unchanged. This integration does not select a licence, release, or deployment.
