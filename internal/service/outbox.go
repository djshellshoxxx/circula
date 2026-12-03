package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/mail"
	store "github.com/djshellshoxxx/circula/internal/repository"
)

// E-mail delivery of notices (OPS-029).
//
// Design:
//   - A queue row is written in the same unit of work as the in-app notice,
//     only when Config.MailEnabled is set and the member's person has an
//     address (the address row is the opt-in). The row holds the notice kind,
//     never text: subject and body come from the fixed catalogue in
//     internal/mail when the mail is sent, so no token, balance or member
//     text can reach a message.
//   - Queueing is best effort: a failure to queue is logged (never with the
//     address) and never fails the unit of work, so a mail fault cannot block a ledger change. The
//     in-app notice is the record of truth.
//   - Delivery is at-least-once. A row is leased, sent outside any database
//     transaction, then marked sent. A crash between the send and the mark
//     lets the lease expire and the row is sent again, with the same
//     Message-ID header, so a receiving system can drop the duplicate.
//   - A transient failure is rescheduled with capped exponential backoff and
//     jitter; a permanent failure, or the last allowed attempt, dead-letters
//     the row. Dead rows are kept, counted and logged for the operator
//     (`circula mail status`), and purged after outboxDeadKeep.

// Outbox defaults.
const (
	DefaultOutboxBatch       = 20
	maxOutboxBatch           = 100
	DefaultOutboxAttempts    = 12
	DefaultOutboxBackoffBase = time.Minute
	DefaultOutboxBackoffMax  = 6 * time.Hour
	defaultOutboxLease       = 15 * time.Minute
	outboxSentKeep           = 7 * 24 * time.Hour
	outboxDeadKeep           = 90 * 24 * time.Hour
	outboxPurgeBatch         = 500
)

// OutboxOptions configures one worker pass.
type OutboxOptions struct {
	Sender      mail.Sender
	BaseURL     string
	Batch       int
	MaxAttempts int
	BackoffBase time.Duration
	BackoffMax  time.Duration
	Lease       time.Duration
	// Jitter returns a value in [0,n) for n > 0; injected for deterministic
	// tests. Integer only: this package is checked for float arithmetic.
	Jitter func(n int64) int64
	// OnEvent is called with "sent", "retry" or "dead" for each mail.
	OnEvent func(event string)
}

// OutboxReport counts what one pass did.
type OutboxReport struct{ Sent, Retried, Dead int }

// queueMail queues notice e-mail for a member inside the caller's unit of
// work. It never returns an error: see the design note above.
func (s *Service) queueMail(tx store.Tx, netID, memberID, notificationID, kind string) {
	if !s.cfg.MailEnabled || memberID == "" {
		return
	}
	if _, err := tx.EnqueueMail(s.id(), netID, memberID, notificationID, kind, "circula."+s.id(), s.now()); err != nil {
		// Recorded for the operator; never fails the unit of work. No address
		// or notice text is logged.
		slog.Warn("notice mail not queued", "network", netID, "kind", kind, "error", err.Error())
	}
}

func (o *OutboxOptions) fill() {
	if o.Batch <= 0 {
		o.Batch = DefaultOutboxBatch
	}
	if o.Batch > maxOutboxBatch {
		o.Batch = maxOutboxBatch
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = DefaultOutboxAttempts
	}
	if o.BackoffBase <= 0 {
		o.BackoffBase = DefaultOutboxBackoffBase
	}
	if o.BackoffMax < o.BackoffBase {
		o.BackoffMax = DefaultOutboxBackoffMax
		if o.BackoffMax < o.BackoffBase {
			o.BackoffMax = o.BackoffBase
		}
	}
	if o.Lease <= 0 {
		o.Lease = defaultOutboxLease
	}
	if o.Jitter == nil {
		o.Jitter = func(n int64) int64 { return n / 2 }
	}
	if o.OnEvent == nil {
		o.OnEvent = func(string) {}
	}
}

// backoff is the delay before attempt number attempts+1: base doubling per
// failed attempt, capped, with jitter in [50%,100%] of the delay.
func (o *OutboxOptions) backoff(attempts int) time.Duration {
	d := o.BackoffBase
	for i := 1; i < attempts && d < o.BackoffMax; i++ {
		d *= 2
	}
	if d > o.BackoffMax {
		d = o.BackoffMax
	}
	half := d / 2
	if half <= 0 {
		return d
	}
	j := time.Duration(o.Jitter(int64(half)))
	if j < 0 || j >= half {
		j = half / 2
	}
	return half + j
}

// RunOutbox claims one bounded batch of due mail and sends it. It is a no-op
// while mail is disabled.
func (s *Service) RunOutbox(ctx context.Context, o OutboxOptions) (OutboxReport, error) {
	var rep OutboxReport
	if !s.cfg.MailEnabled || o.Sender == nil {
		return rep, nil
	}
	o.fill()
	var jobs []store.MailJob
	now := s.now()
	if err := s.st.Update(ctx, func(tx store.Tx) error {
		var err error
		jobs, err = tx.ClaimMail(now, now.Add(o.Lease), o.Batch)
		return err
	}); err != nil {
		return rep, err
	}
	for i, j := range jobs {
		if ctx.Err() != nil {
			return rep, s.release(ctx, jobs[i:])
		}
		subject, body := mail.Render(j.Kind, o.BaseURL)
		err := o.Sender.Send(ctx, mail.Message{To: j.ToAddress, Subject: subject, Body: body, MessageID: j.MessageID, Date: s.now()})
		if ctx.Err() != nil && err != nil {
			return rep, s.release(ctx, jobs[i:])
		}
		switch {
		case err == nil:
			if uerr := s.st.Update(ctx, func(tx store.Tx) error { return tx.MarkMailSent(j.ID, s.now()) }); uerr != nil {
				return rep, uerr
			}
			rep.Sent++
			o.OnEvent("sent")
		case mail.IsPermanent(err) || j.Attempts >= o.MaxAttempts:
			class := mail.Class(err)
			if uerr := s.st.Update(ctx, func(tx store.Tx) error { return tx.DeadMail(j.ID, class, s.now()) }); uerr != nil {
				return rep, uerr
			}
			rep.Dead++
			o.OnEvent("dead")
		default:
			class := mail.Class(err)
			next := s.now().Add(o.backoff(j.Attempts))
			if uerr := s.st.Update(ctx, func(tx store.Tx) error { return tx.RescheduleMail(j.ID, next, class, s.now()) }); uerr != nil {
				return rep, uerr
			}
			rep.Retried++
			o.OnEvent("retry")
			if infrastructureFailure(class) {
				// The server, not this message, is the problem: stop the pass
				// and give the unsent rows back without spending an attempt.
				return rep, s.release(ctx, jobs[i+1:])
			}
		}
	}
	err := s.st.Update(ctx, func(tx store.Tx) error {
		_, err := tx.PurgeMail(s.now().Add(-outboxSentKeep), s.now().Add(-outboxDeadKeep), outboxPurgeBatch)
		return err
	})
	return rep, err
}

func infrastructureFailure(class string) bool {
	switch class {
	case mail.ClassConnect, mail.ClassTLS, mail.ClassNoTLS, mail.ClassAuth:
		return true
	}
	return false
}

// release returns claimed, unsent rows to the queue without counting the
// attempt. It uses a fresh context so a shutdown does not strand the leases.
func (s *Service) release(_ context.Context, jobs []store.MailJob) error {
	if len(jobs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.st.Update(ctx, func(tx store.Tx) error {
		for _, j := range jobs {
			if err := tx.ReleaseMail(j.ID, s.now()); err != nil {
				return err
			}
		}
		return nil
	})
}

// MailQueueStatus returns the queue size by state ("pending", "sent", "dead")
// for the operator. It carries no address or text.
func (s *Service) MailQueueStatus(ctx context.Context, actor domain.Actor) (map[string]int, error) {
	if !actor.System {
		return nil, domain.ErrForbidden
	}
	var out map[string]int
	err := s.view(ctx, func(tx store.Tx) error {
		var err error
		out, err = tx.CountMail()
		return err
	})
	return out, err
}

// OperatorSetMailAddress records the address a person is notified at. The
// operator acts on the person's request; the address is the opt-in.
func (s *Service) OperatorSetMailAddress(ctx context.Context, actor domain.Actor, login, address string) error {
	if !actor.System {
		return domain.ErrForbidden
	}
	addr, err := mail.ValidateAddress(address)
	if err != nil {
		return domain.Invalid("address", "must be a plain address such as name@example.org")
	}
	return s.update(ctx, func(tx store.Tx) error {
		person, _, err := tx.GetPersonByLogin(normalizeLogin(login))
		if err != nil {
			return domain.NotFound("person")
		}
		return tx.SetPersonMail(person.ID, addr, s.now())
	})
}

// OperatorClearMailAddress removes the address and every unsent queued mail.
func (s *Service) OperatorClearMailAddress(ctx context.Context, actor domain.Actor, login string) error {
	if !actor.System {
		return domain.ErrForbidden
	}
	return s.update(ctx, func(tx store.Tx) error {
		person, _, err := tx.GetPersonByLogin(normalizeLogin(login))
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return domain.NotFound("person")
			}
			return err
		}
		_, err = tx.DeletePersonMail(person.ID)
		return err
	})
}
