package store

import (
	"database/sql"

	"github.com/djshellshoxxx/circula/internal/repository"
)

// PolicyObjection is the stored objection to an announced policy change.
type PolicyObjection = repository.PolicyObjection

func (t *txImpl) InsertPolicyObjection(o PolicyObjection) error {
	_, err := t.exec(`INSERT INTO policy_objections(id,network_id,member_id,policy_version,reason,created_at) VALUES (?,?,?,?,?,?)`,
		o.ID, o.NetworkID, o.MemberID, o.PolicyVersion, o.Reason, ms(o.CreatedAt))
	return mapErr(err)
}

const objectionCols = `id,network_id,member_id,policy_version,reason,created_at`

func scanObjection(r rowScanner) (*PolicyObjection, error) {
	var o PolicyObjection
	var at int64
	if err := r.Scan(&o.ID, &o.NetworkID, &o.MemberID, &o.PolicyVersion, &o.Reason, &at); err != nil {
		return nil, err
	}
	o.CreatedAt = fromMS(at)
	return &o, nil
}

func (t *txImpl) GetPolicyObjectionOf(netID, memberID string, version int) (*PolicyObjection, error) {
	o, err := scanObjection(t.row(`SELECT `+objectionCols+` FROM policy_objections
		WHERE network_id = ? AND member_id = ? AND policy_version = ?`, netID, memberID, version))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return o, mapErr(err)
}

func (t *txImpl) ListPolicyObjections(netID string, version int, memberID, afterID string, limit int) ([]PolicyObjection, error) {
	rows, err := t.query(`SELECT `+objectionCols+` FROM policy_objections WHERE network_id = ?
		AND (? = 0 OR policy_version = ?) AND (? = '' OR member_id = ?)
		AND (? = '' OR (created_at, id) > (SELECT created_at, id FROM policy_objections WHERE network_id = ? AND id = ?))
		ORDER BY created_at, id LIMIT ?`, netID, version, version, memberID, memberID, afterID, netID, afterID, limitOf(limit))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PolicyObjection
	for rows.Next() {
		o, err := scanObjection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, mapErr(rows.Err())
}

func (t *txImpl) CountPolicyObjections(netID string, version int) (int, error) {
	var n int
	err := t.row(`SELECT COUNT(*) FROM policy_objections WHERE network_id = ? AND policy_version = ?`, netID, version).Scan(&n)
	return n, mapErr(err)
}

func (t *txImpl) RedactPolicyObjections(netID, memberID string) (int64, error) {
	res, err := t.exec(`UPDATE policy_objections SET reason = '' WHERE network_id = ? AND member_id = ? AND reason <> ''`, netID, memberID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
