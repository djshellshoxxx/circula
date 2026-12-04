# Independent source review — listing creation membership

Claim: `25bf24aaef549863d00a43e7d873da1a3d8996d9`.
Reviewer: `listing_source_review`; 2026-12-04 UTC.
Decision: **APPROVE bounded source for the planned native qualification. No blocking finding.** This is source inspection, not an observed execution result, integration approval, or whole-Core completion.

## Exact source identity and preservation

Independently read the writer source, `implementation/writer-manifest.json`, `implementation/listing-create.patch`, and `review/listing-create-writer-review.md`, plus the actual prerequisite source below.

The authoritative baseline checkout is `/home/agent/circula-readonly-trade-proposal-20261203/checkout`. Read-only Git queries confirm HEAD `15733e653554c9d189a1055d4699c44a05ab1b01` and HEAD tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, distinct from the private31 application tree `7c898c4131deb486b6374ac14bb32b41dfdae8fc`. Actual baseline `internal/web/h_home.go` hashes to blob `c2e7ef702284caa2a9100f08f6b06fa0e199bf5b`, matching that exact path in private31; the new test path is absent from private31. The dependency files inspected (fixtures, schema/migrations, templates/catalogue, session/middleware/render/refusal, relevant services/store/policy) have no worktree diff against private31.

Writer file SHA-256 values independently match the manifest:

- `h_home.go`: `2534a5709d6265a8fe08cea8e7f948e4246ad58e93e634a4a989225326a25b6f`.
- `readonly_listing_create_test.go`: `1501f4e4748501dde713f637ea42700f16922b6560015108e7499f2663d0c0b0`.
- `listing-create.patch`: `19194c7a8660d35fa1a2a5e25076ab7f0e9811d844af220999e4a4c55330ffc5`.

Read-only object comparisons independently establish that private31→RED `b891ea4fed375f87c08261724b6ae14932540b80` adds only the focused test; RED→GREEN `157e3aa490f6139feca354d86cbb48b8203d4454` changes only `h_home.go`; private31→GREEN has exactly those two paths. GREEN blobs `fd73f99c59882ce6f743287c3287a6db6631086e` and `1236c4de2c8cfd349f0e001e6cac89bed1f29f94` match the actual writer files. Thus all unrelated prior31 tree entries remain exact, including prior tests/templates/catalogue and older listing validation behavior.

## Production behavior

Actual production diff is precisely eight added lines: the existing `!c.isActive()` / `s.fail(... domain.ErrForbidden)` / return idiom at the beginning of `listingForm` and `listingCreate`. The POST guard precedes handler form extraction, minor-unit price parsing, and any listing-form redisplay. Existing middleware still processes Origin, form decoding, and CSRF before the handler. The change does not alter middleware, routes, services, domain, API, edits, network freeze policy, or templates.

`netH` reloads `GetNetworkAccess` for every authenticated request and passes suspended/departed memberships to the handler. `isActive` checks membership status, not network freeze. Active frozen GET therefore continues to render the form and existing freeze notice. Pending membership handling remains upstream in `netH`.

Existing service `CreateListing` already calls `requireActive` before idempotency consumption/listing insertion/audit. Consequently this is an HTTP presentation/validation-order gap: baseline inactive GET renders200 and malformed-price POST redisplays422, while valid-price POST already refuses403. It is not evidence of a baseline creation authorization bypass. Existing edit GET maps failed GetListing to404; edit POST returns403 from GetListing before price parsing. Neither edit handler is changed.

## Test and fixture assumptions

Read the actual web `helpers_test.go`, `testutil/testutil.go`, default policy, membership/departure services, listing services/reads, session/CSRF/middleware, render/refusal code, listing templates, English messages, initial schema and notification migration, and actual `ReservedOutgoing` query.

`newWorld` creates an active two-decimal network, active Alice/Bob plus founder admin, real temporary SQLite store, controlled clock, HTTP server, and cookie jar. The fixture listing is valid with optional empty description/price. Suspend/restore arguments match current signatures; final departure identifies Alice herself, so no administrator removal reason code is required. With zero balance/no trades, neither departure blockers nor settlement creates an unrelated fixture failure.

The same browser remains authenticated through active→suspended→restored→departed; membership transitions do not rotate the session/CSRF binding. The cached create form is obtained after login and never used for a successful create. Each active/restored successful create uses its own fresh GET form; random form idempotency keys do not collide with deterministic service fixture keys. Cached edit has CSRF but deliberately no template idempotency input. All POST helpers send the actual cached CSRF/optional idem and exact same-origin Origin, and follow real redirects. A final redirect URL records the path only, so `/listings?mine=1` correctly compares as `/listings`.

Template assertions match current literal form markup, offer/request radio attributes, title/description/price controls, Publish listing button, and generated CSRF/idem inputs. Generic forbidden/not-found sentences contain no escaping-sensitive punctuation, so raw response-body matching is valid. The forbidden sentence differs from the CSRF403 page, preventing CSRF rejection from satisfying membership assertions. The frozen notice substring matches current catalogue output. SQL row fields, scan destination nullability/types, and integer125 minor-unit expectation match schema and default decimals. Helpers/types do not conflict with existing package names.

The four predicted baseline failed leaves are supported by source:

| Leaf suffix under TestReadonlyMembershipListingCreateHTTP | Baseline | Required | Marker |
|---|---:|---:|---|
| suspended/direct_get | 200 | 403 | RL_CREATE_GET_MEMBERSHIP |
| suspended/stale_malformed_price | 422 | 403 | RL_CREATE_POST_PRICE_MEMBERSHIP |
| departed/direct_get | 200 | 403 | RL_CREATE_GET_MEMBERSHIP |
| departed/stale_malformed_price | 422 | 403 | RL_CREATE_POST_PRICE_MEMBERSHIP |

Each combines status/body/form checks in one assertion, predicting exactly one marker per failed leaf (two of each marker), plus ordinary stage/parent failure propagation. Valid stale POST403, edit404/403, active/restored form/create controls, frozen GET200 and snapshots should pass in both RED and GREEN. This prediction is not runtime evidence.

## Snapshot/privacy bounds

Every query is parameterized and scoped by the fixture network ID, including correlated count/reservation subqueries. Listing rows include every nonconstant schema field, ordered by ID; network_id is fixed by the query. Nullable listing price and system-account member ID use sql.NullInt64/sql.NullString. Money, timestamps, ledger sequence and counts stay integer. Reservation expression agrees with actual outgoing-reservation semantics: own payer-created, proposed, unexpired trade only. System accounts correctly aggregate zero. Cursor scan/error/close paths are handled.

Snapshots occur after legitimate membership commands, before the read/refusal group; successful creates are outside those equality intervals. They compare all captured listing/account values and ledger/event/command counts; positive create controls require one additional listing with exact values and unchanged captured ledger/account values. This does not assert whole-database immutability: session rows, other tenants, membership/roles, uncaptured tables and row-content changes in count-only tables are outside the oracle. The fixture has no populated transaction/reservation history; the test checks that none appears rather than qualifying populated-history behavior.

New assertion/request/snapshot failures use fixed markers, without printing bodies, tokens, cookies, SQL errors, or captured state. Existing shared `newWorld`/testutil fixture setup can still report its own initialization errors; this review does not claim those unchanged shared helpers were rewritten or made universally bodyless.

## Execution boundary

No Go command, tests, builds, formatter, browser, native application, remote operation or publication was performed by this reviewer. Read-only file/Git/hash inspection and this owned report were the only actions. Root retains the serial native RED→GREEN/race/format/vet lane and publisher role. Any unexpected diagnostic must be reviewed as new evidence rather than accepting the source prediction as an observed result.
