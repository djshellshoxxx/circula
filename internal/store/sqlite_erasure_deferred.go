package store

import (
	"database/sql"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

func (t *txImpl) InsertErasureDeferral(d *domain.ErasureDeferral) error {
	_, err := t.exec(`INSERT INTO erasure_deferrals(id,network_id,member_id,person_id,requested_at,reason_code,requested_by)
		VALUES (?,?,?,?,?,?,?)`, d.ID, d.NetworkID, d.MemberID, d.PersonID, ms(d.RequestedAt), d.ReasonCode, d.RequestedBy)
	return err
}

// erasureDeferralCols selects the effective requester kind: a self supersession
// (migration 0034) overrides the kind the deferral was recorded with.
const erasureDeferralCols = `d.id, d.network_id, d.member_id, d.person_id, d.requested_at, d.reason_code,
	COALESCE((SELECT s.superseded_by FROM erasure_deferral_supersessions s WHERE s.deferral_id = d.id), d.requested_by)`

func scanErasureDeferral(row interface{ Scan(...any) error }) (*domain.ErasureDeferral, error) {
	var d domain.ErasureDeferral
	var at int64
	if err := row.Scan(&d.ID, &d.NetworkID, &d.MemberID, &d.PersonID, &at, &d.ReasonCode, &d.RequestedBy); err != nil {
		return nil, err
	}
	d.RequestedAt = fromMS(at)
	return &d, nil
}

func (t *txImpl) GetPendingErasureDeferral(netID, memberID string) (*domain.ErasureDeferral, error) {
	d, err := scanErasureDeferral(t.row(`SELECT `+erasureDeferralCols+` FROM erasure_deferrals d
		WHERE d.network_id = ? AND d.member_id = ?
		AND NOT EXISTS (SELECT 1 FROM erasure_deferral_outcomes o WHERE o.deferral_id = d.id)`, netID, memberID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return d, nil
}

func (t *txImpl) ListPendingErasureDeferrals() ([]domain.ErasureDeferral, error) {
	rows, err := t.query(`SELECT ` + erasureDeferralCols + ` FROM erasure_deferrals d
		WHERE NOT EXISTS (SELECT 1 FROM erasure_deferral_outcomes o WHERE o.deferral_id = d.id)
		ORDER BY d.requested_at, d.id`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.ErasureDeferral
	for rows.Next() {
		d, err := scanErasureDeferral(rows)
		if err != nil {
			return nil, mapErr(err)
		}
		out = append(out, *d)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) SupersedeErasureDeferral(deferralID string, at time.Time) error {
	_, err := t.exec(`INSERT INTO erasure_deferral_supersessions(deferral_id,superseded_by,superseded_at) VALUES (?,'self',?)`,
		deferralID, ms(at))
	return mapErr(err)
}

func (t *txImpl) MarkErasureDeferralDone(deferralID string, at time.Time) error {
	_, err := t.exec(`INSERT INTO erasure_deferral_outcomes(deferral_id,outcome,done_at) VALUES (?,'done',?)`, deferralID, ms(at))
	return err
}
