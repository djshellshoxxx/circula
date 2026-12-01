# Membership conflict protection

Owner authorization: complete unfinished Circula features and make implementation decisions (2026-12-01). This bounded slice closes audit GAP-01 and API-026/027 membership-status requirements.

Design: reuse GET /members/{id} for a readable strong ETag. Share the revision calculation with service commands; compare inside the write transaction for approve, deny, suspend, reinstate and remove. Preserve unconditional existing web/service entry points, role policy, idempotent replay and wildcard existence semantics. No migration or ledger-rule changes.

- [x] Reproduce missing-precondition and concurrent-edit failures using real SQLite HTTP tests.
- [x] Add membership revisions and conditional service inputs; enforce API If-Match.
- [x] Update callers/tests and API/OpenAPI contract descriptions.
- [x] Verify focused and broader tests, build, vet, traceability and review.

Follow-on backlog: durable export request/result lifecycle (GAP-02), dispute-linked adjustment remedy with dual approval (GAP-03), admin token scope and authorization intersection (GAP-04). Isolated future modules and existing manual/external qualification remain separate work.

Source acceptance: 2026-12-01. Native Go 1.26.11 reproduced all five missing-header failures and ten explicit/status-changing race failures; the first corrected focused run passed 25 leaf cases (34 named pass events). Independent review identified the supported self-departure alias; its 403 regression was reproduced and corrected while retaining the atomic revision check. Focused Linux race qualification passed. All native packages have passing results after a complete service-package rerun corrected one legacy HTTP fixture; the two-command receipt records 3617 named passes, 16 skips and zero accepted failures. Build, vet, traceability and independent source review passed. Hosted CI and main integration remain pending.
