-- 0030_mail_outbox: e-mail delivery of notices through a durable queue
-- (OPS-029). Additive only. Mail is off unless the operator enables it; the
-- tables stay empty until then.
--
-- person_mail holds the address a person asked to be notified at. A row is the
-- opt-in: no row, no mail. An address is personal data (SEC-014).
CREATE TABLE person_mail (
  person_id  TEXT PRIMARY KEY REFERENCES persons(id),
  address    TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

-- mail_outbox is the queue. A row is written in the same transaction as the
-- in-app notice it announces and holds no message text: the subject and body
-- are rendered from the fixed catalogue by kind when the mail is sent.
-- to_address is a snapshot of the address at enqueue time.
CREATE TABLE mail_outbox (
  id              TEXT PRIMARY KEY,
  network_id      TEXT NOT NULL,
  member_id       TEXT NOT NULL,
  person_id       TEXT NOT NULL,
  notification_id TEXT NOT NULL UNIQUE,
  kind            TEXT NOT NULL,
  to_address      TEXT NOT NULL,
  message_id      TEXT NOT NULL,            -- local part of the Message-ID header; stable across retries
  state           TEXT NOT NULL CHECK (state IN ('pending','sent','dead')),
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at INTEGER NOT NULL,
  lease_until     INTEGER NOT NULL DEFAULT 0,
  last_error      TEXT NOT NULL DEFAULT '', -- fixed class vocabulary, never server text
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL
);
CREATE INDEX mail_outbox_due ON mail_outbox(state, next_attempt_at);
CREATE INDEX mail_outbox_person ON mail_outbox(person_id);
CREATE INDEX mail_outbox_member ON mail_outbox(network_id, member_id);
