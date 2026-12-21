-- 0029 / GOV-021 objection period. The second approval no longer appoints at
-- once: the request waits 48 hours (objection_ends_at) during which any active
-- member other than the requester may object once (objected, terminal), and
-- after which an operator finalises it (applied) or the request expires seven
-- days after the window ends.
--
-- SQLite cannot change a CHECK constraint, so the table is rebuilt: the rows
-- are copied unchanged (no value is rewritten), the old table and its triggers
-- are dropped, and the new table takes the same name, indexes and triggers. The
-- runtime append-only guarantee is unchanged: DROP TABLE does not fire the
-- DELETE trigger, and the rebuild runs inside the migration's own transaction.
--
-- Requests applied under 0028 have no second-approval fields (second_approved_at
-- IS NULL) and keep their meaning; the applied check below accepts them.

CREATE TABLE admin_recovery_requests_v2 (
  id                  TEXT PRIMARY KEY,
  network_id          TEXT NOT NULL REFERENCES networks(id),
  requester_member_id TEXT NOT NULL,
  status              TEXT NOT NULL DEFAULT 'requested'
                      CHECK (status IN ('requested','approved','objection_period','objected','applied','refused','expired','superseded')),
  requested_at        INTEGER NOT NULL,
  expires_at          INTEGER NOT NULL,
  first_operator      TEXT NOT NULL DEFAULT '',
  first_reason        TEXT NOT NULL DEFAULT '',
  first_approved_at   INTEGER,
  second_operator     TEXT NOT NULL DEFAULT '',
  second_reason       TEXT NOT NULL DEFAULT '',
  second_approved_at  INTEGER,
  objection_ends_at   INTEGER,
  closed_by           TEXT NOT NULL DEFAULT '',
  closed_reason       TEXT NOT NULL DEFAULT '',
  closed_at           INTEGER,
  role_assignment_id  TEXT REFERENCES role_assignments(id),
  FOREIGN KEY (network_id, requester_member_id) REFERENCES members(network_id, id),
  -- At most seven days from the request to its first deadline (GOV-021, provisional).
  CHECK (expires_at > requested_at AND expires_at - requested_at <= 604800000),
  -- The second approval and the objection window are set together, 48 hours apart.
  CHECK (second_approved_at IS NULL
    OR (second_operator <> '' AND second_reason <> '' AND first_approved_at IS NOT NULL
        AND first_operator <> '' AND first_reason <> ''
        AND objection_ends_at = second_approved_at + 172800000)),
  CHECK (second_approved_at IS NOT NULL
    OR (second_operator = '' AND second_reason = '' AND objection_ends_at IS NULL)),
  CHECK (CASE status
    WHEN 'requested' THEN first_operator = '' AND first_reason = '' AND first_approved_at IS NULL
      AND closed_by = '' AND closed_reason = '' AND closed_at IS NULL AND role_assignment_id IS NULL
    WHEN 'approved' THEN first_operator <> '' AND first_reason <> '' AND first_approved_at IS NOT NULL
      AND second_approved_at IS NULL
      AND closed_by = '' AND closed_reason = '' AND closed_at IS NULL AND role_assignment_id IS NULL
    -- Second approval by a different operator; no appointment yet.
    WHEN 'objection_period' THEN first_approved_at IS NOT NULL AND second_approved_at IS NOT NULL
      AND lower(trim(second_operator)) <> lower(trim(first_operator))
      AND closed_by = '' AND closed_reason = '' AND closed_at IS NULL AND role_assignment_id IS NULL
    -- An objection: terminal, inside the window, no appointment.
    WHEN 'objected' THEN second_approved_at IS NOT NULL AND closed_by = '' AND closed_reason <> ''
      AND closed_at IS NOT NULL AND closed_at < objection_ends_at AND role_assignment_id IS NULL
    -- Finalised after the window by a third operator, with the appointment. A
    -- request applied under 0028 has no second approval and only the first check.
    WHEN 'applied' THEN first_operator <> '' AND first_reason <> '' AND first_approved_at IS NOT NULL
      AND closed_by <> '' AND closed_reason <> '' AND closed_at IS NOT NULL AND role_assignment_id IS NOT NULL
      AND lower(trim(closed_by)) <> lower(trim(first_operator))
      AND (second_approved_at IS NULL
           OR (closed_at >= objection_ends_at AND lower(trim(closed_by)) <> lower(trim(second_operator))))
    WHEN 'refused' THEN closed_by <> '' AND closed_reason <> '' AND closed_at IS NOT NULL AND role_assignment_id IS NULL
    ELSE closed_by = '' AND closed_reason <> '' AND closed_at IS NOT NULL AND role_assignment_id IS NULL
  END)
);

INSERT INTO admin_recovery_requests_v2 (id, network_id, requester_member_id, status, requested_at, expires_at,
  first_operator, first_reason, first_approved_at, closed_by, closed_reason, closed_at, role_assignment_id)
SELECT id, network_id, requester_member_id, status, requested_at, expires_at,
  first_operator, first_reason, first_approved_at, closed_by, closed_reason, closed_at, role_assignment_id
FROM admin_recovery_requests;

DROP TABLE admin_recovery_requests; -- allow-destructive: every row is copied above unchanged; the table is rebuilt in this transaction only to widen the status CHECK and add the objection columns (TestGOV021ObjectionMigrationPreservesRequests)
ALTER TABLE admin_recovery_requests_v2 RENAME TO admin_recovery_requests;

CREATE INDEX admin_recovery_network ON admin_recovery_requests(network_id, id);
CREATE INDEX admin_recovery_expiry ON admin_recovery_requests(expires_at) WHERE status IN ('requested','approved');
CREATE INDEX admin_recovery_objection_end ON admin_recovery_requests(objection_ends_at) WHERE status = 'objection_period';
-- One open request per member and network; one request per appointment.
CREATE UNIQUE INDEX admin_recovery_open_member ON admin_recovery_requests(network_id, requester_member_id)
  WHERE status IN ('requested','approved','objection_period');
CREATE UNIQUE INDEX admin_recovery_role ON admin_recovery_requests(role_assignment_id) WHERE role_assignment_id IS NOT NULL;

CREATE TRIGGER admin_recovery_no_delete BEFORE DELETE ON admin_recovery_requests
BEGIN SELECT RAISE(ABORT, 'admin_recovery_requests are append-only'); END;

-- REPLACE can bypass DELETE triggers; refuse an existing id before insertion.
CREATE TRIGGER admin_recovery_no_replace BEFORE INSERT ON admin_recovery_requests
WHEN EXISTS (SELECT 1 FROM admin_recovery_requests WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: admin_recovery_requests.id (immutable request)'); END;

CREATE TRIGGER admin_recovery_insert_requested BEFORE INSERT ON admin_recovery_requests
WHEN NEW.status <> 'requested'
BEGIN SELECT RAISE(ABORT, 'an administrator recovery request starts as requested'); END;

-- Subject and times never change. requested -> approved -> objection_period ->
-- applied or objected; any open state -> refused, expired or superseded; final
-- states are final. Each step writes its own fields once: the first approval
-- with the first approval, the second with the move to objection_period.
CREATE TRIGGER admin_recovery_transition BEFORE UPDATE ON admin_recovery_requests
WHEN NEW.id <> OLD.id OR NEW.network_id <> OLD.network_id OR NEW.requester_member_id <> OLD.requester_member_id
  OR NEW.requested_at <> OLD.requested_at OR NEW.expires_at <> OLD.expires_at
  OR NOT ((OLD.status = 'requested' AND NEW.status IN ('approved','refused','expired','superseded'))
       OR (OLD.status = 'approved' AND NEW.status IN ('objection_period','refused','expired','superseded'))
       OR (OLD.status = 'objection_period' AND NEW.status IN ('applied','objected','refused','expired','superseded')))
  OR (NOT (OLD.status = 'requested' AND NEW.status = 'approved')
      AND (NEW.first_operator <> OLD.first_operator OR NEW.first_reason <> OLD.first_reason
           OR NEW.first_approved_at IS NOT OLD.first_approved_at))
  OR (NOT (OLD.status = 'approved' AND NEW.status = 'objection_period')
      AND (NEW.second_operator <> OLD.second_operator OR NEW.second_reason <> OLD.second_reason
           OR NEW.second_approved_at IS NOT OLD.second_approved_at OR NEW.objection_ends_at IS NOT OLD.objection_ends_at))
BEGIN SELECT RAISE(ABORT, 'an administrator recovery request changes state once per step and is otherwise immutable'); END;

-- The appointment is the requester's own live admin role in the same network.
CREATE TRIGGER admin_recovery_applied_role BEFORE UPDATE ON admin_recovery_requests
WHEN NEW.status = 'applied' AND NOT EXISTS (
  SELECT 1 FROM role_assignments r WHERE r.id = NEW.role_assignment_id AND r.network_id = NEW.network_id
    AND r.member_id = NEW.requester_member_id AND r.role = 'admin' AND r.revoked_at IS NULL)
BEGIN SELECT RAISE(ABORT, 'an applied recovery must name the requester''s admin role assignment'); END;
