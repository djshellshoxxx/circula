# Membership conflict protection

Owner authorization: complete unfinished Circula features and make implementation decisions (2026-12-01). This bounded slice closes audit GAP-01 and API-026/027 membership-status requirements.

Design: reuse GET /members/{id} for a readable strong ETag. Share the revision calculation with service commands; compare inside the write transaction for approve, deny, suspend, reinstate and remove. Preserve unconditional existing web/service entry points, role policy, idempotent replay and wildcard existence semantics. No migration or ledger-rule changes.

- [ ] Reproduce missing-precondition and concurrent-edit failures using real SQLite HTTP tests.
- [ ] Add membership revisions and conditional service inputs; enforce API If-Match.
- [ ] Update callers/tests and API/OpenAPI contract descriptions.
- [ ] Verify focused and broader tests, build, vet, traceability and review.

Follow-on backlog: durable export request/result lifecycle (GAP-02), dispute-linked adjustment remedy with dual approval (GAP-03), admin token scope and authorization intersection (GAP-04). Isolated future modules and existing manual/external qualification remain separate work.
