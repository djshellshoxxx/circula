package store

import (
	"database/sql"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

const bgCols = `id,network_id,operator_label,reason,opened_at,expires_at,closed_at,closed_reason`

// bgSelect reads a session with its two-person state (DEC-014): the request's
// confirm-by time and the confirmation time, both NULL when absent.
const bgSelect = `SELECT s.id,s.network_id,s.operator_label,s.reason,s.opened_at,s.expires_at,s.closed_at,s.closed_reason,
	r.confirm_by, c.confirmed_at
	FROM break_glass_sessions s
	LEFT JOIN break_glass_requests r ON r.session_id = s.id
	LEFT JOIN break_glass_confirmations c ON c.session_id = s.id`

// bgConfirmed is the live-session condition on a session aliased s.
const bgConfirmed = `EXISTS (SELECT 1 FROM break_glass_confirmations c2 WHERE c2.session_id = s.id)`

func scanBG(r rowScanner) (*domain.BreakGlassSession, error) {
	var b domain.BreakGlassSession
	var opened, exp int64
	var closed, confirmBy, confirmed sql.NullInt64
	if err := r.Scan(&b.ID, &b.NetworkID, &b.OperatorLabel, &b.Reason, &opened, &exp, &closed, &b.ClosedReason,
		&confirmBy, &confirmed); err != nil {
		return nil, err
	}
	b.OpenedAt, b.ExpiresAt, b.ClosedAt = fromMS(opened), fromMS(exp), ptrTime(closed)
	b.ConfirmBy, b.ConfirmedAt = ptrTime(confirmBy), ptrTime(confirmed)
	return &b, nil
}

func (t *txImpl) InsertBreakGlass(b *domain.BreakGlassSession) error {
	_, err := t.exec(`INSERT INTO break_glass_sessions(`+bgCols+`) VALUES (?,?,?,?,?,?,?,?)`,
		b.ID, b.NetworkID, b.OperatorLabel, b.Reason, ms(b.OpenedAt), ms(b.ExpiresAt), msPtr(b.ClosedAt), b.ClosedReason)
	return err
}

func (t *txImpl) GetBreakGlass(id string) (*domain.BreakGlassSession, error) {
	b, err := scanBG(t.row(bgSelect+` WHERE s.id = ?`, id))
	return b, notFound(err, "break-glass session")
}

func (t *txImpl) CloseBreakGlass(id string, at time.Time, reason string) (bool, error) {
	res, err := t.exec(`UPDATE break_glass_sessions SET closed_at = ?, closed_reason = ? WHERE id = ? AND closed_at IS NULL`,
		ms(at), reason, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (t *txImpl) listBG(q string, args ...any) ([]*domain.BreakGlassSession, error) {
	rows, err := t.query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.BreakGlassSession
	for rows.Next() {
		b, err := scanBG(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (t *txImpl) ListBreakGlass(netID, afterID string, limit int) ([]*domain.BreakGlassSession, error) {
	q, args := bgSelect+` WHERE s.network_id = ?`, []any{netID}
	if afterID != "" {
		q += ` AND s.id < ?`
		args = append(args, afterID)
	}
	return t.listBG(q+` ORDER BY s.id DESC LIMIT ?`, append(args, limitOf(limit))...)
}

// LiveBreakGlass is the one live-session query every operator gate reads:
// open, unexpired and confirmed by the named second operator (DEC-014).
func (t *txImpl) LiveBreakGlass(netID string, now time.Time) ([]*domain.BreakGlassSession, error) {
	return t.listBG(bgSelect+`
		WHERE s.network_id = ? AND s.closed_at IS NULL AND s.expires_at > ? AND `+bgConfirmed+`
		ORDER BY s.id DESC`, netID, ms(now))
}

func (t *txImpl) ExpiredOpenBreakGlass(now time.Time, limit int) ([]*domain.BreakGlassSession, error) {
	return t.listBG(bgSelect+`
		WHERE s.closed_at IS NULL AND s.expires_at <= ? ORDER BY s.id LIMIT ?`, ms(now), limitOf(limit))
}

func (t *txImpl) UnconfirmedOpenBreakGlass(now time.Time, limit int) ([]*domain.BreakGlassSession, error) {
	return t.listBG(bgSelect+`
		WHERE s.closed_at IS NULL AND c.session_id IS NULL AND (r.session_id IS NULL OR r.confirm_by <= ?)
		ORDER BY s.id LIMIT ?`, ms(now), limitOf(limit))
}

func (t *txImpl) InsertBreakGlassGrant(g *domain.BreakGlassGrant) error {
	_, err := t.exec(`INSERT INTO break_glass_grants(id,session_id,network_id,member_id,role,granted_at) VALUES (?,?,?,?,?,?)`,
		g.ID, g.SessionID, g.NetworkID, g.MemberID, string(g.Role), ms(g.GrantedAt))
	return err
}

// LiveBreakGlassRoles runs on every member request. It first asks, using only
// the pre-0031 tables, whether the member has any grant on an open, unexpired
// session; the usual answer is no and ends there. Only then does it apply the
// two-person condition. The store's migration tests drive the current service
// against older schema versions, which have no break_glass_confirmations.
func (t *txImpl) LiveBreakGlassRoles(netID, memberID string, now time.Time) ([]domain.Role, error) {
	const grantOnOpenSession = `FROM break_glass_grants g
		JOIN break_glass_sessions s ON s.id = g.session_id
		WHERE g.network_id = ? AND g.member_id = ? AND s.network_id = g.network_id
		  AND s.closed_at IS NULL AND s.expires_at > ?`
	var found bool
	if err := t.row(`SELECT EXISTS (SELECT 1 `+grantOnOpenSession+`)`, netID, memberID, ms(now)).Scan(&found); err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	rows, err := t.query(`SELECT DISTINCT g.role `+grantOnOpenSession+` AND `+bgConfirmed+` ORDER BY g.role`,
		netID, memberID, ms(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Role
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out = append(out, domain.Role(r))
	}
	return out, rows.Err()
}

func (t *txImpl) InsertBreakGlassRequest(r *domain.BreakGlassRequest) error {
	_, err := t.exec(`INSERT INTO break_glass_requests(session_id,operator_id,second_operator_id,code_hash,confirm_by)
		VALUES (?,?,?,?,?)`, r.SessionID, r.OperatorID, r.SecondOperatorID, r.CodeHash, ms(r.ConfirmBy))
	return err
}

func (t *txImpl) GetBreakGlassRequest(sessionID string) (*domain.BreakGlassRequest, error) {
	var r domain.BreakGlassRequest
	var by int64
	err := t.row(`SELECT session_id,operator_id,second_operator_id,code_hash,confirm_by FROM break_glass_requests
		WHERE session_id = ?`, sessionID).Scan(&r.SessionID, &r.OperatorID, &r.SecondOperatorID, &r.CodeHash, &by)
	if err != nil {
		return nil, notFound(err, "break-glass request")
	}
	r.ConfirmBy = fromMS(by)
	return &r, nil
}

// InsertBreakGlassConfirmation relies on the primary key: of two concurrent
// confirmations of one session exactly one row is written.
func (t *txImpl) InsertBreakGlassConfirmation(sessionID, operatorID string, at time.Time) (bool, error) {
	_, err := t.exec(`INSERT INTO break_glass_confirmations(session_id,operator_id,confirmed_at) VALUES (?,?,?)`,
		sessionID, operatorID, ms(at))
	if domain.CodeOf(err) == domain.CodeConflict {
		return false, nil
	}
	return err == nil, err
}

const opCols = `id,name,status,created_at,disabled_at`

func scanOperator(r rowScanner, extra ...any) (*domain.PlatformOperator, error) {
	var o domain.PlatformOperator
	var created int64
	var disabled sql.NullInt64
	if err := r.Scan(append([]any{&o.ID, &o.Name, &o.Status, &created, &disabled}, extra...)...); err != nil {
		return nil, notFound(err, "platform operator")
	}
	o.CreatedAt, o.DisabledAt = fromMS(created), ptrTime(disabled)
	return &o, nil
}

func (t *txImpl) InsertPlatformOperator(o *domain.PlatformOperator, passwordHash string) error {
	_, err := t.exec(`INSERT INTO platform_operators(id,name,password_hash,status,created_at) VALUES (?,?,?,?,?)`,
		o.ID, o.Name, passwordHash, o.Status, ms(o.CreatedAt))
	return err
}

func (t *txImpl) GetPlatformOperatorByName(name string) (*domain.PlatformOperator, string, error) {
	var hash string
	o, err := scanOperator(t.row(`SELECT `+opCols+`,password_hash FROM platform_operators WHERE name = ?`, name), &hash)
	if err != nil {
		return nil, "", err
	}
	return o, hash, nil
}

func (t *txImpl) GetPlatformOperator(id string) (*domain.PlatformOperator, error) {
	return scanOperator(t.row(`SELECT `+opCols+` FROM platform_operators WHERE id = ?`, id))
}

func (t *txImpl) ListPlatformOperators() ([]*domain.PlatformOperator, error) {
	rows, err := t.query(`SELECT ` + opCols + ` FROM platform_operators ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.PlatformOperator
	for rows.Next() {
		o, err := scanOperator(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (t *txImpl) CountPlatformOperators() (int, error) {
	var n int
	err := t.row(`SELECT count(*) FROM platform_operators`).Scan(&n)
	return n, mapErr(err)
}

func (t *txImpl) DisablePlatformOperator(id string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE platform_operators SET status = 'disabled', disabled_at = ? WHERE id = ? AND status = 'active'`,
		ms(at), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
