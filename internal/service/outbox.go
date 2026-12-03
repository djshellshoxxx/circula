package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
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
type OutboxReport struct {
	Sent, Retried, Dead int
	// Infra is the error class when the pass stopped because of the server or
	// its configuration (nothing is charged to any mail), else "".
	Infra string
}

// MailPendingExpiry is how long an unsent row may wait before the purge job
// marks it dead ("expired") and flags it for the operator.
const MailPendingExpiry = 14 * 24 * time.Hour

// mailPassState is the pass-level backoff after server-side failures.
type mailPassState struct {
	mu    sync.Mutex
	fails int
	until time.Time
}

// queueMail queues notice e-mail for a member inside the caller's unit of
// work. A failed insert is undone to its savepoint, logged and ignored, so it
// never fails the unit. The one exception is a transaction that is no longer
// usable (the savepoint rollback itself failed, so SQLite may have rolled
// everything back): that error is returned and must fail the unit, never be
// followed by more writes in autocommit.
func (s *Service) queueMail(tx store.Tx, netID, memberID, notificationID, kind string) error {
	if !s.cfg.MailEnabled || memberID == "" {
		return nil
	}
	_, err := tx.EnqueueMail(s.id(), netID, memberID, notificationID, kind, "circula."+s.id(), s.now())
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrMailTxBroken) {
		return err
	}
	// Recorded for the operator. No address or notice text is logged.
	slog.Warn("notice mail not queued", "network", netID, "kind", kind, "error", err.Error())
	return nil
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
// while mail is disabled or while the pass-level backoff after a server-side
// failure has not elapsed.
func (s *Service) RunOutbox(ctx context.Context, o OutboxOptions) (OutboxReport, error) {
	var rep OutboxReport
	if !s.cfg.MailEnabled || o.Sender == nil {
		return rep, nil
	}
	o.fill()
	s.mailPass.mu.Lock()
	wait := s.now().Before(s.mailPass.until)
	s.mailPass.mu.Unlock()
	if wait {
		return rep, nil
	}
	var jobs []store.MailJob
	now := s.now()
	if err := s.st.Update(ctx, func(tx store.Tx) error {
		var err error
		jobs, err = tx.ClaimMail(now, now.Add(o.Lease), o.Batch)
		return err
	}); err != nil {
		return rep, err
	}
	// State writes after a send must not be lost to a shutdown: the mail is
	// already out, and a lost mark means a duplicate after restart.
	write := func(fn func(store.Tx) error) error {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return s.st.Update(wctx, fn)
	}
	for i, j := range jobs {
		if ctx.Err() != nil {
			return rep, s.release(jobs[i:])
		}
		subject, body := mail.Render(j.Kind, o.BaseURL)
		err := o.Sender.Send(ctx, mail.Message{To: j.ToAddress, Subject: subject, Body: body, MessageID: j.MessageID, Date: s.now()})
		if err != nil && ctx.Err() != nil {
			return rep, s.release(jobs[i:])
		}
		switch {
		case err == nil:
			s.passOK()
			if uerr := write(func(tx store.Tx) error { return tx.MarkMailSent(j.ID, s.now()) }); uerr != nil {
				return rep, errors.Join(uerr, s.release(jobs[i+1:]))
			}
			rep.Sent++
			o.OnEvent("sent")
		case infrastructureFailure(mail.Class(err)):
			// The server or the configuration, not this message, is the
			// problem: charge nobody, give every unsent row back and back
			// off for the whole pass.
			rep.Infra = mail.Class(err)
			s.passFailed(&o)
			o.OnEvent("infra")
			return rep, s.release(jobs[i:])
		case mail.IsPermanent(err) || j.Attempts >= o.MaxAttempts:
			class := mail.Class(err)
			if uerr := write(func(tx store.Tx) error { return tx.DeadMail(j.ID, class, s.now()) }); uerr != nil {
				return rep, errors.Join(uerr, s.release(jobs[i+1:]))
			}
			rep.Dead++
			o.OnEvent("dead")
		default:
			class := mail.Class(err)
			next := s.now().Add(o.backoff(j.Attempts))
			if uerr := write(func(tx store.Tx) error { return tx.RescheduleMail(j.ID, next, class, s.now()) }); uerr != nil {
				return rep, errors.Join(uerr, s.release(jobs[i+1:]))
			}
			rep.Retried++
			o.OnEvent("retry")
		}
	}
	return rep, nil
}

func (s *Service) passOK() {
	s.mailPass.mu.Lock()
	s.mailPass.fails, s.mailPass.until = 0, time.Time{}
	s.mailPass.mu.Unlock()
}

// passFailed starts or lengthens the pass-level backoff (same capped,
// jittered curve as a single mail).
func (s *Service) passFailed(o *OutboxOptions) {
	s.mailPass.mu.Lock()
	s.mailPass.fails++
	s.mailPass.until = s.now().Add(o.backoff(s.mailPass.fails))
	s.mailPass.mu.Unlock()
}

func infrastructureFailure(class string) bool {
	switch class {
	case mail.ClassConnect, mail.ClassTLS, mail.ClassNoTLS, mail.ClassAuth, mail.ClassConfig:
		return true
	}
	return false
}

// release returns claimed, unsent rows to the queue without counting the
// attempt. It uses a fresh context so a shutdown does not strand the leases.
func (s *Service) release(jobs []store.MailJob) error {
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

// purgeMail removes sent and dead rows past their retention and expires rows
// that waited too long. It runs from Purge whether or not mail is enabled, so
// switching mail off never strands addresses in the queue.
func (s *Service) purgeMail(ctx context.Context) (int64, error) {
	var total int64
	for {
		var n, m int64
		err := s.update(ctx, func(tx store.Tx) (err error) {
			now := s.now()
			if n, err = tx.ExpireMail(now.Add(-MailPendingExpiry), now, outboxPurgeBatch); err != nil {
				return err
			}
			m, err = tx.PurgeMail(now.Add(-outboxSentKeep), now.Add(-outboxDeadKeep), outboxPurgeBatch)
			return err
		})
		if err != nil {
			return total, err
		}
		total += m
		if n < outboxPurgeBatch && m < outboxPurgeBatch {
			return total, nil
		}
	}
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
