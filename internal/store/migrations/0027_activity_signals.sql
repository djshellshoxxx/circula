-- 0027 / SEC-026: velocity and reciprocal-pattern signals for a network's
-- administrators and dispute reviewers. Additive only: no existing table is
-- altered and no existing row changes. A signal never blocks a trade.
--
-- A row records who (member ids), what (kind), when (fixed period and raise
-- time) and how many (observed count against the threshold in force). It holds
-- no personal free text until a reviewer resolves it; the resolution carries
-- the outcome and a short reason written by that reviewer.
--
-- Lifecycle. A signal is open until an administrator or dispute reviewer it
-- does not name resolves it, once, with an outcome and a reason. Resolved
-- signals are deleted 90 days after resolution by the periodic purge job, and
-- member erasure deletes every signal naming the member. Unresolved signals
-- stay until resolved. Rows are therefore deletable (service-controlled), but
-- they are never edited: the only permitted update is the open-to-resolved
-- transition, and the identity columns never change.
CREATE TABLE activity_signals (
  id              TEXT PRIMARY KEY,
  network_id      TEXT NOT NULL REFERENCES networks(id),
  kind            TEXT NOT NULL CHECK (kind IN ('velocity','reciprocal')),
  member_id       TEXT NOT NULL,
  other_member_id TEXT,
  period_start    INTEGER NOT NULL,
  window_ms       INTEGER NOT NULL CHECK (window_ms > 0),
  observed        INTEGER NOT NULL,
  threshold       INTEGER NOT NULL CHECK (threshold > 0),
  raised_at       INTEGER NOT NULL,
  resolved_at     INTEGER,
  resolved_by     TEXT,
  outcome         TEXT CHECK (outcome IS NULL OR outcome IN ('no-action','action-taken')),
  resolution_reason TEXT,
  CHECK (observed > threshold),
  CHECK ((kind = 'velocity') = (other_member_id IS NULL)),
  CHECK (other_member_id IS NULL OR member_id < other_member_id),
  CHECK (period_start <= raised_at AND raised_at < period_start + window_ms),
  -- Open, or resolved with every resolution column set.
  CHECK ((resolved_at IS NULL AND resolved_by IS NULL AND outcome IS NULL AND resolution_reason IS NULL)
      OR (resolved_at IS NOT NULL AND resolved_by IS NOT NULL AND outcome IS NOT NULL
          AND resolution_reason IS NOT NULL AND length(trim(resolution_reason)) > 0 AND resolved_at >= raised_at)),
  FOREIGN KEY (network_id, member_id)       REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, other_member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, resolved_by)     REFERENCES members(network_id, id)
);

-- At most one signal per network, kind, member (or ordered pair) and period.
-- The index makes this a database fact, so two concurrent writers cannot
-- record two signals for one period; the writer inserts with ON CONFLICT DO
-- NOTHING inside its own unit of work.
CREATE UNIQUE INDEX activity_signals_once ON activity_signals(
  network_id, kind, member_id, COALESCE(other_member_id, ''), period_start);
CREATE INDEX activity_signals_queue ON activity_signals(network_id, id);
-- Member erasure deletes by either member; the purge job by resolution time.
CREATE INDEX activity_signals_other_member ON activity_signals(network_id, other_member_id)
  WHERE other_member_id IS NOT NULL;
CREATE INDEX activity_signals_member ON activity_signals(network_id, member_id);
CREATE INDEX activity_signals_resolved ON activity_signals(resolved_at) WHERE resolved_at IS NOT NULL;

-- Velocity and reciprocal counts read the network's trades by proposer and
-- by account pair within a time window.
CREATE INDEX tx_velocity ON transactions(network_id, created_by, proposed_at) WHERE kind = 'trade';
CREATE INDEX tx_pair_completed ON transactions(payer_account_id, payee_account_id, completed_at)
  WHERE kind = 'trade' AND completed_at IS NOT NULL;

-- Insert guards. REPLACE performs an implicit delete that does not fire
-- delete triggers unless recursive_triggers is enabled, so an existing id is
-- refused and an existing (network, kind, members, period) turns any insert,
-- REPLACE included, into a no-op that leaves the recorded signal untouched.
CREATE TRIGGER activity_signals_no_replace BEFORE INSERT ON activity_signals
WHEN EXISTS (SELECT 1 FROM activity_signals WHERE id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'UNIQUE constraint failed: activity_signals.id (signals are not replaced)'); END;
CREATE TRIGGER activity_signals_once_only BEFORE INSERT ON activity_signals
WHEN EXISTS (SELECT 1 FROM activity_signals s WHERE s.network_id = NEW.network_id AND s.kind = NEW.kind
  AND s.member_id = NEW.member_id AND COALESCE(s.other_member_id, '') = COALESCE(NEW.other_member_id, '')
  AND s.period_start = NEW.period_start)
BEGIN SELECT RAISE(IGNORE); END;
-- Only a new row may be inserted already resolved: never.
CREATE TRIGGER activity_signals_insert_open BEFORE INSERT ON activity_signals
WHEN NEW.resolved_at IS NOT NULL
BEGIN SELECT RAISE(ABORT, 'activity signals are inserted open'); END;

-- The only update is the one-time open to resolved transition; every other
-- column, the identity columns above all, stays as recorded.
CREATE TRIGGER activity_signals_resolve_only BEFORE UPDATE ON activity_signals
WHEN OLD.resolved_at IS NOT NULL
  OR NEW.resolved_at IS NULL
  OR NEW.id IS NOT OLD.id OR NEW.network_id IS NOT OLD.network_id OR NEW.kind IS NOT OLD.kind
  OR NEW.member_id IS NOT OLD.member_id OR NEW.other_member_id IS NOT OLD.other_member_id
  OR NEW.period_start IS NOT OLD.period_start OR NEW.window_ms IS NOT OLD.window_ms
  OR NEW.observed IS NOT OLD.observed OR NEW.threshold IS NOT OLD.threshold OR NEW.raised_at IS NOT OLD.raised_at
BEGIN SELECT RAISE(ABORT, 'activity signals may only be resolved once'); END;
