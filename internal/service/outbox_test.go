package service_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/mail"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// fakeSender records what the worker hands to the mail layer and fails on demand.
type fakeSender struct {
	sent []mail.Message
	errs []error // consumed one per call; nil entry or exhausted list = success
	n    int
	// onSuccess runs after a successful send (e.g. to cancel the context).
	onSuccess func()
}

func (f *fakeSender) Send(_ context.Context, m mail.Message) error {
	f.n++
	if len(f.errs) > 0 {
		e := f.errs[0]
		f.errs = f.errs[1:]
		if e != nil {
			return e
		}
	}
	f.sent = append(f.sent, m)
	if f.onSuccess != nil {
		f.onSuccess()
	}
	return nil
}

var system = domain.SystemActor("test-mail")

func mailWorld(t *testing.T, enabled bool) (*world, *tu.FaultStore) {
	t.Helper()
	var fs *tu.FaultStore
	e := tu.NewEnvConfig(t, func(s store.Store) store.Store { fs = tu.NewFaultStore(s); return fs },
		func(c *service.Config) { c.MailEnabled = enabled })
	w := &world{Env: e}
	w.admin = e.Person("admin@example.org")
	w.net, w.adminM = e.Network(w.admin, "demo", nil)
	w.a, w.aM = e.Member(w.admin, w.net, "ana@example.org")
	w.b, w.bM = e.Member(w.admin, w.net, "ben@example.org")
	return w, fs
}

func opts(s mail.Sender) service.OutboxOptions {
	return service.OutboxOptions{Sender: s, BaseURL: "https://circula.example.org", Jitter: func(int64) int64 { return 0 }}
}

func (w *world) setAddress(login, addr string) {
	w.T.Helper()
	if err := w.Svc.OperatorSetMailAddress(w.Ctx, system, login, addr); err != nil {
		w.T.Fatal(err)
	}
}

func outboxRows(t *testing.T, w *world, state string) int {
	t.Helper()
	var n int
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM mail_outbox WHERE state = ?`, state).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// OPS-029: mail is off by default. Even with an address on file nothing is queued.
func TestMailDisabledByDefaultQueuesNothing(t *testing.T) {
	w, _ := mailWorld(t, false)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	if len(w.inbox(w.b)) != 1 {
		t.Fatal("the in-app notice is still written")
	}
	if n := countRows(t, w.Env, "mail_outbox"); n != 0 {
		t.Fatalf("%d rows queued while mail is disabled", n)
	}
	rep, err := w.Svc.RunOutbox(w.Ctx, opts(&fakeSender{}))
	if err != nil || rep != (service.OutboxReport{}) {
		t.Fatalf("worker acted while disabled: %+v %v", rep, err)
	}
}

// Only members with an address on file (the opt-in) get mail.
func TestMailQueuedOnlyForMembersWithAddress(t *testing.T) {
	w, _ := mailWorld(t, true)
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	if n := countRows(t, w.Env, "mail_outbox"); n != 0 {
		t.Fatalf("queued without an address: %d", n)
	}
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 100))
	if n := outboxRows(t, w, "pending"); n != 1 {
		t.Fatalf("pending = %d", n)
	}
	fs := &fakeSender{}
	rep := tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if rep.Sent != 1 || len(fs.sent) != 1 || fs.sent[0].To != "ben@example.org" {
		t.Fatalf("report %+v sent %+v", rep, fs.sent)
	}
	if outboxRows(t, w, "sent") != 1 || outboxRows(t, w, "pending") != 0 {
		t.Fatal("row not marked sent")
	}
	if rep := tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs))); rep.Sent != 0 || len(fs.sent) != 1 {
		t.Fatal("sent mail went out twice")
	}
}

// Acceptance: a mail fault during trade acceptance does not prevent it
// (fault injection), and the in-app notice is still stored.
func TestMailFaultDoesNotBlockAcceptance(t *testing.T) {
	w, fs := mailWorld(t, true)
	w.setAddress("ana@example.org", "ana@example.org")
	p := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	fs.Arm("EnqueueMail", 1)
	tu.Must(w.accept(w.b, p.ID))
	fs.Disarm()
	// The failure is recorded for the operator (OPS-029 "a failed notice MUST
	// be recorded"), without the address.
	if got := logs.String(); !strings.Contains(got, "notice mail not queued") || strings.Contains(got, "ana@example.org") {
		t.Fatalf("enqueue failure not recorded safely: %q", got)
	}
	if !hasKind(w.inbox(w.a), service.NotifTradeAccepted) {
		t.Fatal("in-app notice lost")
	}
	if w.balance(w.b).Balance != 500 {
		t.Fatalf("trade not posted: %+v", w.balance(w.b))
	}
	if n := countRows(t, w.Env, "mail_outbox"); n != 0 {
		t.Fatalf("a failed enqueue left %d rows", n)
	}
}

// Acceptance: a transient failure is retried with capped backoff and a
// failure that never clears is eventually flagged (dead-lettered).
func TestFailedNoticeRetriedThenFlagged(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	temp := &mail.Error{Class: mail.ClassTemporary}
	fs := &fakeSender{}
	for i := 0; i < 100; i++ {
		fs.errs = append(fs.errs, temp)
	}
	o := opts(fs)
	o.MaxAttempts = 4
	o.BackoffBase = time.Minute
	o.BackoffMax = 3 * time.Minute

	rep := tu.Must(w.Svc.RunOutbox(w.Ctx, o))
	if rep.Retried != 1 || outboxRows(t, w, "pending") != 1 {
		t.Fatalf("first failure: %+v", rep)
	}
	// Not due again straight away.
	if rep := tu.Must(w.Svc.RunOutbox(w.Ctx, o)); fs.n != 1 || rep != (service.OutboxReport{}) {
		t.Fatalf("retried before the backoff elapsed: calls=%d %+v", fs.n, rep)
	}
	dueIn := func() time.Duration {
		var next int64
		if err := w.Store.DB().QueryRow(`SELECT next_attempt_at FROM mail_outbox`).Scan(&next); err != nil {
			t.Fatal(err)
		}
		return time.UnixMilli(next).Sub(w.Clock.Now())
	}
	// Jitter()=0 gives the lower jitter bound, half of the delay. Attempt 1
	// failed: delay 1m -> 30s.
	if d := dueIn(); d != 30*time.Second {
		t.Errorf("first wait = %v", d)
	}
	var waits []time.Duration
	for i := 0; i < 3; i++ {
		d := dueIn()
		waits = append(waits, d)
		w.Clock.Advance(d)
		tu.Must(w.Svc.RunOutbox(w.Ctx, o))
	}
	if waits[1] != time.Minute { // attempt 2 failed: delay 2m -> 1m
		t.Errorf("second wait = %v", waits[1])
	}
	if outboxRows(t, w, "dead") != 1 || outboxRows(t, w, "pending") != 0 {
		t.Fatalf("not flagged after %d attempts", fs.n)
	}
	if fs.n != 4 || len(fs.sent) != 0 {
		t.Fatalf("attempts = %d", fs.n)
	}
	var class string
	_ = w.Store.DB().QueryRow(`SELECT last_error FROM mail_outbox`).Scan(&class)
	if class != mail.ClassTemporary {
		t.Fatalf("class %q", class)
	}
	if st := tu.Must(w.Svc.MailQueueStatus(w.Ctx, system)); st["dead"] != 1 {
		t.Fatalf("status %v", st)
	}
	if _, err := w.Svc.MailQueueStatus(w.Ctx, w.admin); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("a member read the queue status: %v", err)
	}
}

// The backoff is capped.
func TestBackoffIsCapped(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	fs := &fakeSender{}
	for i := 0; i < 50; i++ {
		fs.errs = append(fs.errs, &mail.Error{Class: mail.ClassTemporary})
	}
	o := opts(fs)
	o.MaxAttempts = 50
	o.BackoffBase, o.BackoffMax = time.Minute, 10*time.Minute
	o.Jitter = func(n int64) int64 { return n - 1 }
	for i := 0; i < 12; i++ {
		tu.Must(w.Svc.RunOutbox(w.Ctx, o))
		var next int64
		if err := w.Store.DB().QueryRow(`SELECT next_attempt_at FROM mail_outbox`).Scan(&next); err != nil {
			t.Fatal(err)
		}
		d := time.UnixMilli(next).Sub(w.Clock.Now())
		if d > 10*time.Minute {
			t.Fatalf("attempt %d waits %v, beyond the cap", i+1, d)
		}
		w.Clock.Advance(d)
	}
}

// A permanent failure is flagged at once; the in-app notice is untouched.
func TestPermanentFailureDeadLettersImmediately(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	fs := &fakeSender{errs: []error{&mail.Error{Class: mail.ClassPermanent, Permanent: true}}}
	rep := tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if rep.Dead != 1 || outboxRows(t, w, "dead") != 1 {
		t.Fatalf("%+v", rep)
	}
	if len(w.inbox(w.b)) != 1 {
		t.Fatal("in-app notice affected")
	}
}

// A server-side outage (connect, TLS, STARTTLS refused, auth) stops the pass
// and does not spend the attempts of the mails it never tried.
func TestInfrastructureFailureStopsPassWithoutSpendingAttempts(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	for i := 0; i < 3; i++ {
		tu.Must(w.propose(w.a, w.bM, service.ProposerPays, int64(10+i)))
	}
	fs := &fakeSender{errs: []error{&mail.Error{Class: mail.ClassNoTLS}}}
	rep := tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if fs.n != 1 || rep.Infra != mail.ClassNoTLS || rep.Retried != 0 {
		t.Fatalf("calls=%d %+v", fs.n, rep)
	}
	var spent, leased int
	if err := w.Store.DB().QueryRow(`SELECT COALESCE(SUM(attempts),0), COALESCE(SUM(lease_until > 0),0) FROM mail_outbox`).Scan(&spent, &leased); err != nil || spent != 0 || leased != 0 {
		t.Fatalf("attempts spent = %d leased = %d (%v)", spent, leased, err)
	}
	if fs.sent != nil {
		t.Fatal("sent despite the refusal")
	}
}

// M2: a long server-side outage never charges an attempt or dead-letters a
// row, and the worker backs off at pass level instead of hammering the server.
func TestInfrastructureOutageNeverDeadLettersAndBacksOffPerPass(t *testing.T) {
	for _, class := range []string{mail.ClassConnect, mail.ClassTLS, mail.ClassNoTLS, mail.ClassAuth, mail.ClassConfig} {
		w, _ := mailWorld(t, true)
		w.setAddress("ben@example.org", "ben@example.org")
		tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
		fs := &fakeSender{}
		for i := 0; i < 100; i++ {
			fs.errs = append(fs.errs, &mail.Error{Class: class})
		}
		o := opts(fs)
		o.MaxAttempts = 3
		for i := 0; i < 20; i++ {
			tu.Must(w.Svc.RunOutbox(w.Ctx, o))
			w.Clock.Advance(7 * time.Hour)
		}
		if fs.n < 6 {
			t.Fatalf("%s: the worker stopped trying (%d calls)", class, fs.n)
		}
		var attempts int
		_ = w.Store.DB().QueryRow(`SELECT attempts FROM mail_outbox`).Scan(&attempts)
		if attempts != 0 || outboxRows(t, w, "dead") != 0 || outboxRows(t, w, "pending") != 1 {
			t.Fatalf("%s: attempts=%d dead=%d", class, attempts, outboxRows(t, w, "dead"))
		}
		// Pass-level backoff: straight after a failure the sender is not called.
		tu.Must(w.Svc.RunOutbox(w.Ctx, o)) // fails, starts the pause
		before := fs.n
		tu.Must(w.Svc.RunOutbox(w.Ctx, o))
		if fs.n != before {
			t.Fatalf("%s: retried straight away", class)
		}
		// The server comes back: the mail goes out.
		fs.errs = nil
		w.Clock.Advance(7 * time.Hour)
		tu.Must(w.Svc.RunOutbox(w.Ctx, o))
		if len(fs.sent) != 1 {
			t.Fatalf("%s: not delivered after recovery", class)
		}
	}
}

// M3: a shutdown right after the send must not lose the sent mark.
func TestSentMarkSurvivesCancelledContext(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	ctx, cancel := context.WithCancel(w.Ctx)
	fs := &fakeSender{onSuccess: cancel}
	if _, err := w.Svc.RunOutbox(ctx, opts(fs)); err != nil {
		t.Fatal(err)
	}
	if outboxRows(t, w, "sent") != 1 {
		t.Fatal("sent mail not marked after the context ended; it would be sent twice")
	}
}

// M3: when a state write fails, the rest of the claimed batch is released.
func TestStateWriteFailureReleasesRestOfBatch(t *testing.T) {
	for _, op := range []string{"RescheduleMail", "DeadMail", "MarkMailSent"} {
		w, fst := mailWorld(t, true)
		w.setAddress("ben@example.org", "ben@example.org")
		for i := 0; i < 3; i++ {
			tu.Must(w.propose(w.a, w.bM, service.ProposerPays, int64(10+i)))
		}
		fs := &fakeSender{}
		switch op {
		case "RescheduleMail":
			fs.errs = []error{&mail.Error{Class: mail.ClassTemporary}}
		case "DeadMail":
			fs.errs = []error{&mail.Error{Class: mail.ClassPermanent, Permanent: true}}
		}
		fst.Arm(op, 1)
		if _, err := w.Svc.RunOutbox(w.Ctx, opts(fs)); err == nil {
			t.Fatalf("%s: injected failure swallowed", op)
		}
		fst.Disarm()
		var held int
		if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM mail_outbox WHERE lease_until > 0`).Scan(&held); err != nil {
			t.Fatal(err)
		}
		// Only the row whose write failed may stay leased.
		if held != 1 {
			t.Fatalf("%s: %d rows still leased, want 1", op, held)
		}
		var spent int
		_ = w.Store.DB().QueryRow(`SELECT COALESCE(SUM(attempts),0) FROM mail_outbox`).Scan(&spent)
		if spent != 1 {
			t.Fatalf("%s: attempts spent = %d, want 1", op, spent)
		}
	}
}

// L4: sent and dead rows are purged, and stale pending rows expire, on the
// regular purge path even when mail is disabled.
func TestPurgeHandlesMailQueueWhileDisabled(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 10))
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 20))
	tu.Must(w.Svc.RunOutbox(w.Ctx, opts(&fakeSender{})))
	if outboxRows(t, w, "sent") != 2 {
		t.Fatal("setup")
	}
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 30))
	// A service with mail disabled over the same database still cleans up.
	off, err := service.New(w.Store, service.Config{Clock: w.Clock, IDs: &tu.IDs{}}) // mail disabled
	if err != nil {
		t.Fatal(err)
	}
	w.Svc = off
	w.Clock.Advance(8 * 24 * time.Hour)
	if _, err := w.Svc.Purge(w.Ctx); err != nil {
		t.Fatal(err)
	}
	if outboxRows(t, w, "sent") != 0 {
		t.Fatal("sent rows survived the purge")
	}
	if outboxRows(t, w, "pending") != 1 {
		t.Fatal("a young pending row must stay")
	}
	w.Clock.Advance(service.MailPendingExpiry)
	if _, err := w.Svc.Purge(w.Ctx); err != nil {
		t.Fatal(err)
	}
	if outboxRows(t, w, "pending") != 0 || outboxRows(t, w, "dead") != 1 {
		t.Fatalf("stale pending row not expired: pending=%d dead=%d", outboxRows(t, w, "pending"), outboxRows(t, w, "dead"))
	}
	var class string
	_ = w.Store.DB().QueryRow(`SELECT last_error FROM mail_outbox`).Scan(&class)
	if class != "expired" {
		t.Fatalf("class %q", class)
	}
	w.Clock.Advance(91 * 24 * time.Hour)
	tu.Must(w.Svc.Purge(w.Ctx))
	if countRows(t, w.Env, "mail_outbox") != 0 {
		t.Fatal("dead rows never purged")
	}
}

// L5: a failed enqueue undoes only itself and the unit goes on; if the
// savepoint rollback itself fails the whole unit fails.
func TestEnqueueFailurePaths(t *testing.T) {
	w, fst := mailWorld(t, true)
	w.setAddress("ana@example.org", "ana@example.org")
	p := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	fst.Arm("EnqueueMail", 1)
	tu.Must(w.accept(w.b, p.ID)) // continue path: covered in detail by TestMailFaultDoesNotBlockAcceptance
	fst.Disarm()

	p2 := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 100))
	before := w.balance(w.b).Balance
	fst.Arm("EnqueueMailBroken", 1)
	_, err := w.accept(w.b, p2.ID)
	fst.Disarm()
	if err == nil || !errors.Is(err, store.ErrMailTxBroken) {
		t.Fatalf("a broken transaction must fail the unit, got %v", err)
	}
	if w.balance(w.b).Balance != before {
		t.Fatal("the unit committed despite the broken transaction")
	}
}

// At-least-once with a stable Message-ID: a crash between the send and the
// mark leaves the row leased; after the lease it is sent again with the same
// id, and a later pass sends nothing more.
func TestCrashBetweenSendAndMarkResendsWithSameMessageID(t *testing.T) {
	w, fst := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	fs := &fakeSender{}
	fst.Arm("MarkMailSent", 1)
	if _, err := w.Svc.RunOutbox(w.Ctx, opts(fs)); err == nil {
		t.Fatal("the injected failure was swallowed")
	}
	fst.Disarm()
	if len(fs.sent) != 1 || outboxRows(t, w, "pending") != 1 {
		t.Fatalf("sent=%d pending=%d", len(fs.sent), outboxRows(t, w, "pending"))
	}
	// Still leased: another pass right away must not send it again.
	tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if len(fs.sent) != 1 {
		t.Fatal("re-sent while the lease was held")
	}
	w.Clock.Advance(time.Hour)
	tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if len(fs.sent) != 2 || fs.sent[0].MessageID != fs.sent[1].MessageID || fs.sent[0].MessageID == "" {
		t.Fatalf("replay must reuse the Message-ID: %+v", fs.sent)
	}
	w.Clock.Advance(time.Hour)
	tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if len(fs.sent) != 2 || outboxRows(t, w, "sent") != 1 {
		t.Fatal("sent mail went out a third time")
	}
}

// Batches are bounded.
func TestOutboxBatchBounded(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	for i := 0; i < 5; i++ {
		tu.Must(w.propose(w.a, w.bM, service.ProposerPays, int64(10+i)))
	}
	o := opts(&fakeSender{})
	o.Batch = 2
	if rep := tu.Must(w.Svc.RunOutbox(w.Ctx, o)); rep.Sent != 2 {
		t.Fatalf("batch of 2 sent %d", rep.Sent)
	}
	if outboxRows(t, w, "pending") != 3 {
		t.Fatal("remaining rows not pending")
	}
}

// A mail body is the fixed catalogue text: no token value and no free text
// from other members, however they are seeded.
func TestMailBodyCarriesNoTokenOrMemberText(t *testing.T) {
	const canary = "Zq81canary"
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tok, _, err := w.Svc.CreateAPIToken(w.Ctx, w.b, service.TokenInput{Name: canary + "-token", Scopes: []domain.Scope{domain.ScopeRead}})
	if err != nil {
		t.Fatal(err)
	}
	tu.Must(w.Svc.ProposeTransaction(w.Ctx, w.a, w.net.ID, service.ProposeInput{CounterpartyID: w.bM.ID,
		Direction: service.ProposerPays, Amount: 500, Note: canary + " note", IdempotencyKey: w.Key()}))
	fs := &fakeSender{}
	tu.Must(w.Svc.RunOutbox(w.Ctx, opts(fs)))
	if len(fs.sent) != 1 {
		t.Fatalf("sent %d", len(fs.sent))
	}
	text := fs.sent[0].Subject + fs.sent[0].Body
	for _, bad := range []string{canary, tok, "500", "ana@", "Ana"} {
		if strings.Contains(text, bad) {
			t.Errorf("message contains %q:\n%s", bad, text)
		}
	}
	// The queue itself holds no text either.
	rows := tu.Must(w.Store.DB().Query(`SELECT * FROM mail_outbox`))
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		if row := fmt.Sprint(vals...); strings.Contains(row, canary) || strings.Contains(row, tok) {
			t.Fatalf("queue row carries secret or member text: %s", row)
		}
	}
}

// Clearing the address removes the unsent mail; erasure removes the queue
// rows and the address.
func TestClearAndErasureDeleteQueuedMail(t *testing.T) {
	w, _ := mailWorld(t, true)
	w.setAddress("ben@example.org", "ben@example.org")
	tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 500))
	if outboxRows(t, w, "pending") != 1 {
		t.Fatal("not queued")
	}
	if err := w.Svc.OperatorClearMailAddress(w.Ctx, system, "ben@example.org"); err != nil {
		t.Fatal(err)
	}
	if countRows(t, w.Env, "mail_outbox") != 0 || countRows(t, w.Env, "person_mail") != 0 {
		t.Fatal("clearing the address left mail behind")
	}

	w.setAddress("ben@example.org", "ben@example.org")
	p := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 100))
	tu.Must(w.Svc.CancelTransaction(w.Ctx, w.a, w.net.ID, service.CancelInput{TxID: p.ID, IdempotencyKey: w.Key()}))
	if outboxRows(t, w, "pending") == 0 {
		t.Fatal("nothing queued before erasure")
	}
	w.depart(w.admin, w.bM)
	if _, err := w.Svc.EraseMyData(w.Ctx, w.b, w.net.ID, "leaving", "correct horse battery"); err != nil {
		t.Fatalf("erase: %v", err)
	}
	if n := countRows(t, w.Env, "mail_outbox"); n != 0 {
		t.Fatalf("%d queued mails survived erasure", n)
	}
	if n := countRows(t, w.Env, "person_mail"); n != 0 {
		t.Fatalf("address survived erasure of the person: %d", n)
	}
}

func TestOperatorMailAddressValidation(t *testing.T) {
	w, _ := mailWorld(t, true)
	for _, bad := range []string{"", "ben@example.org\r\nBcc: x@example.org", "Ben <ben@example.org>", "nobody"} {
		if err := w.Svc.OperatorSetMailAddress(w.Ctx, system, "ben@example.org", bad); err == nil {
			t.Errorf("address %q accepted", bad)
		}
	}
	if err := w.Svc.OperatorSetMailAddress(w.Ctx, w.admin, "ben@example.org", "ben@example.org"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("a non-system actor set an address: %v", err)
	}
	if err := w.Svc.OperatorSetMailAddress(w.Ctx, system, "nobody@example.org", "x@example.org"); err == nil {
		t.Fatal("unknown login accepted")
	}
}
