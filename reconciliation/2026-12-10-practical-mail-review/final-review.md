# Final independent source-report and evidence review

Decision: approve preservation of the bounded source/privacy finding and associated reports. This is not runtime qualification, formal security approval, integration authority or approval to enable mail.

Reviewed complete README.md, source-bindings.json, transport-review.md and transport-source-bindings.json. All four complete byte/hash identities are listed below. Independently read exact practical source head cc8b85bd07a33456a34e985faa6c9550ccce44be; native Git tree is2b43ccb29ffb768562b55fe878d1934e7f00b6b5. Main baseline34d84068dde5e1b831eddbf4f52243cbcb4f46f2. Every14root-binding and10transport-binding entry independently matches full current Git-object bytes, length, SHA256 and Gitblob; overlap is intentional independent coverage, union15source files. No source copied from the dirty working tree was substituted for an object at the pinned head.

## Findings and bounds checked

The primary P2 counterexample is source-supported: ClaimMail(sqlite_mail.go86-117) materializes an entire leased batch including ToAddress; RunOutbox172-193 then sends cached jobs without revalidating row/opt-in/erasure state; committed OperatorClearMailAddress→DeletePersonMail34-38/DeleteMailOfPerson151-156 deletes stored queue/address but not worker values. MarkMailSent120-122 accepts zero-row updates, so success on the earlier deleted row does not stop the next send. There is an admissible ordering in which clear returns while an earlier send is completing, and a distinct later Send begins afterward. The report explicitly excludes recall of already-started SMTP delivery and makes no runtime/wire/deployed/main vulnerability claim.

Existing TestClearAndErasureDeleteQueuedMail537-567 clears/erases before claim, so it does not cover the stale leased-batch interleaving. fakeSender.onSuccess29-43 provides an existing deterministic, network-free proposed seam; no new fixture was written or run. The full-person erasure extension is expressly conditional on erasePersonIfUnused239-288 normal membership preconditions; address clear is the primary concrete counterexample. Transport report was clarified before this final review to spell out that condition too. The report's root MarkMailSent anchor is now120-122. These were report precision changes, not production changes or native reruns.

Repair guidance properly retains foreign source/integration ownership and disabled default; asks for an effective withdrawal/dispatch boundary, acknowledges a naive read/send race and avoids holding a ledger database transaction across SMTP I/O. It preserves TLS/fixed-text privacy/retry/retention/at-least-once semantics and requests scoped normal/race acceptance after a real repair. No present repair/pass/merge/activation is claimed.

Transport source supports certificate-verified TLS before AUTH, fixed SMTP error classes, controlled headers and fixed notice catalogue. No transport-specific confidentiality/header-injection defect was independently established. The post-connect context-cancellation note is carefully a qualification limit, not a reproduced hang, extra send or shutdown violation. Source/comments are not treated as independently authenticated owner policy provenance.

README accurately limits this review to the uncovered optional core OPS029 mail slice rather than all260candidate-differing paths or a count of missing features. Existing main/PR160/MFA evidence stays attached to original source bounds; no evidence transfers to practical. Global/foreground ownership, policy/future holds and formal/platform/security gates remain. Only root's owned read-only claim may be released after preservation; this review grants no merge/queue/PR mutation authority.

## Privacy and execution

Published reports/bindings contain controlled source paths, public Git identities, hashes and source-derived reasoning. No credential, member capture, real address, SMTP transcript, signed URL, DB, SDK/cache, executable or private native output is included. No Go/compiler/application test, SMTP connection/network send, source/product modification, checkout, remote mutation or held activation was performed by this final reviewer. Root must still verify publication sole-parent/tree/actual path set, raw foreign-state preservation, whole remote file readbacks and expected-head normal force=false ref update. No assumption of successful future publication is made here.

## Complete reviewed input inventory

- README.md: 7453B SHA256 f24f13e678c850e10b4490ca1540f2481e9db5d5bf9f78885476850c91e9517a
- source-bindings.json: 3431B SHA256 8897854879f6ed200fce491728a1a4e83c1ea63e7c82e09e83b3013be16d4c14
- transport-review.md: 7066B SHA256 c0b7081743b44bebcb48f07251261bd1d82244916656b3aed437b829f3cdb7fc
- transport-source-bindings.json: 2291B SHA256 9401bcd45a932984025f6d17b7ae9cd7bc182dfd82db55ed05db9ef56e2192d5
