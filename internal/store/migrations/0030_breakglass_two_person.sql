-- 0030_breakglass_two_person: DEC-014 technical two-person rule for operator
-- break-glass (addenda/SEC-013 decisions 15 to 21). Additive and forward-only.
--
-- A session opened by one registered operator grants nothing until the named
-- second operator confirms it with their own password and the session's
-- single-use code. Sessions opened before this migration have no request row,
-- so they can never be confirmed: an open one stops granting access here.

-- Platform operators. Not person accounts: no web sign-in, no reset path.
-- Rows are never deleted; the only change allowed is active -> disabled, once.
CREATE TABLE platform_operators (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL COLLATE NOCASE UNIQUE,
  password_hash TEXT NOT NULL,
  status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
  created_at    INTEGER NOT NULL,
  disabled_at   INTEGER,
  CHECK (length(name) BETWEEN 1 AND 320),
  CHECK ((status = 'active' AND disabled_at IS NULL) OR (status = 'disabled' AND disabled_at IS NOT NULL))
);

CREATE TRIGGER platform_operators_no_delete BEFORE DELETE ON platform_operators
BEGIN SELECT RAISE(ABORT, 'platform_operators are append-only'); END;

CREATE TRIGGER platform_operators_disable_only BEFORE UPDATE ON platform_operators
WHEN NEW.id <> OLD.id OR NEW.name <> OLD.name COLLATE BINARY OR NEW.password_hash <> OLD.password_hash
  OR NEW.created_at <> OLD.created_at OR OLD.status <> 'active' OR NEW.status <> 'disabled'
BEGIN SELECT RAISE(ABORT, 'a platform operator can only be disabled, once'); END;

-- One request per session opened since this migration: who opened it, who
-- must confirm it, by when, and the hash of the single-use code bound to the
-- session id. Immutable.
CREATE TABLE break_glass_requests (
  session_id         TEXT PRIMARY KEY REFERENCES break_glass_sessions(id),
  operator_id        TEXT NOT NULL REFERENCES platform_operators(id),
  second_operator_id TEXT NOT NULL REFERENCES platform_operators(id),
  code_hash          TEXT NOT NULL CHECK (length(code_hash) = 64),
  confirm_by         INTEGER NOT NULL,
  CHECK (operator_id <> second_operator_id)
);

CREATE TRIGGER break_glass_requests_no_update BEFORE UPDATE ON break_glass_requests
BEGIN SELECT RAISE(ABORT, 'break_glass_requests are append-only'); END;
CREATE TRIGGER break_glass_requests_no_delete BEFORE DELETE ON break_glass_requests
BEGIN SELECT RAISE(ABORT, 'break_glass_requests are append-only'); END;

-- At most one confirmation per session (primary key): concurrent confirmations
-- cannot both succeed, and a confirmation cannot be replayed. Immutable.
CREATE TABLE break_glass_confirmations (
  session_id   TEXT PRIMARY KEY REFERENCES break_glass_requests(session_id),
  operator_id  TEXT NOT NULL REFERENCES platform_operators(id),
  confirmed_at INTEGER NOT NULL
);

-- Schema backstop for the service rule: only the named second operator, never
-- the opener, before the confirm-by time, on a session that is still open.
CREATE TRIGGER break_glass_confirm_rule BEFORE INSERT ON break_glass_confirmations
WHEN NOT EXISTS (
  SELECT 1 FROM break_glass_requests r JOIN break_glass_sessions s ON s.id = r.session_id
  WHERE r.session_id = NEW.session_id AND r.second_operator_id = NEW.operator_id
    AND r.operator_id <> NEW.operator_id AND NEW.confirmed_at < r.confirm_by
    AND s.closed_at IS NULL AND NEW.confirmed_at < s.expires_at)
BEGIN SELECT RAISE(ABORT, 'only the named second operator may confirm an open, pending break-glass session'); END;

CREATE TRIGGER break_glass_confirmations_no_update BEFORE UPDATE ON break_glass_confirmations
BEGIN SELECT RAISE(ABORT, 'break_glass_confirmations are append-only'); END;
CREATE TRIGGER break_glass_confirmations_no_delete BEFORE DELETE ON break_glass_confirmations
BEGIN SELECT RAISE(ABORT, 'break_glass_confirmations are append-only'); END;
