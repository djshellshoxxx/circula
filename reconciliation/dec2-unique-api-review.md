# Independent unique API branch review — 2026-12-01 Pacific

## Exact source and classification

Reviewed `codex/complete-api-features` at
`005d7585750314887b972e33d85b017d43dc5f2a` against current main
`91905df494392680d8737fd53cf6c31423bc56c3` using connected GitHub reads.
Provider comparison shows three commits ahead and zero behind: regression
`58c707721fb44717554d46fe2236b6eb42319d82`, implementation
`1bbe32876f39db5828154abafcd3afb68658692b`, qualification documentation
`005d7585750314887b972e33d85b017d43dc5f2a`.

This is unique Core membership-precondition work, not an evidence-only branch
or work already integrated in main. It is **unique implementation, qualification
and one contract correction pending**. Absence of a PR does not establish idle
ownership or authorize taking over its author's work. The acceptance note says
PR creation was not confirmed. Root retains fresh open-PR/provider verification.

## Confirmed contract finding

`docs/api/openapi.yaml` now explicitly documents the supported own-member
`POST /admin/members/{id}/remove` alias as accepting an optional body/reason.
The branch's `internal/api/h_admin.go:memberAction` indeed uses
`decodeOptional`, and the service treats own-member removal as voluntary
departure without an administrator removal reason code. However the same
OpenAPI operation still declares `requestBody.required: true`.

Thus a supported bodyless own-member request cannot satisfy the published schema.
The added self-departure HTTP test sends a nonempty reason body and the changed
OpenAPI contract test exercises administrator removal, so neither catches this
specific discrepancy. Correct the schema's body requirement and document/test
the conditional administrator reason-code requirement; add a bodyless
self-departure contract regression. This is a source-confirmed API/schema
consistency finding, not a newly executed HTTP failure. It is small but should
be resolved before claiming complete adapter/OpenAPI alignment.

Exact branch anchors: OpenAPI operation at line 2175, optional-body prose at
2182–2183, and contradictory `requestBody.required: true` at 2203–2204. The
provided-body schemas are the `oneOf` at 2207–2210. Minimal schema correction:
set this operation's requestBody.required to false (or omit that default-false
property), retaining the conditional administrator `reason_code` rule in the
description and service validation. Do not relax administrator validation.
`internal/api/member_revision_test.go:190–205` tests own-member departure but
always supplies a nonempty reason body at line 196. The changed OpenAPI contract
test uses administrator removal of Carol with a reason_code body, not a bodyless
own-member request. Add a normal own-member credential + current If-Match +
Idempotency-Key + no-body case requiring 200 and single replay/audit behavior;
retain a separate bodyless-administrator refusal check for the required code.

## Scoped source assessment

No additional actionable blocker found in the inspected conditional-write mechanism:

- Required If-Match is checked at the API edge, and explicit revisions are
  compared inside the service write unit before membership transition checks.
  The handler maps the service's revision mismatch to 412.
- Wildcards retain explicit existence-only semantics; other authorization,
  role, last-administrator and transition checks remain in service commands.
- The shared revision includes relevant membership data and clones/sorts roles
  without mutating the domain member. Values are JSON encoded before hashing,
  preserving field boundaries.
- Existing web/service entry points retain empty/unconditional expectations.
  Status-update responses fetch the changed member inside the same write unit.
- The own-member removal alias remains available after the documented
  intermediate 403 regression. Ordinary replay flows run before the handler;
  its existing process-retention/restart limitations are documented.
- The added tests cover missing/stale/weak/listed ETags, exact replay, five
  intervening edits, wildcard controls and status-changing races. They retain
  the real SQLite store underneath a controlled read-boundary wrapper.
- A possible new ScopeRead restriction was investigated and ruled out as a
  branch regression: existing network resolution already calls MyMemberships,
  which requires ScopeRead. No speculative finding is raised for it.

This is a bounded code review, not exhaustive formal approval, a guarantee of
absence of bugs, or runtime execution. It does not address held reviewer-recovery,
SEC-026/GOV-021 or future-module policies.

## Evidence provenance and remaining acceptance

Read the branch QA report, plan, client migration guide, final qualification
receipt, API/service diffs and relevant existing auth/idempotency code. The
receipt's 3,617 accepted named passes, 16 skips, focused Linux race results,
build/vet and traceability are **author-reported local results**. They were not
rerun or independently recounted from compressed execution logs here. The
receipt honestly retains the original full-command exit1 and subsequent complete
service-package rerun; it is not one uninterrupted green run. Its local commands
use `-buildvcs=false`, which does not meet the current owner's requested checkout/
VCS-binding practice for future work. Do not silently rewrite that historical
evidence; future execution should establish GOMOD/GIT_DIR/GIT_WORK_TREE binding.

Remaining: coordinate with source owner and canonical integration owner, repair
the schema/test inconsistency, verify exact final source/checked-in evidence,
confirm/create an appropriate existing destination PR, obtain required
published-head CI and independent final review, then serial qualified integration
and resulting-main/native checks. No merge readiness is inferred from ahead
counts or reported local tests.

I executed no Go/browser/HTTP/stress tests or heavy builds, made no product/GitHub
mutation and inspected no future-module source. Only this local review file was
written. Canonical integration ownership remains unchanged.
