package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

const bgNotifCols = `id,session_id,network_id,event_kind,scheduled_for,delay_condition,approved_by_second_operator,delivered_at,created_at`

func scanBGNotif(r rowScanner) (*domain.BreakGlassNotification, error) {
	var n domain.BreakGlassNotification
	var sched, created int64
	var delivered sql.NullInt64
	if err := r.Scan(&n.ID, &n.SessionID, &n.NetworkID, &n.EventKind, &sched, &n.DelayCondition,
		&n.ApprovedBySecondOperator, &delivered, &created); err != nil {
		return nil, err
	}
	n.ScheduledFor, n.DeliveredAt, n.CreatedAt = fromMS(sched), ptrTime(delivered), fromMS(created)
	return &n, nil
}

func (t *txImpl) InsertBreakGlassNotification(n *domain.BreakGlassNotification) error {
	_, err := t.exec(`INSERT INTO break_glass_notifications(`+bgNotifCols+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		n.ID, n.SessionID, n.NetworkID, n.EventKind, ms(n.ScheduledFor), n.DelayCondition,
		n.ApprovedBySecondOperator, msPtr(n.DeliveredAt), ms(n.CreatedAt))
	return mapErr(err)
}

func (t *txImpl) GetPendingBreakGlassOpenNotice(sessionID string) (*domain.BreakGlassNotification, error) {
	n, err := scanBGNotif(t.row(`SELECT `+bgNotifCols+` FROM break_glass_notifications
		WHERE session_id = ? AND event_kind = 'opened' AND delivered_at IS NULL
		ORDER BY created_at DESC LIMIT 1`, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return n, nil
}

func (t *txImpl) DueBreakGlassNotifications(now time.Time, limit int) ([]*domain.BreakGlassNotification, error) {
	rows, err := t.query(`SELECT `+bgNotifCols+` FROM break_glass_notifications
		WHERE delivered_at IS NULL AND scheduled_for <= ?
		ORDER BY scheduled_for ASC, id ASC LIMIT ?`, ms(now), limitOf(limit))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.BreakGlassNotification
	for rows.Next() {
		n, err := scanBGNotif(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (t *txImpl) MarkBreakGlassNotificationDelivered(id string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE break_glass_notifications SET delivered_at = ? WHERE id = ? AND delivered_at IS NULL`,
		ms(at), id)
	if err != nil {
		return false, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) CountPendingBreakGlassNotices(sessionID string) (int, error) {
	var n int
	err := t.row(`SELECT COUNT(*) FROM break_glass_notifications WHERE session_id = ? AND delivered_at IS NULL`, sessionID).Scan(&n)
	return n, err
}

const bgReportCols = `id,session_id,network_id,author_operator,actions_summary,data_accessed_summary,remediation_status,follow_up_notes,submitted_at`

func scanBGReport(r rowScanner) (*domain.BreakGlassReport, error) {
	var rep domain.BreakGlassReport
	var submitted int64
	if err := r.Scan(&rep.ID, &rep.SessionID, &rep.NetworkID, &rep.AuthorOperator, &rep.ActionsSummary,
		&rep.DataAccessedSummary, &rep.RemediationStatus, &rep.FollowUpNotes, &submitted); err != nil {
		return nil, err
	}
	rep.SubmittedAt = fromMS(submitted)
	return &rep, nil
}

func (t *txImpl) InsertBreakGlassReport(r *domain.BreakGlassReport) error {
	_, err := t.exec(`INSERT INTO break_glass_reports(`+bgReportCols+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		r.ID, r.SessionID, r.NetworkID, r.AuthorOperator, r.ActionsSummary, r.DataAccessedSummary,
		r.RemediationStatus, r.FollowUpNotes, ms(r.SubmittedAt))
	return mapErr(err)
}

func (t *txImpl) GetBreakGlassReport(sessionID string) (*domain.BreakGlassReport, error) {
	rep, err := scanBGReport(t.row(`SELECT `+bgReportCols+` FROM break_glass_reports WHERE session_id = ?`, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return rep, nil
}

const bgReviewCols = `id,session_id,network_id,reviewer_type,reviewer_label,COALESCE(reviewer_member_id,''),outcome,findings,reviewed_at`

func scanBGReview(r rowScanner) (*domain.BreakGlassReview, error) {
	var rev domain.BreakGlassReview
	var reviewed int64
	if err := r.Scan(&rev.ID, &rev.SessionID, &rev.NetworkID, &rev.ReviewerType, &rev.ReviewerLabel,
		&rev.ReviewerMemberID, &rev.Outcome, &rev.Findings, &reviewed); err != nil {
		return nil, err
	}
	rev.ReviewedAt = fromMS(reviewed)
	return &rev, nil
}

func (t *txImpl) InsertBreakGlassReview(r *domain.BreakGlassReview) error {
	_, err := t.exec(`INSERT INTO break_glass_reviews(id,session_id,network_id,reviewer_type,reviewer_label,reviewer_member_id,outcome,findings,reviewed_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		r.ID, r.SessionID, r.NetworkID, r.ReviewerType, r.ReviewerLabel, nullStr(r.ReviewerMemberID),
		r.Outcome, r.Findings, ms(r.ReviewedAt))
	return mapErr(err)
}

func (t *txImpl) ListBreakGlassReviews(sessionID string) ([]*domain.BreakGlassReview, error) {
	rows, err := t.query(`SELECT `+bgReviewCols+` FROM break_glass_reviews
		WHERE session_id = ? ORDER BY reviewed_at ASC, id ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.BreakGlassReview
	for rows.Next() {
		rev, err := scanBGReview(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}

func (t *txImpl) CountBreakGlassOpenedSince(netID string, since time.Time) (int, error) {
	var n int
	err := t.row(`SELECT COUNT(*) FROM break_glass_sessions WHERE network_id = ? AND opened_at >= ?`, netID, ms(since)).Scan(&n)
	return n, err
}

func (t *txImpl) ListOverdueUnreportedBreakGlass(netID string, closedBefore time.Time) ([]*domain.BreakGlassSession, error) {
	return t.listBG(`SELECT s.id,s.network_id,s.operator_label,s.reason,s.opened_at,s.expires_at,s.closed_at,s.closed_reason
		FROM break_glass_sessions s
		LEFT JOIN break_glass_reports r ON r.session_id = s.id
		WHERE s.network_id = ?
		  AND r.id IS NULL
		  AND COALESCE(s.closed_at, s.expires_at) <= ?
		ORDER BY COALESCE(s.closed_at, s.expires_at) ASC, s.id ASC`, netID, ms(closedBefore))
}

func (t *txImpl) LatestEndedBreakGlass(netID string, now time.Time) (*domain.BreakGlassSession, error) {
	b, err := scanBG(t.row(`SELECT `+bgCols+` FROM break_glass_sessions
		WHERE network_id = ? AND (closed_at IS NOT NULL OR expires_at <= ?)
		ORDER BY COALESCE(closed_at, expires_at) DESC, id DESC LIMIT 1`, netID, ms(now)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return b, nil
}
