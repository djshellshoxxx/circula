-- 0038_econ_sponsorship: default-off per-network economic policy configuration,
-- append-only debt-only Sponsorship Credit donation records (CPS-008), and
-- append-only budget-backed promotional grant records. Forward-only, additive.
-- All timestamps are UTC Unix milliseconds (INTEGER).

-- 1. Opt-in per-network economic engine configuration.
-- Every optional mechanism ships disabled by default (0) so existing networks
-- retain exact approved defaults until explicitly authorized.
CREATE TABLE econ_policy_configs (
  network_id             TEXT PRIMARY KEY REFERENCES networks(id),
  sponsorship_enabled    INTEGER NOT NULL DEFAULT 0 CHECK (sponsorship_enabled IN (0, 1)),
  probation_enabled      INTEGER NOT NULL DEFAULT 0 CHECK (probation_enabled IN (0, 1)),
  guarantees_enabled     INTEGER NOT NULL DEFAULT 0 CHECK (guarantees_enabled IN (0, 1)),
  reference_trade_minor  INTEGER NOT NULL DEFAULT 0 CHECK (reference_trade_minor >= 0),
  probation_days         INTEGER NOT NULL DEFAULT 30 CHECK (probation_days >= 0 AND probation_days <= 3650),
  graduated_limit_minor  INTEGER NOT NULL DEFAULT 0 CHECK (graduated_limit_minor >= 0),
  max_member_limit_minor INTEGER NOT NULL DEFAULT 0 CHECK (max_member_limit_minor >= 0),
  promo_budget_minor     INTEGER NOT NULL DEFAULT 0 CHECK (promo_budget_minor >= 0),
  policy_version         TEXT NOT NULL DEFAULT 'v1',
  authorized_by          TEXT NOT NULL DEFAULT '',
  updated_at             INTEGER NOT NULL CHECK (updated_at >= 0),
  CHECK (graduated_limit_minor <= max_member_limit_minor OR max_member_limit_minor = 0)
);

-- 2. Append-only debt-only Sponsorship Credit donations (CPS-008).
-- Enforces donation-only debt reduction at the storage constraint boundary:
-- recipient must be in debt (recipient_debt_before > 0), payment cannot exceed
-- debt (amount_minor <= recipient_debt_before), recipient balance cannot cross
-- zero (recipient_balance_after <= 0), and self-sponsorship is forbidden.
CREATE TABLE sponsorship_donations (
  id                      TEXT PRIMARY KEY,
  network_id              TEXT NOT NULL REFERENCES networks(id),
  transaction_id          TEXT NOT NULL UNIQUE REFERENCES transactions(id),
  sponsor_member_id       TEXT NOT NULL REFERENCES members(id),
  recipient_member_id     TEXT NOT NULL REFERENCES members(id),
  amount_minor            INTEGER NOT NULL CHECK (amount_minor > 0),
  recipient_debt_before   INTEGER NOT NULL CHECK (recipient_debt_before > 0),
  recipient_balance_after INTEGER NOT NULL CHECK (recipient_balance_after <= 0),
  separation_bucket       TEXT NOT NULL CHECK (separation_bucket IN ('hop1', 'hop2', 'hop3_plus', 'anonymous_pool')),
  anonymous_pool          INTEGER NOT NULL DEFAULT 0 CHECK (anonymous_pool IN (0, 1)),
  tainted                 INTEGER NOT NULL DEFAULT 0 CHECK (tainted IN (0, 1)),
  taint_reason            TEXT NOT NULL DEFAULT '',
  points_awarded          INTEGER NOT NULL DEFAULT 0 CHECK (points_awarded >= 0),
  created_at              INTEGER NOT NULL CHECK (created_at >= 0),
  CHECK (sponsor_member_id <> recipient_member_id),
  CHECK (amount_minor <= recipient_debt_before),
  CHECK (recipient_balance_after = -(recipient_debt_before - amount_minor)),
  CHECK (tainted = 0 OR points_awarded = 0)
);
CREATE INDEX sponsorship_donations_net_time ON sponsorship_donations(network_id, created_at, id);
CREATE INDEX sponsorship_donations_sponsor ON sponsorship_donations(network_id, sponsor_member_id, created_at);
CREATE INDEX sponsorship_donations_recipient ON sponsorship_donations(network_id, recipient_member_id, created_at);

CREATE TRIGGER sponsorship_donations_no_update BEFORE UPDATE ON sponsorship_donations
BEGIN SELECT RAISE(ABORT, 'sponsorship_donations are append-only'); END;

CREATE TRIGGER sponsorship_donations_no_delete BEFORE DELETE ON sponsorship_donations
BEGIN SELECT RAISE(ABORT, 'sponsorship_donations are append-only'); END;

-- 3. Append-only funded promotional grant records.
-- Enforces strict budget conservation at the storage boundary.
CREATE TABLE promo_grant_ledger (
  id                  TEXT PRIMARY KEY,
  network_id          TEXT NOT NULL REFERENCES networks(id),
  transaction_id      TEXT NOT NULL UNIQUE REFERENCES transactions(id),
  member_id           TEXT NOT NULL REFERENCES members(id),
  amount_minor        INTEGER NOT NULL CHECK (amount_minor > 0),
  budget_before_minor INTEGER NOT NULL CHECK (budget_before_minor >= 0),
  budget_after_minor  INTEGER NOT NULL CHECK (budget_after_minor >= 0),
  debt_only           INTEGER NOT NULL DEFAULT 1 CHECK (debt_only IN (0, 1)),
  reason              TEXT NOT NULL CHECK (reason <> ''),
  authorized_by       TEXT NOT NULL CHECK (authorized_by <> ''),
  created_at          INTEGER NOT NULL CHECK (created_at >= 0),
  CHECK (budget_after_minor = budget_before_minor - amount_minor)
);
CREATE INDEX promo_grant_ledger_net_time ON promo_grant_ledger(network_id, created_at, id);
CREATE INDEX promo_grant_ledger_member ON promo_grant_ledger(network_id, member_id, created_at);

CREATE TRIGGER promo_grant_ledger_no_update BEFORE UPDATE ON promo_grant_ledger
BEGIN SELECT RAISE(ABORT, 'promo_grant_ledger is append-only'); END;

CREATE TRIGGER promo_grant_ledger_no_delete BEFORE DELETE ON promo_grant_ledger
BEGIN SELECT RAISE(ABORT, 'promo_grant_ledger is append-only'); END;
