-- 0029 / GOV-006, GOV-016: a member's objection to an announced policy change
-- during its notice period. Additive only: no existing table is altered.
--
-- An objection is recorded and shown to the administrators; it never stops the
-- change (GOV-016). One row per member per policy version. The free-text reason
-- is written by the member; member erasure empties it and keeps the row.
CREATE TABLE policy_objections (
  id             TEXT PRIMARY KEY,
  network_id     TEXT NOT NULL REFERENCES networks(id),
  member_id      TEXT NOT NULL,
  policy_version INTEGER NOT NULL CHECK (policy_version > 0),
  reason         TEXT NOT NULL,
  created_at     INTEGER NOT NULL,
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, policy_version) REFERENCES network_policies(network_id, version),
  UNIQUE (network_id, member_id, policy_version)
);
CREATE INDEX policy_objections_by_version ON policy_objections(network_id, policy_version, created_at);

-- Rows are never deleted; only the reason may be emptied (erasure).
CREATE TRIGGER policy_objections_no_delete BEFORE DELETE ON policy_objections
BEGIN SELECT RAISE(ABORT, 'policy_objections are not deleted'); END;
CREATE TRIGGER policy_objections_only_reason BEFORE UPDATE ON policy_objections
WHEN NEW.id IS NOT OLD.id OR NEW.network_id IS NOT OLD.network_id OR NEW.member_id IS NOT OLD.member_id
  OR NEW.policy_version IS NOT OLD.policy_version OR NEW.created_at IS NOT OLD.created_at
  OR NEW.reason <> ''
BEGIN SELECT RAISE(ABORT, 'a policy objection can only have its reason emptied'); END;
