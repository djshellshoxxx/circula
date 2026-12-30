-- 0040_recovery_quorum: cryptographic M-of-N (default 2-of-3) operator signing
-- keys and distributed recovery authorization ceremonies. Forward-only, additive.
-- All timestamps are UTC Unix milliseconds (INTEGER).

-- 1. Registered strict RFC 8032 Ed25519 operator public keys with rotation & revocation.
CREATE TABLE operator_signing_keys (
  id              TEXT PRIMARY KEY,
  operator_label  TEXT NOT NULL CHECK (operator_label <> ''),
  pubkey_hex      TEXT NOT NULL UNIQUE CHECK (length(pubkey_hex) = 64),
  status          TEXT NOT NULL CHECK (status IN ('active', 'revoked')),
  registered_at   INTEGER NOT NULL CHECK (registered_at >= 0),
  revoked_at      INTEGER,
  revoked_reason  TEXT NOT NULL DEFAULT '',
  rotated_from_id TEXT NOT NULL DEFAULT '',
  CHECK ((status = 'active' AND revoked_at IS NULL AND revoked_reason = '')
      OR (status = 'revoked' AND revoked_at IS NOT NULL AND revoked_reason <> ''))
);
CREATE INDEX operator_signing_keys_label ON operator_signing_keys(operator_label, status);

CREATE TRIGGER operator_signing_keys_no_delete BEFORE DELETE ON operator_signing_keys
BEGIN SELECT RAISE(ABORT, 'operator_signing_keys are append-only'); END;

CREATE TRIGGER operator_signing_keys_revoke_only BEFORE UPDATE ON operator_signing_keys
WHEN NEW.id <> OLD.id OR NEW.operator_label <> OLD.operator_label
  OR NEW.pubkey_hex <> OLD.pubkey_hex OR NEW.registered_at <> OLD.registered_at
  OR NEW.rotated_from_id <> OLD.rotated_from_id
  OR OLD.status <> 'active' OR NEW.status <> 'revoked'
BEGIN SELECT RAISE(ABORT, 'operator signing keys can only transition active -> revoked once'); END;

-- 2. Distributed M-of-N recovery authorization ceremonies (default 2-of-3).
CREATE TABLE recovery_ceremonies (
  id                       TEXT PRIMARY KEY,
  operation                TEXT NOT NULL CHECK (operation IN ('backup_restore', 'operator_key_rotate', 'operator_key_revoke', 'tamper_recovery', 'rollback_override')),
  backup_sha256            TEXT NOT NULL DEFAULT '',
  target_db_id             TEXT NOT NULL CHECK (target_db_id <> ''),
  expected_checkpoint_root TEXT NOT NULL DEFAULT '',
  required_quorum          INTEGER NOT NULL DEFAULT 2 CHECK (required_quorum >= 2),
  nonce_hex                TEXT NOT NULL UNIQUE CHECK (length(nonce_hex) = 32),
  status                   TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'executed', 'cancelled', 'expired')),
  reason                   TEXT NOT NULL CHECK (reason <> ''),
  proposed_by              TEXT NOT NULL CHECK (proposed_by <> ''),
  created_at               INTEGER NOT NULL CHECK (created_at >= 0),
  expires_at               INTEGER NOT NULL CHECK (expires_at > created_at),
  executed_at              INTEGER,
  executed_by              TEXT NOT NULL DEFAULT ''
);
CREATE INDEX recovery_ceremonies_status ON recovery_ceremonies(status, created_at);

CREATE TRIGGER recovery_ceremonies_no_delete BEFORE DELETE ON recovery_ceremonies
BEGIN SELECT RAISE(ABORT, 'recovery_ceremonies are append-only'); END;

-- 3. Cryptographically signed distinct-operator approvals for a recovery ceremony.
CREATE TABLE recovery_ceremony_approvals (
  id             TEXT PRIMARY KEY,
  ceremony_id    TEXT NOT NULL REFERENCES recovery_ceremonies(id),
  operator_label TEXT NOT NULL CHECK (operator_label <> ''),
  pubkey_hex     TEXT NOT NULL CHECK (length(pubkey_hex) = 64),
  signature_hex  TEXT NOT NULL CHECK (length(signature_hex) = 128),
  approved_at    INTEGER NOT NULL CHECK (approved_at >= 0),
  UNIQUE (ceremony_id, operator_label),
  UNIQUE (ceremony_id, pubkey_hex)
);
CREATE INDEX recovery_ceremony_approvals_ceremony ON recovery_ceremony_approvals(ceremony_id, approved_at);

CREATE TRIGGER recovery_ceremony_approvals_no_update BEFORE UPDATE ON recovery_ceremony_approvals
BEGIN SELECT RAISE(ABORT, 'recovery_ceremony_approvals are append-only'); END;

CREATE TRIGGER recovery_ceremony_approvals_no_delete BEFORE DELETE ON recovery_ceremony_approvals
BEGIN SELECT RAISE(ABORT, 'recovery_ceremony_approvals are append-only'); END;
