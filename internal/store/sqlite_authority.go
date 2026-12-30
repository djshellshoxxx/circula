package store

import (
	"database/sql"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

const opIDCols = `id,label,status,registered_at,revoked_at,revoked_reason`

func scanOperatorIdentity(r rowScanner) (*domain.OperatorIdentity, error) {
	var o domain.OperatorIdentity
	var status string
	var reg int64
	var rev sql.NullInt64
	if err := r.Scan(&o.ID, &o.Label, &status, &reg, &rev, &o.RevokedReason); err != nil {
		return nil, err
	}
	o.Status = domain.OperatorIdentityStatus(status)
	o.RegisteredAt = fromMS(reg)
	o.RevokedAt = ptrTime(rev)
	return &o, nil
}

func (t *txImpl) InsertOperatorIdentity(op *domain.OperatorIdentity) error {
	_, err := t.exec(`INSERT INTO operator_identities(`+opIDCols+`) VALUES (?,?,?,?,?,?)`,
		op.ID, op.Label, string(op.Status), ms(op.RegisteredAt), msPtr(op.RevokedAt), op.RevokedReason)
	return err
}

func (t *txImpl) GetOperatorIdentityByLabel(label string) (*domain.OperatorIdentity, error) {
	o, err := scanOperatorIdentity(t.row(`SELECT `+opIDCols+` FROM operator_identities WHERE label = ? COLLATE NOCASE`, label))
	return o, notFound(err, "operator identity")
}

func (t *txImpl) ListOperatorIdentities(activeOnly bool) ([]*domain.OperatorIdentity, error) {
	q := `SELECT ` + opIDCols + ` FROM operator_identities`
	if activeOnly {
		q += ` WHERE status = 'active'`
	}
	q += ` ORDER BY registered_at ASC, id ASC`
	rows, err := t.query(q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.OperatorIdentity
	for rows.Next() {
		o, err := scanOperatorIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (t *txImpl) RevokeOperatorIdentity(id string, at time.Time, reason string) (bool, error) {
	res, err := t.exec(`UPDATE operator_identities SET status = 'revoked', revoked_at = ?, revoked_reason = ? WHERE id = ? AND status = 'active'`,
		ms(at), reason, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

const opAuthReqCols = `id,network_id,operation,target_ref,params_hash,reason,proposed_by,required_approvals,total_operators,single_operator_mode,status,created_at,expires_at,decided_at,consumed_at,consumed_by`

func scanOperatorAuthRequest(r rowScanner) (*domain.OperatorAuthRequest, error) {
	var req domain.OperatorAuthRequest
	var op, status string
	var single int
	var created, expires int64
	var decided, consumed sql.NullInt64
	if err := r.Scan(&req.ID, &req.NetworkID, &op, &req.TargetRef, &req.ParamsHash, &req.Reason, &req.ProposedBy,
		&req.RequiredApprovals, &req.TotalOperators, &single, &status, &created, &expires, &decided, &consumed, &req.ConsumedBy); err != nil {
		return nil, err
	}
	req.Operation = domain.OperatorAuthOperation(op)
	req.SingleOperatorMode = single == 1
	req.Status = domain.OperatorAuthStatus(status)
	req.CreatedAt, req.ExpiresAt = fromMS(created), fromMS(expires)
	req.DecidedAt, req.ConsumedAt = ptrTime(decided), ptrTime(consumed)
	return &req, nil
}

func (t *txImpl) InsertOperatorAuthRequest(r *domain.OperatorAuthRequest) error {
	_, err := t.exec(`INSERT INTO operator_auth_requests(`+opAuthReqCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.NetworkID, string(r.Operation), r.TargetRef, r.ParamsHash, r.Reason, r.ProposedBy,
		r.RequiredApprovals, r.TotalOperators, b2i(r.SingleOperatorMode), string(r.Status),
		ms(r.CreatedAt), ms(r.ExpiresAt), msPtr(r.DecidedAt), msPtr(r.ConsumedAt), r.ConsumedBy)
	return err
}

func (t *txImpl) GetOperatorAuthRequest(id string) (*domain.OperatorAuthRequest, error) {
	r, err := scanOperatorAuthRequest(t.row(`SELECT `+opAuthReqCols+` FROM operator_auth_requests WHERE id = ?`, id))
	return r, notFound(err, "operator authorization request")
}

func (t *txImpl) listOperatorAuthRequests(q string, args ...any) ([]*domain.OperatorAuthRequest, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.OperatorAuthRequest
	for rows.Next() {
		r, err := scanOperatorAuthRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (t *txImpl) ListOperatorAuthRequests(netID string, status domain.OperatorAuthStatus, afterID string, limit int) ([]*domain.OperatorAuthRequest, error) {
	q, args := `SELECT `+opAuthReqCols+` FROM operator_auth_requests WHERE 1 = 1`, []any{}
	if netID != "" {
		q += ` AND network_id = ?`
		args = append(args, netID)
	}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, string(status))
	}
	if afterID != "" {
		q += ` AND id < ?`
		args = append(args, afterID)
	}
	return t.listOperatorAuthRequests(q+` ORDER BY id DESC LIMIT ?`, append(args, limitOf(limit))...)
}

func (t *txImpl) ExpiredOpenOperatorAuthRequests(now time.Time, limit int) ([]*domain.OperatorAuthRequest, error) {
	return t.listOperatorAuthRequests(`SELECT `+opAuthReqCols+` FROM operator_auth_requests
		WHERE status IN ('pending','approved') AND expires_at <= ? ORDER BY id LIMIT ?`, ms(now), limitOf(limit))
}

func (t *txImpl) TransitionOperatorAuthRequest(id string, from, to domain.OperatorAuthStatus, decidedAt, consumedAt *time.Time, consumedBy string) (bool, error) {
	res, err := t.exec(`UPDATE operator_auth_requests
		SET status = ?,
		    decided_at = COALESCE(decided_at, ?),
		    consumed_at = COALESCE(consumed_at, ?),
		    consumed_by = CASE WHEN ? <> '' THEN ? ELSE consumed_by END
		WHERE id = ? AND status = ?`,
		string(to), msPtr(decidedAt), msPtr(consumedAt), consumedBy, consumedBy, id, string(from))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) InsertOperatorAuthApproval(a *domain.OperatorAuthApproval, operatorNorm string) error {
	_, err := t.exec(`INSERT INTO operator_auth_approvals(id,request_id,operator_label,operator_norm,decision,reason,decided_at) VALUES (?,?,?,?,?,?,?)`,
		a.ID, a.RequestID, a.OperatorLabel, operatorNorm, a.Decision, a.Reason, ms(a.DecidedAt))
	return err
}

func (t *txImpl) ListOperatorAuthApprovals(requestID string) ([]*domain.OperatorAuthApproval, error) {
	rows, err := t.query(`SELECT id,request_id,operator_label,decision,reason,decided_at FROM operator_auth_approvals
		WHERE request_id = ? ORDER BY decided_at ASC, id ASC`, requestID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.OperatorAuthApproval
	for rows.Next() {
		var a domain.OperatorAuthApproval
		var decided int64
		if err := rows.Scan(&a.ID, &a.RequestID, &a.OperatorLabel, &a.Decision, &a.Reason, &decided); err != nil {
			return nil, err
		}
		a.DecidedAt = fromMS(decided)
		out = append(out, &a)
	}
	return out, rows.Err()
}

const delCols = `id,network_id,grantee_member_id,granted_by_member_id,scope,reason,granted_at,expires_at,revoked_at,revoked_by,revoke_reason`

func scanDelegation(r rowScanner) (*domain.AuthorityDelegation, error) {
	var d domain.AuthorityDelegation
	var scope string
	var granted, expires int64
	var revoked sql.NullInt64
	if err := r.Scan(&d.ID, &d.NetworkID, &d.GranteeMemberID, &d.GrantedByMemberID, &scope, &d.Reason,
		&granted, &expires, &revoked, &d.RevokedBy, &d.RevokeReason); err != nil {
		return nil, err
	}
	d.Scope = domain.DelegatedScope(scope)
	d.GrantedAt, d.ExpiresAt = fromMS(granted), fromMS(expires)
	d.RevokedAt = ptrTime(revoked)
	return &d, nil
}

func (t *txImpl) InsertDelegation(d *domain.AuthorityDelegation) error {
	_, err := t.exec(`INSERT INTO authority_delegations(`+delCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		d.ID, d.NetworkID, d.GranteeMemberID, d.GrantedByMemberID, string(d.Scope), d.Reason,
		ms(d.GrantedAt), ms(d.ExpiresAt), msPtr(d.RevokedAt), d.RevokedBy, d.RevokeReason)
	return err
}

func (t *txImpl) GetDelegation(netID, id string) (*domain.AuthorityDelegation, error) {
	d, err := scanDelegation(t.row(`SELECT `+delCols+` FROM authority_delegations WHERE network_id = ? AND id = ?`, netID, id))
	return d, notFound(err, "delegation")
}

func (t *txImpl) RevokeDelegation(netID, id, revokedBy, reason string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE authority_delegations SET revoked_at = ?, revoked_by = ?, revoke_reason = ?
		WHERE network_id = ? AND id = ? AND revoked_at IS NULL`,
		ms(at), revokedBy, reason, netID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) listDelegations(q string, args ...any) ([]*domain.AuthorityDelegation, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.AuthorityDelegation
	for rows.Next() {
		d, err := scanDelegation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (t *txImpl) ListDelegations(netID, granteeMemberID string, activeOnly bool, now time.Time, afterID string, limit int) ([]*domain.AuthorityDelegation, error) {
	q, args := `SELECT `+delCols+` FROM authority_delegations WHERE network_id = ?`, []any{netID}
	if granteeMemberID != "" {
		q += ` AND grantee_member_id = ?`
		args = append(args, granteeMemberID)
	}
	if activeOnly {
		q += ` AND revoked_at IS NULL AND expires_at > ?`
		args = append(args, ms(now))
	}
	if afterID != "" {
		q += ` AND id < ?`
		args = append(args, afterID)
	}
	return t.listDelegations(q+` ORDER BY id DESC LIMIT ?`, append(args, limitOf(limit))...)
}

func (t *txImpl) LiveDelegationScopes(netID, memberID string, now time.Time) ([]domain.DelegatedScope, error) {
	rows, err := t.query(`SELECT DISTINCT scope FROM authority_delegations
		WHERE network_id = ? AND grantee_member_id = ? AND revoked_at IS NULL AND expires_at > ?
		ORDER BY scope`, netID, memberID, ms(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.DelegatedScope
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, domain.DelegatedScope(s))
	}
	return out, rows.Err()
}

func (t *txImpl) ExpiredOpenDelegations(now time.Time, limit int) ([]*domain.AuthorityDelegation, error) {
	return t.listDelegations(`SELECT `+delCols+` FROM authority_delegations
		WHERE revoked_at IS NULL AND expires_at <= ? ORDER BY id LIMIT ?`, ms(now), limitOf(limit))
}
