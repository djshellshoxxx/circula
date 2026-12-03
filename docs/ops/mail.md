# Notice e-mail (OPS-029)

In-app notices are always stored and shown. E-mail is an optional extra, built on the Go standard library (`net/smtp`)
only, and **off by default**. The owner ordered the build on 2026-12-03 (DEC-009 is not changed by it).

## What it does

- Each in-app notice can also be queued for e-mail. The queue row is written in the **same database transaction** as the
  notice, only when `mail-enabled=true` and the member's person has an address on file (the address is the opt-in).
- Queueing is best effort. If it fails, the trade, posting or other change still commits (OPS-029: mail must not block a
  ledger change); the in-app notice is the record.
- A worker (`mail` job, every `mail-interval`) claims a bounded batch (20 rows), sends each over SMTP outside any
  database transaction and marks it sent.
- The mail says only that something happened, from a fixed catalogue of texts keyed by notice kind
  (`internal/mail/catalog.go`), plus a link to the sign-in page. It never contains a balance, amount, name, token,
  reason or any text a member wrote. The queue itself stores no text at all, only the kind.

## Security properties

- TLS is required. `mail-tls=starttls` upgrades the connection and **refuses a server that does not offer STARTTLS**
  before any credential or message is sent; `mail-tls=tls` uses implicit TLS. There is no plaintext mode.
- Certificates are verified against the system roots (TLS 1.2 or newer, host name checked). There is no option to skip
  verification. A server with a private CA needs that CA in the system trust store.
- `AUTH` is sent only after TLS. The password comes from `mail-password-file` only (a `0600` file; never a flag, an
  environment variable or a file key) and is never logged or printed (`serve -check-config` shows `<set>`).
- Addresses must be plain `local@domain` values. CR, LF, NUL, display names, angle brackets, commas and spaces are
  refused, and subject lines are fixed text, so header injection is not possible.
- Errors are recorded as a fixed class (`connect`, `tls`, `starttls-unsupported`, `auth`, `temporary`, `permanent`,
  `protocol`), never the server's reply text or an address.

## Delivery guarantees

- **At least once.** A row is leased for 15 minutes, sent, then marked sent. If the process dies between the send and the
  mark, the lease expires and the mail is sent again. Every send of a row carries the same `Message-ID`
  (`<circula.<id>@<domain of mail-from>>`), so a receiving system can drop the duplicate. Exactly-once delivery is not
  claimed.
- **Retries.** A temporary failure (4xx, network error mid-message) is rescheduled with exponential backoff (1 minute
  doubling, capped at 6 hours) with random jitter between 50% and 100% of the delay.
- **Server or settings faults are never charged to a mail.** Cannot connect, TLS failure, STARTTLS not offered, login
  rejected, a refused greeting, a 5xx to `MAIL FROM` and any `530` are class `connect`, `tls`, `starttls-unsupported`,
  `auth` or `config`. The pass stops, every unsent row is released without using an attempt, and the whole worker backs
  off (same curve) before the next pass. Mail waits until the fault is fixed.
- **Dead letters.** Only a 5xx to `RCPT` or `DATA` (the receiver refused this message) is permanent and marks the row
  `dead`, as does the 12th failed attempt. Rows still pending after 14 days are marked `dead` with class `expired` by
  the purge job. Dead rows are kept 90 days, logged at error level, counted in
  `circula_notice_mail_total{event="dead"}` and shown by `circula mail status`. The in-app notice is unaffected. Sent rows
  are deleted after 7 days. Purge and expiry run even when mail is switched off.
- A server may send at most 1 MiB per connection; more is treated as a protocol failure.

## Setting it up

1. Create the password file (`chmod 600`), then set the keys of [configuration.md](configuration.md#settings):

   ```json
   {
     "mail-enabled": true,
     "mail-host": "smtp.example.org",
     "mail-tls": "starttls",
     "mail-username": "circula",
     "mail-password-file": "/etc/circula/mail-password",
     "mail-from": "circula@example.org"
   }
   ```

2. Check with `circula serve -check-config`, then restart.
3. Record an address for a person who asked to be notified:
   `circula mail set-address -login <login> -address <address>`. `circula mail clear-address -login <login>` stops mail
   and deletes that person's unsent queued mail. (A self-service form is not built.)
4. `circula mail status` prints `pending`, `sent` and `dead` counts and no addresses; it only reads, so it also works while `serve` is running.

## Operating it

- Alert on `increase(circula_notice_mail_total{event="dead"}[1h]) > 0`. Read the log line for the class: `auth` or `tls`
  means a settings or certificate fault; `permanent` means the receiver refused that address or message.
- A mail outage does not stop trading. Notices queue and go out when the server returns, or are dead-lettered after about
  a day of failures.
- Queue rows are not exported.

## Personal data and erasure

`person_mail.address` and `mail_outbox.to_address` are listed in
[personal-data-inventory.md](../security/personal-data-inventory.md). Anonymising a member deletes their queue rows;
erasing the person also deletes the address and all their queue rows. Backups taken earlier keep the old values until
backup retention ends.
