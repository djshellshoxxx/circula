-- 0035_distributed_authority: configurable multi-party operator authorization
-- (DEC-014, SEC-013, ARC-008, docs/DECISIONS.md section 6) and narrowly scoped,
-- time-limited, revocable authority delegations. Forward-only.
-- All timestamps are UTC Unix milliseconds (INTEGER).

-- 1. Optional operator identity roster. When any row exists, operator
-- authorization actions require an active registered operator identity.
CREATE TABLE operator_identities (
  id             TEXT PRIMARY KEY,
  label          TEXT NOT NULL UNIQUE COLLATE NOCASE,
  status         TEXT NOT NULL CHECK (status IN ('active','revoked')),
  registered_at  INTEGER NOT NULL,
  revoked_at     INTEGER,
  revoked_reason TEXT NOT NULL DEFAULT '',
  CHECK (label <> ''),
  CHECK ((status = 'active' AND revoked_at IS NULL AND revoked_reason = '')
      OR (status = 'revoked' AND revoked_at IS NOT NULL AND revoked_reason <> ''))
);
CREATE INDEX operator_identities_status ON operator_identities(status);

CREATE TRIGGER operator_identities_no_delete BEFORE DELETE ON operator_identities
BEGIN SELECT RAISE(ABORT, 'operator_identities are append-only'); END;

CREATE TRIGGER operator_identities_no_replace BEFORE INSERT ON operator_identities
WHEN EXISTS (SELECT 1 FROM operator_identities WHERE id = NEW.id OR lower(trim(label)) = lower(trim(NEW.label)))
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: operator_identities (immutable identity)'); END;

CREATE TRIGGER operator_identities_insert_active BEFORE INSERT ON operator_identities
WHEN NEW.status <> 'active'
BEGIN SELECT RAISE(ABORT, 'an operator identity starts as active'); END;

CREATE TRIGGER operator_identities_revoke_only BEFORE UPDATE ON operator_identities
WHEN NEW.id <> OLD.id OR NEW.label <> OLD.label OR NEW.registered_at <> OLD.registered_at
  OR OLD.status <> 'active' OR NEW.status <> 'revoked'
BEGIN SELECT RAISE(ABORT, 'an operator identity can only be revoked, once'); END;

-- 2. Operator authorization requests bound to (network, operation, target, params_hash).
-- network_id is '' for platform-scoped operations (matching audit_events).
CREATE TABLE operator_auth_requests (
  id                   TEXT PRIMARY KEY,
  network_id           TEXT NOT NULL DEFAULT '',
  operation            TEXT NOT NULL
                       CHECK (operation IN ('break_glass_open','dual_control_loosen','credit_limit_raise','network_limits_raise','platform_suspend','platform_resume','admin_credential_reset','delegation_override')),
  target_ref           TEXT NOT NULL,
  params_hash          TEXT NOT NULL,
  reason               TEXT NOT NULL,
  proposed_by          TEXT NOT NULL,
  required_approvals   INTEGER NOT NULL,
  total_operators      INTEGER NOT NULL,
  single_operator_mode INTEGER NOT NULL CHECK (single_operator_mode IN (0, 1)),
  status               TEXT NOT NULL
                       CHECK (status IN ('pending','approved','consumed','rejected','expired','cancelled')),
  created_at           INTEGER NOT NULL,
  expires_at           INTEGER NOT NULL,
  decided_at           INTEGER,
  consumed_at          INTEGER,
  consumed_by          TEXT NOT NULL DEFAULT '',
  CHECK (target_ref <> '' AND params_hash <> '' AND reason <> '' AND proposed_by <> ''),
  CHECK (total_operators >= 1 AND total_operators <= 15),
  CHECK (required_approvals >= 1 AND required_approvals <= total_operators),
  CHECK ((single_operator_mode = 1 AND required_approvals = 1)
      OR (single_operator_mode = 0 AND required_approvals >= 2)),
  CHECK (expires_at > created_at AND expires_at - created_at >= 3600000 AND expires_at - created_at <= 604800000),
  CHECK (CASE status
    WHEN 'pending' THEN decided_at IS NULL AND consumed_at IS NULL AND consumed_by = ''
    WHEN 'approved' THEN decided_at IS NOT NULL AND consumed_at IS NULL AND consumed_by = ''
    WHEN 'consumed' THEN decided_at IS NOT NULL AND consumed_at IS NOT NULL AND consumed_by <> ''
    ELSE decided_at IS NOT NULL AND consumed_at IS NULL AND consumed_by = ''
  END)
);
CREATE INDEX operator_auth_requests_status ON operator_auth_requests(status, expires_at);
CREATE INDEX operator_auth_requests_network ON operator_auth_requests(network_id, created_at);

CREATE TRIGGER operator_auth_requests_no_delete BEFORE DELETE ON operator_auth_requests
BEGIN SELECT RAISE(ABORT, 'operator_auth_requests are append-only'); END;

CREATE TRIGGER operator_auth_requests_no_replace BEFORE INSERT ON operator_auth_requests
WHEN EXISTS (SELECT 1 FROM operator_auth_requests WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: operator_auth_requests.id (immutable request)'); END;

CREATE TRIGGER operator_auth_requests_insert_pending BEFORE INSERT ON operator_auth_requests
WHEN NEW.status <> 'pending'
BEGIN SELECT RAISE(ABORT, 'an operator authorization request starts as pending'); END;

CREATE TRIGGER operator_auth_requests_transition BEFORE UPDATE ON operator_auth_requests
WHEN NEW.id <> OLD.id OR NEW.network_id <> OLD.network_id OR NEW.operation <> OLD.operation
  OR NEW.target_ref <> OLD.target_ref OR NEW.params_hash <> OLD.params_hash
  OR NEW.reason <> OLD.reason OR NEW.proposed_by <> OLD.proposed_by
  OR NEW.required_approvals <> OLD.required_approvals OR NEW.total_operators <> OLD.total_operators
  OR NEW.single_operator_mode <> OLD.single_operator_mode
  OR NEW.created_at <> OLD.created_at OR NEW.expires_at <> OLD.expires_at
  OR (OLD.decided_at IS NOT NULL AND NEW.decided_at IS NOT OLD.decided_at)
  OR (OLD.consumed_at IS NOT NULL AND NEW.consumed_at IS NOT OLD.consumed_at)
  OR (OLD.consumed_by <> '' AND NEW.consumed_by <> OLD.consumed_by)
  OR NOT ((OLD.status = 'pending' AND NEW.status IN ('approved','rejected','expired','cancelled'))
       OR (OLD.status = 'approved' AND NEW.status IN ('consumed','expired','cancelled')))
BEGIN SELECT RAISE(ABORT, 'operator authorization request body and terminal states are immutable'); END;

-- 3. Immutable approval/rejection records, strictly append-only.
CREATE TABLE operator_auth_approvals (
  id             TEXT PRIMARY KEY,
  request_id     TEXT NOT NULL REFERENCES operator_auth_requests(id),
  operator_label TEXT NOT NULL,
  operator_norm  TEXT NOT NULL,
  decision       TEXT NOT NULL CHECK (decision IN ('approve','reject')),
  reason         TEXT NOT NULL DEFAULT '',
  decided_at     INTEGER NOT NULL,
  CHECK (operator_label <> '' AND operator_norm <> ''),
  UNIQUE(request_id, operator_norm)
);
CREATE INDEX operator_auth_approvals_request ON operator_auth_approvals(request_id, decided_at);

CREATE TRIGGER operator_auth_approvals_no_update BEFORE UPDATE ON operator_auth_approvals
BEGIN SELECT RAISE(ABORT, 'operator_auth_approvals are append-only'); END;

CREATE TRIGGER operator_auth_approvals_no_delete BEFORE DELETE ON operator_auth_approvals
BEGIN SELECT RAISE(ABORT, 'operator_auth_approvals are append-only'); END;

CREATE TRIGGER operator_auth_approvals_no_replace BEFORE INSERT ON operator_auth_approvals
WHEN EXISTS (SELECT 1 FROM operator_auth_approvals WHERE id = NEW.id
  OR (request_id = NEW.request_id AND operator_norm = NEW.operator_norm))
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: operator_auth_approvals (append-only)'); END;

-- 4. Narrowly scoped, time-limited, revocable authority delegations (hard 30-day cap).
CREATE TABLE authority_delegations (
  id                   TEXT PRIMARY KEY,
  network_id           TEXT NOT NULL REFERENCES networks(id),
  grantee_member_id    TEXT NOT NULL,
  granted_by_member_id TEXT NOT NULL,
  scope                TEXT NOT NULL
                       CHECK (scope IN ('membership_review','dispute_moderation','audit_observer','announcements','policy_proposer')),
  reason               TEXT NOT NULL,
  granted_at           INTEGER NOT NULL,
  expires_at           INTEGER NOT NULL,
  revoked_at           INTEGER,
  revoked_by           TEXT NOT NULL DEFAULT '',
  revoke_reason        TEXT NOT NULL DEFAULT '',
  FOREIGN KEY (network_id, grantee_member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, granted_by_member_id) REFERENCES members(network_id, id),
  CHECK (reason <> ''),
  CHECK (grantee_member_id <> granted_by_member_id),
  CHECK (expires_at > granted_at AND expires_at - granted_at <= 2592000000),
  CHECK ((revoked_at IS NULL AND revoked_by = '' AND revoke_reason = '')
      OR (revoked_at IS NOT NULL AND revoked_by <> '' AND revoke_reason <> ''))
);
CREATE INDEX authority_delegations_member ON authority_delegations(network_id, grantee_member_id, scope);
CREATE INDEX authority_delegations_open ON authority_delegations(expires_at) WHERE revoked_at IS NULL;

CREATE TRIGGER authority_delegations_no_delete BEFORE DELETE ON authority_delegations
BEGIN SELECT RAISE(ABORT, 'authority_delegations are append-only'); END;

CREATE TRIGGER authority_delegations_no_replace BEFORE INSERT ON authority_delegations
WHEN EXISTS (SELECT 1 FROM authority_delegations WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: authority_delegations.id (immutable delegation)'); END;

CREATE TRIGGER authority_delegations_close_only BEFORE UPDATE ON authority_delegations
WHEN NEW.id <> OLD.id OR NEW.network_id <> OLD.network_id
  OR NEW.grantee_member_id <> OLD.grantee_member_id
  OR NEW.granted_by_member_id <> OLD.granted_by_member_id
  OR NEW.scope <> OLD.scope OR NEW.reason <> OLD.reason
  OR NEW.granted_at <> OLD.granted_at OR NEW.expires_at <> OLD.expires_at
  OR OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL
BEGIN SELECT RAISE(ABORT, 'a delegation can only be revoked, once'); END;
