package repository

import (
	"errors"
	"time"
)

// ErrMailTxBroken is returned by EnqueueMail when the failed insert could not
// be rolled back to its savepoint, so SQLite may already have rolled back the
// whole transaction. The caller must fail the unit of work.
var ErrMailTxBroken = errors.New("repository: mail enqueue left the transaction unusable")

// Outbox states (OPS-029).
const (
	MailPending = "pending"
	MailSent    = "sent"
	MailDead    = "dead"
)

// MailJob is one claimed outbox row.
type MailJob struct {
	ID, NetworkID, MemberID, PersonID string
	NotificationID, Kind              string
	ToAddress, MessageID              string
	Attempts                          int
	CreatedAt                         time.Time
}

// MailRepo is the notice e-mail queue (OPS-029).
type MailRepo interface {
	// SetPersonMail stores the address a person asked to be notified at.
	SetPersonMail(personID, address string, at time.Time) error
	// DeletePersonMail removes the address and every queued, unsent mail of the
	// person; it returns how many queue rows went.
	DeletePersonMail(personID string) (int64, error)
	GetPersonMail(personID string) (string, bool, error)
	// EnqueueMail queues one mail for the notice when the member's person has
	// an address; it returns false, nil when none is set or the notice is
	// already queued.
	EnqueueMail(id, netID, memberID, notificationID, kind, messageID string, at time.Time) (bool, error)
	// ClaimMail leases up to limit due pending rows until leaseUntil and
	// counts the attempt. A row whose lease ran out is claimable again.
	ClaimMail(now, leaseUntil time.Time, limit int) ([]MailJob, error)
	MarkMailSent(id string, at time.Time) error
	// ReleaseMail returns a claimed row to the queue without spending its attempt.
	ReleaseMail(id string, at time.Time) error
	// RescheduleMail keeps the row pending for a later attempt.
	RescheduleMail(id string, next time.Time, class string, at time.Time) error
	// DeadMail gives up on the row and flags it for the operator.
	DeadMail(id, class string, at time.Time) error
	// DeleteMailOfMember and DeleteMailOfPerson remove queue rows (erasure).
	DeleteMailOfMember(netID, memberID string) (int64, error)
	DeleteMailOfPerson(personID string) (int64, error)
	// CountMail counts rows by state.
	CountMail() (map[string]int, error)
	// ExpireMail marks pending rows created before the cutoff dead with class
	// "expired" and returns how many changed.
	ExpireMail(createdBefore, at time.Time, limit int) (int64, error)
	// PurgeMail removes up to limit sent rows updated before sentBefore and
	// dead rows updated before deadBefore.
	PurgeMail(sentBefore, deadBefore time.Time, limit int) (int64, error)
}
