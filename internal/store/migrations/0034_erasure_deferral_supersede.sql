-- 0034_erasure_deferral_supersede: a member's own (self) erasure request that
-- arrives while an administrator's or operator's deferral is pending upgrades
-- that deferral to self semantics. The deferral row itself is never edited
-- (erasure_deferrals is append-only and holds one row per member): the upgrade
-- is recorded here, one row per superseded deferral. Forward-only.
--
-- The effective requester kind of a deferral is superseded_by when a row
-- exists here, else erasure_deferrals.requested_by. Only 'self' can supersede,
-- and a deferral is superseded at most once, so a later administrator request
-- never downgrades it.

CREATE TABLE erasure_deferral_supersessions (
  deferral_id    TEXT PRIMARY KEY REFERENCES erasure_deferrals(id),
  superseded_by  TEXT NOT NULL CHECK (superseded_by IN ('self')),
  superseded_at  INTEGER NOT NULL
);

CREATE TRIGGER erasure_deferral_supersessions_no_update BEFORE UPDATE ON erasure_deferral_supersessions
BEGIN SELECT RAISE(ABORT, 'erasure_deferral_supersessions are append-only'); END;
CREATE TRIGGER erasure_deferral_supersessions_no_delete BEFORE DELETE ON erasure_deferral_supersessions
BEGIN SELECT RAISE(ABORT, 'erasure_deferral_supersessions are append-only'); END;
