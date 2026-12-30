package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// Administrator recovery requests (GOV-021). Every transition is a
// compare-and-set on the current status; migration triggers keep the subject
// immutable and the states final.

const arCols = `id,network_id,requester_member_id,status,requested_at,expires_at,first_operator,first_reason,
	first_approved_at,closed_by,closed_reason,closed_at,COALESCE(role_assignment_id,''),
	second_operator,second_reason,second_approved_at,objection_ends_at`

// arOpen lists the statuses that can still be decided (domain.AdminRecoveryRequest.Open).
const arOpen = `('requested','approved','objection_period')`

func scanAdminRecovery(r rowScanner) (*domain.AdminRecoveryRequest, error) {
	var a domain.AdminRecoveryRequest
	var status string
	var requested, expires int64
	var first, closed, second, ends sql.NullInt64
	if err := r.Scan(&a.ID, &a.NetworkID, &a.RequesterID, &status, &requested, &expires, &a.FirstOperator, &a.FirstReason,
		&first, &a.ClosedBy, &a.ClosedReason, &closed, &a.RoleAssignment,
		&a.SecondOperator, &a.SecondReason, &second, &ends); err != nil {
		return nil, err
	}
	a.Status = domain.AdminRecoveryStatus(status)
	a.RequestedAt, a.ExpiresAt = fromMS(requested), fromMS(expires)
	a.FirstApprovedAt, a.ClosedAt = ptrTime(first), ptrTime(closed)
	a.SecondApprovedAt, a.ObjectionEndsAt = ptrTime(second), ptrTime(ends)
	return &a, nil
}

func (t *txImpl) InsertAdminRecovery(r *domain.AdminRecoveryRequest) error {
	_, err := t.exec(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,status,requested_at,expires_at)
		VALUES (?,?,?,?,?,?)`, r.ID, r.NetworkID, r.RequesterID, string(r.Status), ms(r.RequestedAt), ms(r.ExpiresAt))
	return err
}

func (t *txImpl) GetAdminRecovery(id string) (*domain.AdminRecoveryRequest, error) {
	a, err := scanAdminRecovery(t.row(`SELECT `+arCols+` FROM admin_recovery_requests WHERE id = ?`, id))
	return a, notFound(err, "recovery request")
}

func (t *txImpl) listAdminRecovery(q string, args ...any) ([]*domain.AdminRecoveryRequest, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.AdminRecoveryRequest
	for rows.Next() {
		a, err := scanAdminRecovery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (t *txImpl) ListAdminRecovery(netID string, openOnly bool, afterID string, limit int) ([]*domain.AdminRecoveryRequest, error) {
	q, args := `SELECT `+arCols+` FROM admin_recovery_requests WHERE 1 = 1`, []any{}
	if netID != "" {
		q += ` AND network_id = ?`
		args = append(args, netID)
	}
	if openOnly {
		q += ` AND status IN ` + arOpen
	}
	if afterID != "" {
		q += ` AND id < ?`
		args = append(args, afterID)
	}
	return t.listAdminRecovery(q+` ORDER BY id DESC LIMIT ?`, append(args, limitOf(limit))...)
}

func (t *txImpl) ApproveAdminRecoveryFirst(id, operator, reason string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE admin_recovery_requests SET status = 'approved', first_operator = ?, first_reason = ?,
		first_approved_at = ? WHERE id = ? AND status = 'requested'`, operator, reason, ms(at), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ApproveAdminRecoverySecond moves an approved request into its objection period:
// the second approval and the window's end are recorded once, in the same write.
func (t *txImpl) ApproveAdminRecoverySecond(id, operator, reason string, at, endsAt time.Time) (bool, error) {
	res, err := t.exec(`UPDATE admin_recovery_requests SET status = 'objection_period', second_operator = ?, second_reason = ?,
		second_approved_at = ?, objection_ends_at = ? WHERE id = ? AND status = 'approved'`,
		operator, reason, ms(at), ms(endsAt), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) CloseAdminRecovery(id string, from, to domain.AdminRecoveryStatus, by, reason string, at time.Time, roleAssignmentID string) (bool, error) {
	res, err := t.exec(`UPDATE admin_recovery_requests SET status = ?, closed_by = ?, closed_reason = ?, closed_at = ?,
		role_assignment_id = ? WHERE id = ? AND status = ?`,
		string(to), by, reason, ms(at), nullStr(roleAssignmentID), id, string(from))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) GetOpenAdminRecovery(netID, memberID string) (*domain.AdminRecoveryRequest, error) {
	a, err := scanAdminRecovery(t.row(`SELECT `+arCols+` FROM admin_recovery_requests
		WHERE network_id = ? AND requester_member_id = ? AND status IN `+arOpen, netID, memberID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return a, mapErr(err)
}

func (t *txImpl) ExpiredOpenAdminRecovery(now time.Time, afterID string, limit int) ([]*domain.AdminRecoveryRequest, error) {
	// An objection period is due 7 days (domain.AdminRecoveryFinalizeWindow) after its window ends.
	return t.listAdminRecovery(`SELECT `+arCols+` FROM admin_recovery_requests
		WHERE id > ? AND ((status IN ('requested','approved') AND expires_at <= ?)
			OR (status = 'objection_period' AND objection_ends_at + 604800000 <= ?))
		ORDER BY id LIMIT ?`, afterID, ms(now), ms(now), limitOf(limit))
}

// InsertAdminRecoveryTerm records the term of a finalised appointment. The
// schema refuses anything but an applied recovery's own administrator role.
func (t *txImpl) InsertAdminRecoveryTerm(a *domain.AdminRecoveryTerm) error {
	_, err := t.exec(`INSERT INTO admin_recovery_terms(id,network_id,request_id,member_id,role_assignment_id,applied_at,term_ends_at)
		VALUES (?,?,?,?,?,?,?)`,
		a.ID, a.NetworkID, a.RequestID, a.MemberID, a.RoleAssignmentID, ms(a.AppliedAt), ms(a.TermEndsAt))
	return err
}

func (t *txImpl) EndedAdminRecoveryTerms(now time.Time, afterID string, limit int) ([]*domain.AdminRecoveryTerm, error) {
	rows, err := t.query(`SELECT term.id, term.network_id, term.request_id, term.member_id, term.role_assignment_id,
		term.applied_at, term.term_ends_at FROM admin_recovery_terms term
		JOIN role_assignments r ON r.id = term.role_assignment_id
		WHERE term.term_ends_at <= ? AND r.revoked_at IS NULL AND term.id > ?
		ORDER BY term.id LIMIT ?`, ms(now), afterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.AdminRecoveryTerm
	for rows.Next() {
		var a domain.AdminRecoveryTerm
		var applied, ends int64
		if err := rows.Scan(&a.ID, &a.NetworkID, &a.RequestID, &a.MemberID, &a.RoleAssignmentID, &applied, &ends); err != nil {
			return nil, err
		}
		a.AppliedAt, a.TermEndsAt = fromMS(applied), fromMS(ends)
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (t *txImpl) ListActiveAdminRecoveryTerms(netID string, now time.Time) ([]*domain.AdminRecoveryTerm, error) {
	rows, err := t.query(`SELECT term.id, term.network_id, term.request_id, term.member_id, term.role_assignment_id,
		term.applied_at, term.term_ends_at FROM admin_recovery_terms term
		JOIN role_assignments r ON r.id = term.role_assignment_id
		WHERE term.network_id = ? AND term.term_ends_at > ? AND r.revoked_at IS NULL
		ORDER BY term.term_ends_at ASC, term.id ASC`, netID, ms(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.AdminRecoveryTerm
	for rows.Next() {
		var a domain.AdminRecoveryTerm
		var applied, ends int64
		if err := rows.Scan(&a.ID, &a.NetworkID, &a.RequestID, &a.MemberID, &a.RoleAssignmentID, &applied, &ends); err != nil {
			return nil, err
		}
		a.AppliedAt, a.TermEndsAt = fromMS(applied), fromMS(ends)
		out = append(out, &a)
	}
	return out, rows.Err()
}
