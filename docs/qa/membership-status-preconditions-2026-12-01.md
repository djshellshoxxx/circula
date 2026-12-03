# Membership status conflict protection

Source baseline: 91905df494392680d8737fd53cf6c31423bc56c3. Regression checkpoint: 58c7077. This source slice implements audit GAP-01 and API-026/API-027 for approve, deny, suspend, reinstate and remove.

Member detail reads expose a strong ETag for the authorized view. Status actions require If-Match, and the service compares explicit revisions inside the write transaction before applying status rules. Wildcards retain existence semantics. Existing authorization, role/MFA checks, last-administrator rules, voluntary departure, service/web entry points and idempotent replay are preserved. No migration or ledger-rule change is included.

The independent reviewer found one intermediate compatibility regression: requiring admin authority for every removal also blocked the explicitly supported own-member departure alias. A new HTTP regression reproduced 403 versus 200, and the corrected alias retains the atomic revision check and exactly-once replay.

## Execution evidence

The [focused receipt and compressed logs](evidence/member-preconditions-2026-12-01/focused-evidence.json) preserve the command arguments, outcomes and hashes.

- Native Windows Go 1.26.11 baseline: three existing top-level tests passed; all five missing-header cases failed 200 versus 428 and member reads lacked ETags.
- Readable-ETag intermediate: all five explicit concurrent-edit cases failed 200 versus 412, while wildcard controls passed. All five status-changing races failed the expected 412 contract.
- Corrected focused Linux Go 1.26.11 run with -race: five top-level groups, 35 named passes (26 leaf cases), zero failures/skips; package 227.784s.
- Final-source native API suite passed 164.491s, CLI/operations 164.078s, adapter/OpenAPI contract 27.730s. The self-departure test passed as part of the API suite.
- The broader native run found one old identifier HTTP fixture missing the now-required If-Match header. Its intended malformed-removal-matter check received 428 instead of 422. The fixture now supplies a wildcard; the entire service package passed on rerun (1,283 named passes, five skips, zero failures; 341.147s). Across all native packages the accepted final results are 3617 named passes, 16 skips and zero failures. The [final receipt](evidence/member-preconditions-2026-12-01/final-qualification.json) preserves both commands and the original full-command exit1; this is not represented as a single uninterrupted green run.
- Service build, executable version smoke and go vet passed. Changed Go files are gofmt-clean; unchanged checkout files have Windows line endings, so no clean whole-working-tree gofmt claim is made.

No stable-input recorder was used. These are command logs and reviewed source evidence, not a release qualification. Exact published-head CI and resulting-main checks remain separate. The PR creation connector opened a submission form; creation has not been confirmed.

The [client migration guide](../api/membership-status-updates.md) and OpenAPI document describe the required headers and retry behavior. Durable export replay, dispute-linked adjustments and admin token scopes remain follow-on work. All future modules and release/manual/external qualification remain outside this slice.

The implementation is published at source commit 1bbe32876f39db5828154abafcd3afb68658692b. Remaining qualification is exact published-head CI (including lint/vulnerability and hosted platform/browser gates as applicable), then ordinary reviewed integration and resulting-main checks.
