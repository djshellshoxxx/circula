-- 0032_erasure_deferrals: SEC-018 deferred erasure. Forward-only.
--
-- An erasure request refused by a live dispute is recorded here instead of
-- being dropped, and runs later (ProcessDeferredErasures). The rows hold no
-- personal data beyond the identifiers already kept in member_erasures: no
-- free text, a fixed reason code and the requester's kind (self, admin or system).
--
-- Append-only: a deferral is never edited or deleted. Completion is recorded
-- in erasure_deferral_outcomes, one row per deferral.

CREATE TABLE erasure_deferrals (
  id            TEXT PRIMARY KEY,
  network_id    TEXT NOT NULL,
  member_id     TEXT NOT NULL,
  person_id     TEXT NOT NULL,
  requested_at  INTEGER NOT NULL,
  reason_code   TEXT NOT NULL CHECK (reason_code IN ('open_dispute')),
  requested_by  TEXT NOT NULL CHECK (requested_by IN ('self','admin','system')),
  -- One deferral per member: a repeated request adds no second pending row.
  UNIQUE (network_id, member_id),
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id)
);

CREATE TRIGGER erasure_deferrals_no_update BEFORE UPDATE ON erasure_deferrals
BEGIN SELECT RAISE(ABORT, 'erasure_deferrals are append-only'); END;
CREATE TRIGGER erasure_deferrals_no_delete BEFORE DELETE ON erasure_deferrals
BEGIN SELECT RAISE(ABORT, 'erasure_deferrals are append-only'); END;

CREATE TABLE erasure_deferral_outcomes (
  deferral_id  TEXT PRIMARY KEY REFERENCES erasure_deferrals(id),
  outcome      TEXT NOT NULL CHECK (outcome IN ('done')),
  done_at      INTEGER NOT NULL
);

CREATE TRIGGER erasure_deferral_outcomes_no_update BEFORE UPDATE ON erasure_deferral_outcomes
BEGIN SELECT RAISE(ABORT, 'erasure_deferral_outcomes are append-only'); END;
CREATE TRIGGER erasure_deferral_outcomes_no_delete BEFORE DELETE ON erasure_deferral_outcomes
BEGIN SELECT RAISE(ABORT, 'erasure_deferral_outcomes are append-only'); END;
