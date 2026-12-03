-- 0028_write_off: a pending administrator adjustment may be a write-off of a
-- negative balance (GOV-018). The flag is part of the immutable request body.
-- Forward-only; existing requests are not write-offs.

ALTER TABLE pending_adjustments ADD COLUMN write_off INTEGER NOT NULL DEFAULT 0 CHECK (write_off IN (0,1));

CREATE TRIGGER pending_write_off_immutable BEFORE UPDATE OF write_off ON pending_adjustments
WHEN NEW.write_off <> OLD.write_off
BEGIN SELECT RAISE(ABORT, 'pending_adjustments: write_off is immutable'); END;

CREATE TRIGGER pending_write_off_credit BEFORE INSERT ON pending_adjustments
WHEN NEW.write_off = 1 AND NEW.direction <> 'credit'
BEGIN SELECT RAISE(ABORT, 'pending_adjustments: a write-off is a credit'); END;
