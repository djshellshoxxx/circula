package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/djshellshoxxx/circula/internal/repository"
)

// Aliases keep the storage API on one import path (ARC-004).
type (
	MailRepo = repository.MailRepo
	MailJob  = repository.MailJob
)

const (
	MailPending = repository.MailPending
	MailSent    = repository.MailSent
	MailDead    = repository.MailDead
)

// ErrMailTxBroken: see repository.ErrMailTxBroken.
var ErrMailTxBroken = repository.ErrMailTxBroken

var _ MailRepo = (*txImpl)(nil)

func (t *txImpl) SetPersonMail(personID, address string, at time.Time) error {
	_, err := t.exec(`INSERT INTO person_mail(person_id,address,created_at) VALUES (?,?,?)
		ON CONFLICT(person_id) DO UPDATE SET address = excluded.address`, personID, address, ms(at))
	return err
}

func (t *txImpl) DeletePersonMail(personID string) (int64, error) {
	if _, err := t.exec(`DELETE FROM person_mail WHERE person_id = ?`, personID); err != nil {
		return 0, err
	}
	return t.DeleteMailOfPerson(personID)
}

func (t *txImpl) GetPersonMail(personID string) (string, bool, error) {
	var a string
	err := t.row(`SELECT address FROM person_mail WHERE person_id = ?`, personID).Scan(&a)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapErr(err)
	}
	return a, true, nil
}

func (t *txImpl) EnqueueMail(id, netID, memberID, notificationID, kind, messageID string, at time.Time) (bool, error) {
	// The insert runs under a savepoint so a failure undoes only itself. If
	// even the rollback fails, SQLite may have rolled back the whole
	// transaction (FULL, IOERR, NOMEM): report that so the unit fails rather
	// than continuing in autocommit.
	if _, err := t.exec(`SAVEPOINT mail_enqueue`); err != nil {
		return false, fmt.Errorf("%w: %v", repository.ErrMailTxBroken, err)
	}
	res, err := t.exec(`INSERT INTO mail_outbox(id,network_id,member_id,person_id,notification_id,kind,to_address,
			message_id,state,attempts,next_attempt_at,created_at,updated_at)
		SELECT ?,m.network_id,m.id,m.person_id,?,?,pm.address,?,'pending',0,?,?,?
		FROM members m JOIN person_mail pm ON pm.person_id = m.person_id
		WHERE m.network_id = ? AND m.id = ?
		ON CONFLICT DO NOTHING`,
		id, notificationID, kind, messageID, ms(at), ms(at), ms(at), netID, memberID)
	if err != nil {
		if _, rerr := t.exec(`ROLLBACK TO mail_enqueue`); rerr != nil {
			return false, fmt.Errorf("%w: %v", repository.ErrMailTxBroken, rerr)
		}
		_, _ = t.exec(`RELEASE mail_enqueue`)
		return false, err
	}
	if _, err := t.exec(`RELEASE mail_enqueue`); err != nil {
		return false, fmt.Errorf("%w: %v", repository.ErrMailTxBroken, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (t *txImpl) ClaimMail(now, leaseUntil time.Time, limit int) ([]MailJob, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := t.query(`SELECT id,network_id,member_id,person_id,notification_id,kind,to_address,message_id,attempts,created_at
		FROM mail_outbox WHERE state = 'pending' AND next_attempt_at <= ? AND lease_until <= ?
		ORDER BY next_attempt_at, id LIMIT ?`, ms(now), ms(now), limit)
	if err != nil {
		return nil, err
	}
	var out []MailJob
	for rows.Next() {
		var j MailJob
		var created int64
		if err := rows.Scan(&j.ID, &j.NetworkID, &j.MemberID, &j.PersonID, &j.NotificationID, &j.Kind,
			&j.ToAddress, &j.MessageID, &j.Attempts, &created); err != nil {
			_ = rows.Close()
			return nil, err
		}
		j.CreatedAt = fromMS(created)
		out = append(out, j)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if _, err := t.exec(`UPDATE mail_outbox SET attempts = attempts + 1, lease_until = ?, updated_at = ? WHERE id = ?`,
			ms(leaseUntil), ms(now), out[i].ID); err != nil {
			return nil, err
		}
		out[i].Attempts++
	}
	return out, nil
}

func (t *txImpl) MarkMailSent(id string, at time.Time) error {
	_, err := t.exec(`UPDATE mail_outbox SET state = 'sent', last_error = '', lease_until = 0, updated_at = ? WHERE id = ?`, ms(at), id)
	return err
}

func (t *txImpl) ReleaseMail(id string, at time.Time) error {
	_, err := t.exec(`UPDATE mail_outbox SET attempts = MAX(attempts - 1, 0), lease_until = 0, updated_at = ?
		WHERE id = ? AND state = 'pending'`, ms(at), id)
	return err
}

func (t *txImpl) RescheduleMail(id string, next time.Time, class string, at time.Time) error {
	_, err := t.exec(`UPDATE mail_outbox SET next_attempt_at = ?, last_error = ?, lease_until = 0, updated_at = ?
		WHERE id = ? AND state = 'pending'`, ms(next), class, ms(at), id)
	return err
}

func (t *txImpl) DeadMail(id, class string, at time.Time) error {
	_, err := t.exec(`UPDATE mail_outbox SET state = 'dead', last_error = ?, lease_until = 0, updated_at = ? WHERE id = ?`,
		class, ms(at), id)
	return err
}

func (t *txImpl) DeleteMailOfMember(netID, memberID string) (int64, error) {
	res, err := t.exec(`DELETE FROM mail_outbox WHERE network_id = ? AND member_id = ?`, netID, memberID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (t *txImpl) DeleteMailOfPerson(personID string) (int64, error) {
	res, err := t.exec(`DELETE FROM mail_outbox WHERE person_id = ?`, personID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (t *txImpl) CountMail() (map[string]int, error) {
	rows, err := t.query(`SELECT state, COUNT(*) FROM mail_outbox GROUP BY state`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{MailPending: 0, MailSent: 0, MailDead: 0}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

func (t *txImpl) ExpireMail(createdBefore, at time.Time, limit int) (int64, error) {
	res, err := t.exec(`UPDATE mail_outbox SET state = 'dead', last_error = 'expired', lease_until = 0, updated_at = ?
		WHERE id IN (SELECT id FROM mail_outbox WHERE state = 'pending' AND created_at < ? LIMIT ?)`,
		ms(at), ms(createdBefore), limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (t *txImpl) PurgeMail(sentBefore, deadBefore time.Time, limit int) (int64, error) {
	res, err := t.exec(`DELETE FROM mail_outbox WHERE id IN (SELECT id FROM mail_outbox
		WHERE (state = 'sent' AND updated_at < ?) OR (state = 'dead' AND updated_at < ?) LIMIT ?)`,
		ms(sentBefore), ms(deadBefore), limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
