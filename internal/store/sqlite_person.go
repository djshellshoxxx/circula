package store

import (
	"database/sql"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

func (t *txImpl) InsertPerson(p *domain.Person, hash string) error {
	_, err := t.exec(`INSERT INTO persons(id,login,password_hash,created_at) VALUES (?,?,?,?)`,
		p.ID, p.Login, hash, ms(p.CreatedAt))
	return err
}

func (t *txImpl) scanPerson(r *sql.Row) (*domain.Person, string, error) {
	var p domain.Person
	var hash string
	var created int64
	if err := r.Scan(&p.ID, &p.Login, &hash, &created); err != nil {
		return nil, "", notFound(err, "person")
	}
	p.CreatedAt = fromMS(created)
	return &p, hash, nil
}

func (t *txImpl) GetPersonByLogin(login string) (*domain.Person, string, error) {
	return t.scanPerson(t.row(`SELECT id,login,password_hash,created_at FROM persons WHERE login = ?`, login))
}

func (t *txImpl) GetPerson(id string) (*domain.Person, string, error) {
	return t.scanPerson(t.row(`SELECT id,login,password_hash,created_at FROM persons WHERE id = ?`, id))
}

func (t *txImpl) SetPasswordHash(id, hash string) error {
	_, err := t.exec(`UPDATE persons SET password_hash = ? WHERE id = ?`, hash, id)
	return err
}

func (t *txImpl) SetCredentialRecoveredAt(id string, at time.Time) error {
	_, err := t.exec(`INSERT INTO person_credential_recovery(person_id,recovered_at) VALUES (?,?)
		ON CONFLICT(person_id) DO UPDATE SET recovered_at = excluded.recovered_at`, id, ms(at))
	return err
}

func (t *txImpl) GetCredentialRecoveredAt(id string) (*time.Time, error) {
	var v int64
	err := t.row(`SELECT recovered_at FROM person_credential_recovery WHERE person_id = ?`, id).Scan(&v)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	at := fromMS(v)
	return &at, nil
}

// RecordCredentialReset appends a reset to credential_reset_log (AUD4-F02).
func (t *txImpl) RecordCredentialReset(personID, performedBy, kind string, at time.Time) error {
	var by any // NULL for operator and recovery-code resets
	if performedBy != "" {
		by = performedBy
	}
	_, err := t.exec(`INSERT INTO credential_reset_log(person_id,performed_by,kind,reset_at) VALUES (?,?,?,?)`,
		personID, by, kind, ms(at))
	return err
}

// CredentialResetPerformers lists the distinct administrators who reset the
// credential of personID (AUD4-F02).
func (t *txImpl) CredentialResetPerformers(personID string) ([]string, error) {
	rows, err := t.query(`SELECT DISTINCT performed_by FROM credential_reset_log
		WHERE person_id = ? AND performed_by IS NOT NULL ORDER BY performed_by`, personID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (t *txImpl) GetThrottle(login string) (int, time.Time, bool, error) {
	var f int
	var until int64
	err := t.row(`SELECT failures, locked_until FROM login_throttle WHERE login = ?`, login).Scan(&f, &until)
	if err == sql.ErrNoRows {
		return 0, time.Time{}, false, nil
	}
	if err != nil {
		return 0, time.Time{}, false, err
	}
	return f, fromMS(until), true, nil
}

func (t *txImpl) PutThrottle(login string, failures int, until time.Time) error {
	_, err := t.exec(`INSERT INTO login_throttle(login,failures,locked_until) VALUES (?,?,?)
		ON CONFLICT(login) DO UPDATE SET failures = excluded.failures, locked_until = excluded.locked_until`,
		login, failures, ms(until))
	return err
}

func (t *txImpl) DeleteThrottle(login string) error {
	_, err := t.exec(`DELETE FROM login_throttle WHERE login = ?`, login)
	return err
}

func (t *txImpl) DeleteThrottleFamily(key string) (int64, error) {
	// SQLite length/substr both count Unicode characters. Go len counts UTF-8
	// bytes and would leave address-specific rows behind for non-ASCII keys.
	// Equality keeps '%' and '_' literal instead of treating them as patterns.
	res, err := t.exec(`DELETE FROM login_throttle WHERE login = ? OR substr(login, 1, length(?) + 1) = ?`,
		key, key, key+" ")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteStaleThrottles removes up to limit rows whose lock (or last failure)
// ended at or before cutoff.
func (t *txImpl) DeleteStaleThrottles(cutoff time.Time, limit int) (int64, error) {
	res, err := t.exec(`DELETE FROM login_throttle WHERE login IN
		(SELECT login FROM login_throttle WHERE locked_until <= ? LIMIT ?)`, ms(cutoff), limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---- sessions ----

// DeleteDeadSessions removes up to limit sessions that can no longer
// authenticate: absolutely expired, idle since idleBefore, or revoked at or
// before revokedBefore.
func (t *txImpl) DeleteDeadSessions(now, idleBefore, revokedBefore time.Time, limit int) (int64, error) {
	res, err := t.exec(`DELETE FROM sessions WHERE id IN (SELECT id FROM sessions
		WHERE expires_at <= ? OR last_seen_at <= ? OR (revoked_at IS NOT NULL AND revoked_at <= ?) LIMIT ?)`,
		ms(now), ms(idleBefore), ms(revokedBefore), limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (t *txImpl) InsertSession(s *domain.Session) error {
	return mapErr(t.row(`INSERT INTO sessions(id,person_id,created_at,last_seen_at,expires_at,public_id)
		VALUES (?,?,?,?,?,lower(hex(randomblob(32)))) RETURNING public_id`,
		s.IDHash, s.PersonID, ms(s.CreatedAt), ms(s.LastSeenAt), ms(s.ExpiresAt)).Scan(&s.PublicID))
}

const sessionColumns = `id,public_id,person_id,created_at,last_seen_at,expires_at,revoked_at`
const sessionOwnedSQL = `SELECT ` + sessionColumns + ` FROM sessions WHERE public_id = ? AND person_id = ?`
const sessionListFirstSQL = `SELECT ` + sessionColumns + ` FROM sessions
	WHERE person_id = ? ORDER BY created_at DESC,public_id DESC LIMIT ?`
const sessionListAfterSQL = `SELECT ` + sessionColumns + ` FROM sessions
	WHERE person_id = ? AND (created_at,public_id) < (?,?)
	ORDER BY created_at DESC,public_id DESC LIMIT ?`
const sessionListBeforeSQL = `SELECT ` + sessionColumns + ` FROM sessions
	WHERE person_id = ? AND (created_at,public_id) > (?,?)
	ORDER BY created_at ASC,public_id ASC LIMIT ?`

func scanSession(r rowScanner) (*domain.Session, error) {
	var s domain.Session
	var created, seen, exp int64
	var rev sql.NullInt64
	err := r.Scan(&s.IDHash, &s.PublicID, &s.PersonID, &created, &seen, &exp, &rev)
	if err != nil {
		return nil, notFound(err, "session")
	}
	s.CreatedAt, s.LastSeenAt, s.ExpiresAt, s.RevokedAt = fromMS(created), fromMS(seen), fromMS(exp), ptrTime(rev)
	return &s, nil
}

func (t *txImpl) GetSession(idHash string) (*domain.Session, error) {
	return scanSession(t.row(`SELECT `+sessionColumns+` FROM sessions WHERE id = ?`, idHash))
}

func (t *txImpl) GetOwnedSession(personID, publicID string) (*domain.Session, error) {
	return scanSession(t.row(sessionOwnedSQL, publicID, personID))
}

func (t *txImpl) TouchSession(idHash string, seen time.Time) error {
	_, err := t.exec(`UPDATE sessions SET last_seen_at = ? WHERE id = ?`, ms(seen), idHash)
	return err
}

func (t *txImpl) ListSessions(personID string, before *SessionPosition, limit int) ([]*domain.Session, error) {
	if limit < 1 || limit > 100 {
		limit = 100
	}
	query, args := sessionListFirstSQL, []any{personID, limit}
	if before != nil {
		query, args = sessionListAfterSQL, []any{personID, ms(before.CreatedAt), before.PublicID, limit}
		if before.Reverse {
			query = sessionListBeforeSQL
		}
	}
	rows, err := t.query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) RevokeOwnedSession(personID, idHash string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE sessions SET revoked_at = ? WHERE person_id = ? AND id = ? AND revoked_at IS NULL`,
		ms(at), personID, idHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n != 0, err
}

func (t *txImpl) RevokeSession(idHash string, at time.Time) error {
	_, err := t.exec(`UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, ms(at), idHash)
	return err
}

func (t *txImpl) RevokeSessionsOf(personID string, at time.Time) error {
	_, err := t.exec(`UPDATE sessions SET revoked_at = ? WHERE person_id = ? AND revoked_at IS NULL`, ms(at), personID)
	return err
}

func (t *txImpl) RevokeOtherSessionsOf(personID, keepID string, at time.Time) error {
	_, err := t.exec(`UPDATE sessions SET revoked_at = ? WHERE person_id = ? AND id <> ? AND revoked_at IS NULL`, ms(at), personID, keepID)
	return err
}

func (t *txImpl) RevokeLiveSessions(personID string, at time.Time) (int64, error) {
	q, args := `UPDATE sessions SET revoked_at = ? WHERE revoked_at IS NULL`, []any{ms(at)}
	if personID != "" {
		q, args = q+` AND person_id = ?`, append(args, personID)
	}
	res, err := t.exec(q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---- API tokens ----

func joinScopes(s []domain.Scope) string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = string(x)
	}
	return strings.Join(out, ",")
}

func splitScopes(s string) []domain.Scope {
	var out []domain.Scope
	for _, p := range strings.Split(s, ",") {
		if p != "" {
			out = append(out, domain.Scope(p))
		}
	}
	return out
}

func (t *txImpl) InsertToken(a *domain.APIToken) error {
	_, err := t.exec(`INSERT INTO api_tokens(id,person_id,network_id,name,token_hash,scopes,created_at,expires_at)
		VALUES (?,?,?,?,?,?,?,?)`, a.ID, a.PersonID, nullStr(a.NetworkID), a.Name, a.TokenHash,
		joinScopes(a.Scopes), ms(a.CreatedAt), msPtr(a.ExpiresAt))
	return err
}

const tokenCols = //nolint:gosec // column list, not a credential
`id,person_id,COALESCE(network_id,''),name,token_hash,scopes,created_at,last_used_at,expires_at,revoked_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanToken(r rowScanner) (*domain.APIToken, error) {
	var a domain.APIToken
	var scopes string
	var created int64
	var used, exp, rev sql.NullInt64
	if err := r.Scan(&a.ID, &a.PersonID, &a.NetworkID, &a.Name, &a.TokenHash, &scopes,
		&created, &used, &exp, &rev); err != nil {
		return nil, err
	}
	a.Scopes, a.CreatedAt = splitScopes(scopes), fromMS(created)
	a.LastUsedAt, a.ExpiresAt, a.RevokedAt = ptrTime(used), ptrTime(exp), ptrTime(rev)
	return &a, nil
}

func (t *txImpl) GetTokenByHash(hash string) (*domain.APIToken, error) {
	a, err := scanToken(t.row(`SELECT `+tokenCols+` FROM api_tokens WHERE token_hash = ?`, hash))
	return a, notFound(err, "token")
}

func (t *txImpl) TouchToken(id string, at time.Time) error {
	_, err := t.exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, ms(at), id)
	return err
}

func (t *txImpl) RevokeToken(personID, id string, at time.Time) (bool, error) {
	res, err := t.exec(`UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND person_id = ? AND revoked_at IS NULL`,
		ms(at), id, personID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

const tokenListSQL = `SELECT ` + tokenCols + ` FROM api_tokens WHERE person_id = ? ORDER BY id LIMIT 100`

func (t *txImpl) ListTokens(personID string) ([]*domain.APIToken, error) {
	rows, err := t.query(tokenListSQL, personID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*domain.APIToken
	for rows.Next() {
		a, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
