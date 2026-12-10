# Independent optional-mail transport and privacy review

Exact source: practical candidate `cc8b85bd07a33456a34e985faa6c9550ccce44be`, compared with main `34d84068dde5e1b831eddbf4f52243cbcb4f46f2`. Read-only Git-object review of `internal/mail/{mail.go,catalog.go,mail_test.go,fakesmtp_test.go}`, the related CLI/configuration and documentation, plus an independent challenge of the root's queue-withdrawal finding. Full source byte/hash/Git-blob identities are recorded in `transport-source-bindings.json`.

No Go/compiler/application tests, SMTP connection, fake-server execution, network send, source edit, checkout, policy adoption, activation, product ref, PR mutation or merge was performed. Main lacks these added transport/outbox paths; file absence is not asserted to prove all prior notification behavior absent. Source presence and named tests are not runtime qualification. This is not a formal security approval.

## Transport conclusions

No blocking transport-specific confidentiality/header-injection finding was established in this bounded source review.

- `mail.go:188-235` binds TLS ServerName to configured host, uses TLS 1.2 minimum, and has no InsecureSkipVerify path. Production CLI construction supplies no replacement root pool; the Config.RootCAs field is used by synthetic test servers. Implicit TLS performs HandshakeContext before SMTP. STARTTLS mode refuses a server without the advertised extension and refuses a failed upgrade; final TLSConnectionState must exist before returning a client.
- `mail.go:156-165` calls AUTH only after that encrypted-client path. Username/password pairing is required. Plaintext transport mode is not accepted. Certificate checking and AUTH sequencing are supported by source and existing test intent; neither was executed by this reviewer.
- `mail.go:147-153` validates the recipient and refuses control-bearing subjects/message IDs before dialing. Addresses reject CR/LF/NUL, display-name separators, whitespace and non-ASCII; sender uses the same validation. This is a deliberately restricted grammar, not a proof of complete RFC mailbox validation. The fixed catalogue's subject/body do not interpolate notice kind, member names, balances, amounts, tokens, reasons or member-written text. Unknown kinds use fixed fallback text. PublicBaseURL is operator configuration and remains a trust/input boundary, not member content.
- `mail.go:247-264` bounds bytes read per connection at 1 MiB; `connect` establishes an absolute connection deadline derived from the timeout context. `classify` reduces SMTP replies and generic transport errors to fixed classes, dropping original reply/address/password strings. Authentication/configuration faults remain retriable infrastructure failures; message-stage 5xx except530 is permanent. These source paths avoid returning raw SMTP replies to queue logs.
- Config source defaults mail off, requires TLS mode, validates from/port and requires username/password-file together when enabled. Password loading uses existing secret-file protections. This review does not authenticate the documentation's historical owner-build authorization or authorize enabling delivery.

## P2 privacy/correctness finding independently confirmed from source

The root's queued-mail withdrawal finding is valid as a source control-flow finding, not a runtime reproduction:

1. `sqlite_mail.go:82-117` selects a whole batch and materializes `[]MailJob`, including each `ToAddress` snapshot, then leases those rows.
2. `RunOutbox` later loops through that cached batch (`outbox.go:188-193`) and invokes Sender.Send using the cached recipient. The only pre-send condition is worker-context cancellation; there is no row-existence, current-address, opt-in or erasure revalidation.
3. `OperatorClearMailAddress` calls DeletePersonMail in an update transaction; `sqlite_mail.go:34-38,151-156` deletes both the person's address and all outbox rows. Full-person erasure, when erasePersonIfUnused's normal membership preconditions are met, also removes queued rows/address. Those committed deletes cannot remove already-materialized Go values.
4. With at least two claimed rows, arrange for address clear (or qualifying full-person erasure) to complete while an earlier Send is underway. The later row has not begun delivery when withdrawal completes. Once the earlier send returns successfully, RunOutbox still calls Sender.Send for the deleted later row using its stale recipient. MarkMailSent updates zero deleted rows without treating that as cancellation.

This exceeds the unavoidable inability to recall an already-started SMTP exchange: it permits a later, not-yet-started send after clear/erasure has returned. It conflicts with `docs/ops/mail.md`'s clear-address “stops mail” behavior and the removal of unsent mail, and can reveal an account/notice relationship to a withdrawn or reassigned address even though the message body is generic. P2 severity is appropriate for the isolated, default-off, unmerged implementation; do not label main/deployment vulnerable or claim a tested wire leak.

`TestClearAndErasureDeleteQueuedMail` (`outbox_test.go:537-567`) clears/erases before a worker claims the batch, then checks DB rows. It does not cover the above cached-batch interleaving. A repair should establish a current delivery-authority boundary for each not-yet-started send without holding the ledger's database transaction across SMTP I/O, preserve deletion/retention and at-least-once semantics, and add deterministic fake-sender coverage for clear and erasure after claim/before the later send. This reviewer made no repair or test.

## Qualification note, not a second confirmed security finding

The comment at `mail.go:145` says the entire exchange is bounded by timeout and context. After DialContext (and implicit-TLS HandshakeContext), ordinary net/smtp operations use only the previously set absolute socket deadline; no cancellation callback closes the connection and no ctx check precedes AUTH/MAIL/RCPT/DATA. Early context cancellation therefore is not demonstrably immediate cancellation of an established exchange from this source. The fixed timeout still bounds the connection. Existing listed transport tests cover TLS modes, no STARTTLS, untrusted certificates, classes, injection and input flooding, but do not name cancellation after connection. Qualify this with a deterministic local stall/cancellation scenario before making a prompt-cancellation/shutdown claim. No hang, shutdown violation, extra message or duration was reproduced here.

## Boundaries

The P2 queue finding requires candidate-owner remediation and fresh scoped runtime acceptance before delivery integration/activation. Existing source/integration ownership, SEC026/GOV021/recovery choices and all fifteen future-module holds are untouched. The above review covers the optional core OPS029 slice only, not the whole practical candidate's 260 differing paths, its other policy-sensitive features, all mail behavior, a runtime pass or actual-main/published-combination qualification.
