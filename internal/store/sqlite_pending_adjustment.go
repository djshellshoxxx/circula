package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

const pendCols = `id,network_id,proposer_member_id,target_member_id,amount,direction,reason,status,created_at,expires_at,
	COALESCE(decided_by,''),decided_at,COALESCE(tx_id,''),COALESCE(related_tx_id,''),write_off`

func scanPending(r rowScanner) (*domain.PendingAdjustment, error) {
	var p domain.PendingAdjustment
	var created, exp int64
	var dec sql.NullInt64
	var wo int
	var st string
	if err := r.Scan(&p.ID, &p.NetworkID, &p.Proposer, &p.Target, &p.Amount, &p.Direction, &p.Reason, &st,
		&created, &exp, &p.DecidedBy, &dec, &p.TxID, &p.RelatedTxID, &wo); err != nil {
		return nil, err
	}
	p.Status, p.WriteOff = domain.PendingStatus(st), wo == 1
	p.CreatedAt, p.ExpiresAt, p.DecidedAt = fromMS(created), fromMS(exp), ptrTime(dec)
	return &p, nil
}

func (t *txImpl) InsertPendingAdjustment(p *domain.PendingAdjustment) error {
	_, err := t.exec(`INSERT INTO pending_adjustments(id,network_id,proposer_member_id,target_member_id,amount,direction,reason,status,created_at,expires_at,related_tx_id,write_off)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, p.ID, p.NetworkID, p.Proposer, p.Target, p.Amount, p.Direction, p.Reason,
		string(domain.PendingOpen), ms(p.CreatedAt), ms(p.ExpiresAt), nullStr(p.RelatedTxID), b2i(p.WriteOff))
	return err
}

func (t *txImpl) GetPendingAdjustment(netID, id string) (*domain.PendingAdjustment, error) {
	p, err := scanPending(t.row(`SELECT `+pendCols+` FROM pending_adjustments WHERE network_id = ? AND id = ?`, netID, id))
	return p, notFound(err, "adjustment request")
}

func (t *txImpl) ListPendingAdjustments(netID string, statuses []domain.PendingStatus, afterID string, limit int) ([]*domain.PendingAdjustment, error) {
	q := `SELECT ` + pendCols + ` FROM pending_adjustments WHERE network_id = ?`
	args := []any{netID}
	if len(statuses) > 0 {
		in, a := inClause(statuses)
		q += ` AND status IN ` + in
		args = append(args, a...)
	}
	if afterID != "" {
		q += ` AND id < ?`
		args = append(args, afterID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limitOf(limit))
	return t.listPending(q, args)
}

func (t *txImpl) listPending(q string, args []any) ([]*domain.PendingAdjustment, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.PendingAdjustment
	for rows.Next() {
		p, err := scanPending(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (t *txImpl) DecidePendingAdjustment(netID, id string, to domain.PendingStatus, by string, at time.Time, txID string) (bool, error) {
	var byV, txV any
	if by != "" {
		byV = by
	}
	if txID != "" {
		txV = txID
	}
	res, err := t.exec(`UPDATE pending_adjustments SET status = ?, decided_by = ?, decided_at = ?, tx_id = ?
		WHERE network_id = ? AND id = ? AND status = 'pending'`, string(to), byV, ms(at), txV, netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// SumDirectAdjustments counts an adjustment from its posting instant: one
// posted exactly at since is outside the window. A transaction linked from
// pending_adjustments.tx_id was posted on a second administrator's approval
// and is excluded, as is a write-off (GOV-018, D14: its audit event
// adjustment.written_off targets the transaction). Reversals count only when their original is an adjustment.
func (t *txImpl) SumDirectAdjustments(netID, memberID string, since time.Time) (int64, error) {
	var sum int64
	err := t.row(`SELECT COALESCE(SUM(t.amount), 0) FROM transactions t
		WHERE t.network_id = ? AND t.created_by = ? AND t.completed_at > ?
		AND ((t.kind = 'adjustment' AND NOT EXISTS (SELECT 1 FROM pending_adjustments pa
				WHERE pa.network_id = t.network_id AND pa.tx_id = t.id)
			AND NOT EXISTS (SELECT 1 FROM audit_events ae
				WHERE ae.network_id = t.network_id AND ae.action = 'adjustment.written_off' AND ae.target_id = t.id))
			OR (t.kind = 'reversal' AND EXISTS (SELECT 1 FROM transactions o
				WHERE o.network_id = t.network_id AND o.id = t.original_tx_id AND o.kind = 'adjustment')))`,
		netID, memberID, ms(since)).Scan(&sum)
	return sum, err
}

func (t *txImpl) ListExpiredPendingAdjustments(now time.Time, limit int, excludedNetworkIDs []string) ([]*domain.PendingAdjustment, error) {
	q := `SELECT ` + pendCols + ` FROM pending_adjustments WHERE status = 'pending' AND expires_at <= ?`
	args := []any{ms(now)}
	if len(excludedNetworkIDs) > 0 {
		// One parameter keeps large freeze sets within SQLite's variable limit.
		excluded, err := json.Marshal(excludedNetworkIDs)
		if err != nil {
			return nil, err
		}
		q += ` AND network_id NOT IN (SELECT value FROM json_each(?))`
		args = append(args, string(excluded))
	}
	q += ` ORDER BY expires_at, id LIMIT ?`
	args = append(args, limitOf(limit))
	return t.listPending(q, args)
}
