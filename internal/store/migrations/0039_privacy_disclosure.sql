-- 0039_privacy_disclosure: selective disclosure audit log, forward-secret
-- encrypted ephemeral messages with optional expiration, and retention
-- enforcement run history. Forward-only, additive.
-- All timestamps are UTC Unix milliseconds (INTEGER).

-- 1. Append-only metadata-minimal audit log for selective disclosure bundles.
-- Stores ZERO raw field values, ZERO salts, and ZERO personal data.
CREATE TABLE disclosure_audit_log (
  id                    TEXT PRIMARY KEY,
  network_id            TEXT NOT NULL REFERENCES networks(id),
  purpose               TEXT NOT NULL CHECK (purpose <> ''),
  audience              TEXT NOT NULL CHECK (audience <> ''),
  subject_pseudonym     TEXT NOT NULL CHECK (subject_pseudonym <> ''),
  bundle_root_hex       TEXT NOT NULL CHECK (length(bundle_root_hex) = 64),
  disclosed_field_count INTEGER NOT NULL CHECK (disclosed_field_count >= 0),
  issuer_id             TEXT NOT NULL CHECK (issuer_id <> ''),
  delayed_until         INTEGER NOT NULL DEFAULT 0 CHECK (delayed_until >= 0),
  created_at            INTEGER NOT NULL CHECK (created_at >= 0)
);
CREATE INDEX disclosure_audit_log_net_time ON disclosure_audit_log(network_id, created_at, id);

CREATE TRIGGER disclosure_audit_log_no_update BEFORE UPDATE ON disclosure_audit_log
BEGIN SELECT RAISE(ABORT, 'disclosure_audit_log is append-only'); END;

CREATE TRIGGER disclosure_audit_log_no_delete BEFORE DELETE ON disclosure_audit_log
BEGIN SELECT RAISE(ABORT, 'disclosure_audit_log is append-only'); END;

-- 2. Forward-secret encrypted ephemeral member communications.
-- Ciphertext only (X25519 ephemeral ECDH + HKDF-SHA256 + AES-256-GCM); no
-- plaintext is stored. Expired records are purged deterministically.
CREATE TABLE encrypted_ephemeral_messages (
  id                  TEXT PRIMARY KEY,
  network_id          TEXT NOT NULL REFERENCES networks(id),
  sender_member_id    TEXT NOT NULL REFERENCES members(id),
  recipient_member_id TEXT NOT NULL REFERENCES members(id),
  ephemeral_pub_hex   TEXT NOT NULL CHECK (length(ephemeral_pub_hex) = 64),
  nonce_hex           TEXT NOT NULL CHECK (length(nonce_hex) = 24),
  ciphertext_b64      TEXT NOT NULL CHECK (ciphertext_b64 <> ''),
  aad_hash_hex        TEXT NOT NULL CHECK (length(aad_hash_hex) = 64),
  expires_at          INTEGER NOT NULL DEFAULT 0 CHECK (expires_at >= 0),
  created_at          INTEGER NOT NULL CHECK (created_at >= 0),
  CHECK (sender_member_id <> recipient_member_id)
);
CREATE INDEX encrypted_ephemeral_messages_recipient ON encrypted_ephemeral_messages(network_id, recipient_member_id, created_at);
CREATE INDEX encrypted_ephemeral_messages_expiry ON encrypted_ephemeral_messages(expires_at) WHERE expires_at > 0;

-- 3. Append-only retention enforcement run history (privacy-preserving counts only).
CREATE TABLE retention_enforcement_runs (
  id             TEXT PRIMARY KEY,
  network_id     TEXT NOT NULL DEFAULT '',
  data_class     TEXT NOT NULL CHECK (data_class <> ''),
  retention_days INTEGER NOT NULL CHECK (retention_days > 0),
  cutoff_at      INTEGER NOT NULL CHECK (cutoff_at >= 0),
  records_pruned INTEGER NOT NULL CHECK (records_pruned >= 0),
  dry_run        INTEGER NOT NULL DEFAULT 0 CHECK (dry_run IN (0, 1)),
  operator_label TEXT NOT NULL CHECK (operator_label <> ''),
  ran_at         INTEGER NOT NULL CHECK (ran_at >= 0)
);
CREATE INDEX retention_enforcement_runs_time ON retention_enforcement_runs(ran_at, id);

CREATE TRIGGER retention_enforcement_runs_no_update BEFORE UPDATE ON retention_enforcement_runs
BEGIN SELECT RAISE(ABORT, 'retention_enforcement_runs is append-only'); END;

CREATE TRIGGER retention_enforcement_runs_no_delete BEFORE DELETE ON retention_enforcement_runs
BEGIN SELECT RAISE(ABORT, 'retention_enforcement_runs is append-only'); END;
