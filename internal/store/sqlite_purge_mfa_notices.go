package store

import "time"

// DeleteExpiredMFAChallenges removes up to limit MFA login challenges that
// expired at or before now, or were already used at or before now (SEC-007).
func (t *txImpl) DeleteExpiredMFAChallenges(now time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	nowMS := ms(now)
	res, err := t.exec(`DELETE FROM mfa_challenges WHERE id_hash IN
		(SELECT id_hash FROM mfa_challenges WHERE expires_at <= ? OR (used_at IS NOT NULL AND used_at <= ?) LIMIT ?)`,
		nowMS, nowMS, limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteSeenSecurityNoticesBefore removes up to limit acknowledged security
// notices whose seen_at is strictly before cutoff; unseen notices are kept (SEC-012).
func (t *txImpl) DeleteSeenSecurityNoticesBefore(before time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	res, err := t.exec(`DELETE FROM security_notices WHERE id IN
		(SELECT id FROM security_notices WHERE seen_at IS NOT NULL AND seen_at < ? LIMIT ?)`,
		ms(before), limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
