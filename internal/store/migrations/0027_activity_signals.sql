-- SEC-026: velocity and reciprocal-trade signals for a network's administrators
-- and dispute reviewers. A signal names members and counts only; it never
-- blocks or changes a trade. One row per network, kind, member (pair) and
-- fixed window; the hourly job may only raise the observed count. Rows are
-- kept for the network's lifetime, like the transactions they are derived from.
CREATE TABLE activity_signals (
  id              TEXT PRIMARY KEY,
  network_id      TEXT NOT NULL,
  kind            TEXT NOT NULL CHECK (kind IN ('velocity','reciprocal')),
  member_id       TEXT NOT NULL,
  other_member_id TEXT,
  window_start    INTEGER NOT NULL,
  window_end      INTEGER NOT NULL CHECK (window_end > window_start),
  threshold       INTEGER NOT NULL CHECK (threshold >= 1),
  observed        INTEGER NOT NULL CHECK (observed > threshold),
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL CHECK (updated_at >= created_at),
  CHECK ((kind = 'velocity') = (other_member_id IS NULL)),
  CHECK (other_member_id IS NULL OR member_id < other_member_id),
  FOREIGN KEY (network_id, member_id) REFERENCES members(network_id, id),
  FOREIGN KEY (network_id, other_member_id) REFERENCES members(network_id, id)
);

CREATE UNIQUE INDEX activity_signals_velocity_window
  ON activity_signals(network_id, member_id, window_start, window_end) WHERE kind = 'velocity';
CREATE UNIQUE INDEX activity_signals_reciprocal_window
  ON activity_signals(network_id, member_id, other_member_id, window_start, window_end) WHERE kind = 'reciprocal';
CREATE INDEX activity_signals_list ON activity_signals(network_id, id);

-- Evidence for review: a signal is never deleted, and only its observed count
-- (upwards) and update time change after it is raised.
CREATE TRIGGER activity_signals_no_delete BEFORE DELETE ON activity_signals
BEGIN
  SELECT RAISE(ABORT, 'activity signals are kept');
END;

CREATE TRIGGER activity_signals_immutable BEFORE UPDATE ON activity_signals
WHEN NEW.id IS NOT OLD.id OR NEW.network_id IS NOT OLD.network_id OR NEW.kind IS NOT OLD.kind
  OR NEW.member_id IS NOT OLD.member_id OR NEW.other_member_id IS NOT OLD.other_member_id
  OR NEW.window_start IS NOT OLD.window_start OR NEW.window_end IS NOT OLD.window_end
  OR NEW.threshold IS NOT OLD.threshold OR NEW.created_at IS NOT OLD.created_at
  OR NEW.observed < OLD.observed OR NEW.updated_at < OLD.updated_at
BEGIN
  SELECT RAISE(ABORT, 'activity signal identity is immutable');
END;

-- Detector reads: trade proposals and completions of one network by time.
CREATE INDEX tx_trade_proposed_at ON transactions(network_id, proposed_at) WHERE kind = 'trade';
CREATE INDEX tx_trade_completed_at ON transactions(network_id, completed_at)
  WHERE kind = 'trade' AND completed_at IS NOT NULL;
