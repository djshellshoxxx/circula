-- 0037_emergency_accountability: approved 120-minute break-glass cap, bounded
-- deferred notifications, post-emergency accountability reports, and independent
-- reviews (docs/DECISIONS.md §6, SEC-013). Forward-only, zero destructive SQL.
--
-- Historical break_glass_sessions rows created under the previous 4-hour limit
-- are preserved intact; the BEFORE INSERT trigger enforces the approved
-- 120-minute (7,200,000 ms) maximum for all newly opened sessions.

CREATE TRIGGER break_glass_max_ttl_120m
BEFORE INSERT ON break_glass_sessions
WHEN NEW.expires_at - NEW.opened_at > 7200000
BEGIN
  SELECT RAISE(ABORT, 'break-glass session exceeds 120-minute maximum');
END;

-- Bounded deferred notifications to network administrators. Default maximum
-- delay is 24 hours (86,400,000 ms); up to 72 hours (259,200,000 ms) is
-- permitted only with a non-empty delay_condition. Rows cannot be deleted and
-- may be updated only once to record delivered_at.
CREATE TABLE break_glass_notifications (
  id                          TEXT PRIMARY KEY,
  session_id                  TEXT NOT NULL REFERENCES break_glass_sessions(id),
  network_id                  TEXT NOT NULL REFERENCES networks(id),
  event_kind                  TEXT NOT NULL CHECK (event_kind IN ('opened','closed')),
  scheduled_for               INTEGER NOT NULL,
  delay_condition             TEXT NOT NULL DEFAULT '',
  approved_by_second_operator TEXT NOT NULL DEFAULT '',
  delivered_at                INTEGER,
  created_at                  INTEGER NOT NULL,
  CHECK (scheduled_for >= created_at),
  CHECK (scheduled_for - created_at <= 259200000),
  CHECK (scheduled_for - created_at <= 86400000 OR delay_condition <> ''),
  CHECK (delivered_at IS NULL OR delivered_at >= created_at)
);
CREATE INDEX break_glass_notifications_due ON break_glass_notifications(scheduled_for) WHERE delivered_at IS NULL;
CREATE INDEX break_glass_notifications_session ON break_glass_notifications(session_id);

CREATE TRIGGER break_glass_notifications_no_delete
BEFORE DELETE ON break_glass_notifications
BEGIN
  SELECT RAISE(ABORT, 'break_glass_notifications are append-only');
END;

CREATE TRIGGER break_glass_notifications_deliver_once
BEFORE UPDATE ON break_glass_notifications
WHEN NEW.id <> OLD.id
  OR NEW.session_id <> OLD.session_id
  OR NEW.network_id <> OLD.network_id
  OR NEW.event_kind <> OLD.event_kind
  OR NEW.scheduled_for <> OLD.scheduled_for
  OR NEW.delay_condition <> OLD.delay_condition
  OR NEW.approved_by_second_operator <> OLD.approved_by_second_operator
  OR NEW.created_at <> OLD.created_at
  OR OLD.delivered_at IS NOT NULL
  OR NEW.delivered_at IS NULL
BEGIN
  SELECT RAISE(ABORT, 'break_glass_notifications can only be marked delivered once');
END;

-- Strictly append-only post-emergency accountability reports (at most one per session).
CREATE TABLE break_glass_reports (
  id                    TEXT PRIMARY KEY,
  session_id            TEXT NOT NULL UNIQUE REFERENCES break_glass_sessions(id),
  network_id            TEXT NOT NULL REFERENCES networks(id),
  author_operator       TEXT NOT NULL,
  actions_summary       TEXT NOT NULL,
  data_accessed_summary TEXT NOT NULL,
  remediation_status    TEXT NOT NULL CHECK (remediation_status IN ('resolved','monitoring','follow_up_required')),
  follow_up_notes       TEXT NOT NULL DEFAULT '',
  submitted_at          INTEGER NOT NULL
);
CREATE INDEX break_glass_reports_network ON break_glass_reports(network_id, submitted_at);

CREATE TRIGGER break_glass_reports_no_update
BEFORE UPDATE ON break_glass_reports
BEGIN
  SELECT RAISE(ABORT, 'break_glass_reports are append-only');
END;

CREATE TRIGGER break_glass_reports_no_delete
BEFORE DELETE ON break_glass_reports
BEGIN
  SELECT RAISE(ABORT, 'break_glass_reports are append-only');
END;

-- Strictly append-only independent reviews (by a distinct operator or lasting network admin).
CREATE TABLE break_glass_reviews (
  id                 TEXT PRIMARY KEY,
  session_id         TEXT NOT NULL REFERENCES break_glass_sessions(id),
  network_id         TEXT NOT NULL REFERENCES networks(id),
  reviewer_type      TEXT NOT NULL CHECK (reviewer_type IN ('operator','network_admin')),
  reviewer_label     TEXT NOT NULL DEFAULT '',
  reviewer_member_id TEXT,
  outcome            TEXT NOT NULL CHECK (outcome IN ('compliant','concerns_noted','escalation_required')),
  findings           TEXT NOT NULL,
  reviewed_at        INTEGER NOT NULL,
  FOREIGN KEY (network_id, reviewer_member_id) REFERENCES members(network_id, id),
  CHECK (
    (reviewer_type = 'operator' AND reviewer_label <> '' AND reviewer_member_id IS NULL)
    OR (reviewer_type = 'network_admin' AND reviewer_member_id IS NOT NULL)
  )
);
CREATE INDEX break_glass_reviews_session ON break_glass_reviews(session_id, reviewed_at);
CREATE INDEX break_glass_reviews_network ON break_glass_reviews(network_id, reviewed_at);

CREATE TRIGGER break_glass_reviews_no_update
BEFORE UPDATE ON break_glass_reviews
BEGIN
  SELECT RAISE(ABORT, 'break_glass_reviews are append-only');
END;

CREATE TRIGGER break_glass_reviews_no_delete
BEFORE DELETE ON break_glass_reviews
BEGIN
  SELECT RAISE(ABORT, 'break_glass_reviews are append-only');
END;
