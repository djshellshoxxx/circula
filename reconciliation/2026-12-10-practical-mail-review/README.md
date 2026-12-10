# Practical optional mail: independent privacy review

## Finding P2 — withdrawal does not cancel later messages in an already claimed batch

Source-confirmed control-flow defect on the separately owned, unmerged practical candidate cc8b85bd07a33456a34e985faa6c9550ccce44be, tree2b43ccb29ffb768562b55fe878d1934e7f00b6b5. This review ran NO Go/compiler/application test, SMTP connection, native simulation or policy/future-module activation. It does not claim runtime reproduction, deployed exposure or a main-branch defect.

The documented operator contract says clear-address stops mail and deletes unsent queued mail (docs/ops/mail.md setup step3; internal/repository/iface_mail.go DeletePersonMail contract; internal/service/outbox.go:333). The erasure cleanup also deletes the address and queue when the person is fully erased (erasure.go:239-288). These database deletions do not revoke the worker's copied batch.

Source chain:
1. internal/store/sqlite_mail.go:86-102 ClaimMail loads each pending row into []MailJob, including PersonID and ToAddress. It leases/counts every selected row before returning; the database update transaction then finishes.
2. internal/service/outbox.go:172-180 stores the entire batch in jobs. The later loop:188-193 checks only context cancellation and sends the cached ToAddress; it never re-reads queue-row existence, the person's address/opt-in or erasure state.
3. OperatorClearMailAddress:334-348 calls DeletePersonMail. sqlite_mail.go:34-38 deletes person_mail and delegates DeleteMailOfPerson:151-156, which removes every outbox row for that person. Neither can remove jobs already copied into the worker.
4. MarkMailSent:sqlite_mail.go:120-122 updates by id without requiring an affected row. After a row was deleted, this write can succeed with zero affected rows, so the worker continues.

Concrete admissible ordering (source reasoning, NOT executed):
- At least two due rows for the opted-in person are claimed in one batch.
- The first send is underway, or its fake sender onSuccess callback runs. Clear-address completes successfully and deletes the address and all queue rows before the second Send has begun.
- The existing worker subsequently invokes Send for that second cached job and uses the withdrawn address despite no remaining queue/opt-in row.
- Full-person erasure reaching DeletePersonMail has the same stale-batch mechanism; erasure is conditional on no other live membership, as its helper states. Per-member erasure also deletes its queue rows, with the corresponding stale-job concern; this review's concrete counterexample is address clearing.

This is distinct from recalling a message already handed to SMTP. The reported message is the later batch item whose Send starts after clearing has returned. The maximum default batch is20, and options cap it at100; no unbounded-send claim. Fixed catalogue bodies reduce content sensitivity but still disclose notice type/account activity to an address after withdrawal. TLS does not correct recipient eligibility.

Existing coverage TestClearAndErasureDeleteQueuedMail (outbox_test.go:537-567) clears/deletes before any RunOutbox claim. It verifies database deletion, not this claimed-batch interleaving. The existing fakeSender.onSuccess callback (outbox_test.go:31-43) offers a deterministic, network-free regression seam. No test was added to the owned candidate or executed here.

## Repair and acceptance for the existing source owner

Preserve the disabled default, TLS requirement, fixed-text bodies, at-least-once/stable Message-ID semantics, database/ledger isolation, failure backoff and retention. Add a deterministic fixture with at least two jobs: clear the address once from the first fake send's completion callback, then assert no second send invocation, absent address/queue and no extra delivery count. Keep the already-started first send distinction explicit. Include the equivalent full-person erasure case where its normal preconditions are met, without bypassing erasure/departure policy.

Repair must establish an effective withdrawal/dispatch boundary for not-yet-started sends, rather than rely solely on deletion of persisted queue rows. A mere pre-send read without coordination leaves a smaller check/send race; review its synchronization/linearization contract. Do not hold a ledger/database write transaction across remote SMTP I/O. Apply through the existing practical/source owner after fresh guards; this reviewer has no source or integration ownership. No new permission question is needed for ordinary qualified engineering, but foreign ownership/holds must remain intact.

Then qualify exact changed source with focused normal/race synthetic tests, existing outbox retry/lease/cleanup/privacy tests and required combination gates; independent review and publication binding still required. Nothing is fixed, runtime-qualified, merged, enabled or deployed by this source-only review.

## Independent transport lane

A separate reviewer inspected internal/mail transport/catalogue and relevant configuration/tests on the exact same head, then independently challenged the withdrawal finding. It confirmed the cached-batch path and pre-claim-only coverage. Its report records no concrete introduced TLS/auth/header/transport-secret leak in the inspected paths, with bounded source-only coverage. Any cancellation coverage recommendation is not a demonstrated product defect or new runtime evidence.

## Source, census and ownership bounds

Main34d84068dde5e1b831eddbf4f52243cbcb4f46f2 does not contain these internal/mail, service/outbox, CLI mail, repository mail or migration0030 paths. This proves this source slice is unique to the candidate relative to main, not that every differing path is a missing feature. The whole candidate differs in260 paths from main; this review covers only the optional OPS029 mail slice, not that entire combination. The merge base is9c1f26bfd2f2fc4017961085da120029f35b0f20. The branch's own documentation says mail-enabled=false and claims an owner build instruction; source/comments are not independently authenticated owner provenance or approval to activate anything.

Remote census193 heads via100+93+0 pages, sixopenPR160/156/154/107/85/83, main and PR heads unchanged at discovery. Historical29 semantic dispositions/unavailable anchors remain uncertain. Completed MFA qualification039ee5569bb273b337a5c347eba1a9b4a728199b and PR160 review873165b8f3a7274ba37487b007dd3ca99c454034 are reused, not rerun. Main/PR160 previously verified9success remains bounded to those existing heads; no fresh candidate/runtime/combined-main approval is assigned to practical.

Canonical global owner still ACTIVE/workers_finished=false; issue157 foreground/source/L9/qualification workers unreconciled. No age/emptyCI/new-invocation takeover. Only the current independent review record is released after preservation. No product edits/refs/PRstates/closures/merges/workflows/triggers/ref deletion; qualified dirty MFA checkout preserved. Protection remains UNKNOWN from prior403. SEC026/GOV021/recovery/closure-policy/fifteen future activation holds, UX047 partial and external/manual/formal/native gates remain. No standard e2e/globalsetupstep12 or held feature ran.

This is a new source finding in an uncovered branch slice, not a repeat of the completed main MFA or PR160 proofs. Continue only suitable idle/nonconflicting work; whole Core/integration remains unfinished.

