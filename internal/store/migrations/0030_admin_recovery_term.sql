-- 0030 / GOV-021 temporary appointment. A finalised administrator recovery
-- appoints its requester for 14 days: this table records, once per applied
-- request, the role assignment the appointment created and the moment its term
-- ends. Forward-only and self-contained: it creates one table and touches no
-- existing row.
--
-- The term is never extended or shortened: term_ends_at is exactly 14 days after
-- applied_at (CHECK), and a row is inserted only for an applied recovery whose
-- appointment is that role assignment. Rows are never updated or deleted. The
-- role itself stops counting as administrator when the term ends (the service
-- reads the clock); the operator expiry command then revokes the role assignment
-- in role_assignments, which is the only place an expiry is recorded.

CREATE TABLE admin_recovery_terms (
  id                 TEXT PRIMARY KEY,
  network_id         TEXT NOT NULL REFERENCES networks(id),
  request_id         TEXT NOT NULL UNIQUE REFERENCES admin_recovery_requests(id),
  member_id          TEXT NOT NULL,
  role_assignment_id TEXT NOT NULL UNIQUE REFERENCES role_assignments(id),
  applied_at         INTEGER NOT NULL,
  term_ends_at       INTEGER NOT NULL,
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id),
  -- Fourteen days exactly (domain.AdminRecoveryTermLength, in milliseconds).
  CHECK (term_ends_at - applied_at = 1209600000)
);
CREATE INDEX admin_recovery_terms_end ON admin_recovery_terms(term_ends_at, id);

-- The term belongs to an applied recovery of the same member, and its role is
-- that recovery's administrator role assignment.
CREATE TRIGGER admin_recovery_terms_applied BEFORE INSERT ON admin_recovery_terms
WHEN NOT EXISTS (
  SELECT 1 FROM admin_recovery_requests q
  WHERE q.id = NEW.request_id AND q.network_id = NEW.network_id AND q.requester_member_id = NEW.member_id
    AND q.status = 'applied' AND q.role_assignment_id = NEW.role_assignment_id)
BEGIN SELECT RAISE(ABORT, 'a term must record the applied recovery''s administrator role'); END;

-- REPLACE can bypass DELETE triggers; refuse any clash before insertion.
CREATE TRIGGER admin_recovery_terms_no_replace BEFORE INSERT ON admin_recovery_terms
WHEN EXISTS (SELECT 1 FROM admin_recovery_terms t WHERE t.id = NEW.id OR t.request_id = NEW.request_id
  OR t.role_assignment_id = NEW.role_assignment_id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: admin_recovery_terms (append-only)'); END;

CREATE TRIGGER admin_recovery_terms_no_update BEFORE UPDATE ON admin_recovery_terms
BEGIN SELECT RAISE(ABORT, 'admin_recovery_terms are append-only'); END;

CREATE TRIGGER admin_recovery_terms_no_delete BEFORE DELETE ON admin_recovery_terms
BEGIN SELECT RAISE(ABORT, 'admin_recovery_terms are append-only'); END;
