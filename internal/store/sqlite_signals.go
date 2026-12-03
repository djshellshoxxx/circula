package store

import (
	"database/sql"
	"errors"
)

// SEC-026 activity signals. Windows are fixed periods counted from the Unix
// epoch: an event at instant t (UTC milliseconds) falls in window
// floor(t / window) * window. Every query is scoped by network_id.

func windowMS(w SignalWindow) (win, from, until int64) {
	win = w.Window.Milliseconds()
	if win < 1 {
		win = 1
	}
	return win, ms(w.From), ms(w.Until)
}

func (t *txImpl) signalCounts(q string, args ...any) ([]SignalCount, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SignalCount
	for rows.Next() {
		var c SignalCount
		var other sql.NullString
		var start int64
		if err := rows.Scan(&c.MemberID, &other, &start, &c.Count); err != nil {
			return nil, err
		}
		c.OtherMemberID, c.WindowStart = other.String, fromMS(start)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ProposalBursts groups the network's trade proposals by proposer and fixed
// window (tx_trade_proposed_at). Every proposal counts whatever happened to it
// later: accepted, declined, cancelled or expired.
func (t *txImpl) ProposalBursts(netID string, w SignalWindow) ([]SignalCount, error) {
	win, from, until := windowMS(w)
	return t.signalCounts(`SELECT created_by, NULL, (proposed_at / ?) * ? AS ws, COUNT(*) AS n
		FROM transactions
		WHERE network_id = ? AND kind = 'trade' AND created_by IS NOT NULL
		  AND proposed_at >= ? AND proposed_at <= ?
		GROUP BY created_by, ws HAVING n > ?
		ORDER BY ws, created_by`, win, win, netID, from, until, w.Threshold)
}

// ReciprocalTrades groups the network's completed trades by unordered member
// pair and fixed window of completion (tx_trade_completed_at). A trade that
// was later disputed or reversed still counts: it was completed. A pair
// qualifies only with trades in both directions in the same window.
func (t *txImpl) ReciprocalTrades(netID string, w SignalWindow) ([]SignalCount, error) {
	win, from, until := windowMS(w)
	return t.signalCounts(`SELECT MIN(pa.member_id, pe.member_id) AS a, MAX(pa.member_id, pe.member_id) AS b,
		  (x.completed_at / ?) * ? AS ws, COUNT(*) AS n
		FROM transactions x
		JOIN accounts pa ON pa.network_id = x.network_id AND pa.id = x.payer_account_id
		JOIN accounts pe ON pe.network_id = x.network_id AND pe.id = x.payee_account_id
		WHERE x.network_id = ? AND x.kind = 'trade' AND x.completed_at IS NOT NULL
		  AND x.completed_at >= ? AND x.completed_at <= ?
		  AND pa.member_id IS NOT NULL AND pe.member_id IS NOT NULL AND pa.member_id <> pe.member_id
		GROUP BY a, b, ws
		HAVING n > ? AND SUM(pa.member_id < pe.member_id) BETWEEN 1 AND n - 1
		ORDER BY ws, a, b`, win, win, netID, from, until, w.Threshold)
}

// RecordActivitySignal inserts sig or raises the observed count of the row
// for the same network, kind, members and window. Units of work are
// serialised, so the read and the write cannot interleave with another run.
func (t *txImpl) RecordActivitySignal(sig ActivitySignal) (bool, error) {
	var id string
	var observed int
	err := t.row(`SELECT id, observed FROM activity_signals
		WHERE network_id = ? AND kind = ? AND member_id = ? AND other_member_id IS ? AND window_start = ? AND window_end = ?`,
		sig.NetworkID, sig.Kind, sig.MemberID, nullStr(sig.OtherMemberID), ms(sig.WindowStart), ms(sig.WindowEnd)).Scan(&id, &observed)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = t.exec(`INSERT INTO activity_signals(id,network_id,kind,member_id,other_member_id,window_start,window_end,
			threshold,observed,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			sig.ID, sig.NetworkID, sig.Kind, sig.MemberID, nullStr(sig.OtherMemberID), ms(sig.WindowStart), ms(sig.WindowEnd),
			sig.Threshold, sig.Observed, ms(sig.CreatedAt), ms(sig.CreatedAt))
		return err == nil, err
	case err != nil:
		return false, mapErr(err)
	case sig.Observed > observed:
		_, err = t.exec(`UPDATE activity_signals SET observed = ?, updated_at = MAX(updated_at, ?) WHERE network_id = ? AND id = ?`,
			sig.Observed, ms(sig.UpdatedAt), sig.NetworkID, id)
		return false, err
	}
	return false, nil
}

const signalCols = `id, network_id, kind, member_id, other_member_id, window_start, window_end, threshold, observed, created_at, updated_at`

// ListActivitySignals pages the network's signals newest first by id
// (activity_signals_list).
func (t *txImpl) ListActivitySignals(netID string, f SignalFilter) ([]*ActivitySignal, error) {
	q := `SELECT ` + signalCols + ` FROM activity_signals WHERE network_id = ?`
	args := []any{netID}
	if f.ExcludeMemberID != "" {
		q += ` AND member_id <> ? AND (other_member_id IS NULL OR other_member_id <> ?)`
		args = append(args, f.ExcludeMemberID, f.ExcludeMemberID)
	}
	if f.AfterID != "" {
		q += ` AND id < ?`
		args = append(args, f.AfterID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limitOf(f.Limit))
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*ActivitySignal
	for rows.Next() {
		var s ActivitySignal
		var other sql.NullString
		var ws, we, created, updated int64
		if err := rows.Scan(&s.ID, &s.NetworkID, &s.Kind, &s.MemberID, &other, &ws, &we, &s.Threshold, &s.Observed,
			&created, &updated); err != nil {
			return nil, err
		}
		s.OtherMemberID = other.String
		s.WindowStart, s.WindowEnd, s.CreatedAt, s.UpdatedAt = fromMS(ws), fromMS(we), fromMS(created), fromMS(updated)
		out = append(out, &s)
	}
	return out, rows.Err()
}
