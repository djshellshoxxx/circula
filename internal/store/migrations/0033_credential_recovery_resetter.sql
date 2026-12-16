-- 0033 / AUD4-F02, second layer: who performed each credential reset. The
-- cooldown in person_credential_recovery (0031) only delays a decision; this
-- append-only log lets a decision be refused on a case forever when the
-- decider's credential was ever reset by an administrator who is a party to
-- that case. One row per reset, never updated or deleted. performed_by is the
-- administrator for kind 'admin' and NULL for 'operator' (platform CLI) and
-- 'recovery_code' (self-service), so those create no party link. It holds only
-- person ids and a timestamp, and stays after erasure, like the cooldown row.
CREATE TABLE credential_reset_log (
  seq          INTEGER PRIMARY KEY AUTOINCREMENT,
  person_id    TEXT NOT NULL REFERENCES persons(id),
  performed_by TEXT REFERENCES persons(id),
  kind         TEXT NOT NULL CHECK (kind IN ('admin', 'operator', 'recovery_code')),
  reset_at     INTEGER NOT NULL CHECK (reset_at > 0),
  CHECK ((kind = 'admin') = (performed_by IS NOT NULL))
);
CREATE INDEX credential_reset_log_person ON credential_reset_log(person_id);

-- Backfill of resets made before this migration. Every administrator reset
-- writes a platform-scope 'person.password_reset' audit event in the same unit
-- of work as the credential change: actor_type 'person', actor_id = the
-- administrator's person id, target_id = the reset person. Every operator reset
-- writes the same action with actor_type 'operator'. audit_events is
-- append-only (audit_no_update / audit_no_delete), so these rows are stable.
-- An event whose administrator or target person no longer exists is skipped:
-- a row without a valid performer would violate the foreign key and the check.
-- The NOT EXISTS guard keeps a re-run from duplicating a reset.
INSERT INTO credential_reset_log(person_id, performed_by, kind, reset_at)
SELECT t.id,
       CASE WHEN e.actor_type = 'person' AND e.actor_id <> '' THEN e.actor_id END,
       CASE WHEN e.actor_type = 'person' AND e.actor_id <> '' THEN 'admin' ELSE 'operator' END,
       e.occurred_at
FROM audit_events e
JOIN persons t ON t.id = e.target_id
LEFT JOIN persons a ON a.id = e.actor_id
WHERE e.network_id = ''
  AND e.action = 'person.password_reset'
  AND e.target_type = 'person'
  AND (e.actor_type <> 'person' OR e.actor_id = '' OR a.id IS NOT NULL)
  AND NOT EXISTS (SELECT 1 FROM credential_reset_log l
                  WHERE l.person_id = t.id AND l.reset_at = e.occurred_at)
ORDER BY e.occurred_at, e.seq;

CREATE TRIGGER credential_reset_log_no_update BEFORE UPDATE ON credential_reset_log
BEGIN SELECT RAISE(ABORT, 'credential_reset_log is append-only'); END;
CREATE TRIGGER credential_reset_log_no_delete BEFORE DELETE ON credential_reset_log
BEGIN SELECT RAISE(ABORT, 'credential_reset_log is append-only'); END;
