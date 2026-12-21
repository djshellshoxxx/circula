package service_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type qa011Clock struct{ t time.Time }

func (c qa011Clock) Now() time.Time { return c.t }

// qa011World is newWorld over a store with a short busy timeout, so a held write
// lock turns into a timeout within milliseconds.
func qa011World(t *testing.T, busy time.Duration) (*world, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "circula.db")
	st, err := store.OpenWith(ctx, path, store.Options{BusyTimeout: busy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc, err := service.New(st, service.Config{Clock: qa011Clock{time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}, IDs: &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}})
	if err != nil {
		t.Fatal(err)
	}
	e := &tu.Env{T: t, Ctx: ctx, Store: st, Svc: svc, Clock: &tu.Clock{}}
	w := &world{Env: e}
	w.admin = e.Person("admin@example.org")
	w.net, w.adminM = e.Network(w.admin, "demo", nil)
	w.a, w.aM = e.Member(w.admin, w.net, "ana@example.org")
	w.b, w.bM = e.Member(w.admin, w.net, "ben@example.org")
	return w, path
}

// qa011Locker is a second writer: a separate connection that can hold SQLite's
// write lock, as another process would.
func qa011Locker(t *testing.T, path string) *sql.Conn {
	t.Helper()
	other, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	conn, err := other.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func qa011Retryable(err error) bool {
	return err != nil && domain.CodeOf(err) == domain.CodeUnavailable && domain.IsRetryable(err) && errors.Is(err, domain.ErrUnavailable)
}

// QA-011 / OPS-012: a ledger posting that cannot get the write lock inside the
// timeout fails as a retryable "unavailable" error, leaves every table
// byte-identical, and succeeds with the same idempotency key once the lock is
// released. The same holds for an adjustment.
func TestQA011PostingReturnsRetryableAndLeavesNoPartialState(t *testing.T) {
	w, path := qa011World(t, 40*time.Millisecond)
	conn := qa011Locker(t, path)
	ctx := context.Background()

	trade := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 1000))
	const acceptKey, adjustKey = "qa011-accept", "qa011-adjust"
	before := dbChecksum(t, w.Env)

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	// Both postings must give up within the bound while the write lock is held.
	// The wait uses a timer, not time.Now, so the test stays clock-free (QA-041).
	var accErr, adjErr error
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		_, accErr = w.Svc.AcceptTransaction(w.Ctx, w.b, w.net.ID, service.TxRef{TxID: trade.ID, IdempotencyKey: acceptKey})
		_, adjErr = w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{MemberID: w.aM.ID, Amount: 50,
			Direction: service.AdjustCredit, Reason: "qa011", IdempotencyKey: adjustKey})
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("two refused postings took over 5s: the busy timeout was not honoured")
	}
	if _, err := conn.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{"accept": accErr, "adjustment": adjErr} {
		if !qa011Retryable(err) {
			t.Errorf("%s under a held write lock: %v (code %s), want retryable unavailable", name, err, domain.CodeOf(err))
		} else if strings.Contains(err.Error(), "SQLITE") || strings.Contains(err.Error(), "locked") {
			t.Errorf("%s: driver text leaked into the message: %v", name, err)
		}
	}
	if after := dbChecksum(t, w.Env); after != before {
		t.Error("a timed-out posting changed the database (partial state)")
	}

	// Lock released: the same keys now go through, once.
	done := tu.Must(w.Svc.AcceptTransaction(w.Ctx, w.b, w.net.ID, service.TxRef{TxID: trade.ID, IdempotencyKey: acceptKey}))
	if done.Status != domain.TxCompleted {
		t.Fatalf("retried accept: %s", done.Status)
	}
	tu.Must(w.Svc.CreateAdjustment(w.Ctx, w.admin, w.net.ID, service.AdjustInput{MemberID: w.aM.ID, Amount: 50,
		Direction: service.AdjustCredit, Reason: "qa011", IdempotencyKey: adjustKey}))
	if got := w.balance(w.a).Balance; got != -1000+50 {
		t.Errorf("ana balance %d, want %d", got, -1000+50)
	}
	if got := w.balance(w.b).Balance; got != 1000 {
		t.Errorf("ben balance %d, want 1000", got)
	}
	sumInvariants(t, w, "qa011-single")
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("verify: %v", rep.Findings)
	}
}

// QA-011: seeded sustained contention. A second writer repeatedly takes the
// write lock, sometimes for longer than the busy timeout, while workers post
// trades that all touch one hot account. Every failure is a retryable
// "unavailable" error; workers retry with the same idempotency key; at the end
// the hot account's balance equals the sum of the trades that reported
// completion (no lost or doubled update), every completed transaction has
// exactly two entries (no partial state) and the ledger verifies.
func TestQA011SustainedContentionOnHotAccount(t *testing.T) {
	const busy = 30 * time.Millisecond
	w, path := qa011World(t, busy)
	conn := qa011Locker(t, path)
	ctx := context.Background()
	others := []struct {
		actor domain.Actor
		m     *domain.Member
	}{{w.b, w.bM}, {w.admin, w.adminM}}

	stop := make(chan struct{})
	var lockerWG sync.WaitGroup
	lockerWG.Add(1)
	go func() {
		defer lockerWG.Done()
		rng := rand.New(rand.NewSource(11))
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
				time.Sleep(time.Millisecond) // a worker holds the lock; try again
				continue
			}
			hold := 3 * time.Millisecond
			if rng.Intn(3) == 0 {
				hold = 3 * busy // longer than the timeout: waiting writers must give up
			}
			time.Sleep(hold)
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
			time.Sleep(time.Duration(rng.Intn(4)) * time.Millisecond)
		}
	}()

	var timeouts atomic.Int64
	call := func(fn func() error) error {
		for try := 0; try < 400; try++ {
			err := fn()
			if err == nil {
				return nil
			}
			if !qa011Retryable(err) {
				return err
			}
			timeouts.Add(1)
			time.Sleep(2 * time.Millisecond)
		}
		return errors.New("still unavailable after 400 attempts")
	}

	var mu sync.Mutex
	var hotWant int64 // expected balance of the hot account (ana)
	completed := 0
	var wg sync.WaitGroup
	const workers, ops = 4, 6
	for wi := 0; wi < workers; wi++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rng := rand.New(rand.NewSource(int64(wi) + 101))
			peer := others[wi%len(others)]
			for i := 0; i < ops; i++ {
				dir := service.ProposerPays
				if rng.Intn(2) == 0 {
					dir = service.ProposerIsPaid
				}
				amt := 1 + rng.Int63n(30)
				var tx *domain.Transaction
				if err := call(func() (err error) {
					tx, err = w.Svc.ProposeTransaction(w.Ctx, peer.actor, w.net.ID, service.ProposeInput{
						CounterpartyID: w.aM.ID, Direction: dir, Amount: amt, IdempotencyKey: fmt.Sprintf("q11-p-%d-%d", wi, i)})
					return err
				}); err != nil {
					t.Errorf("propose %d/%d: %v", wi, i, err)
					continue
				}
				var done *domain.Transaction
				if err := call(func() (err error) {
					done, err = w.Svc.AcceptTransaction(w.Ctx, w.a, w.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: fmt.Sprintf("q11-a-%d-%d", wi, i)})
					return err
				}); err != nil {
					t.Errorf("accept %d/%d: %v", wi, i, err)
					continue
				}
				if done.Status != domain.TxCompleted || done.Amount != amt {
					t.Errorf("accepted trade came back %s amount %d, want completed %d", done.Status, done.Amount, amt)
					continue
				}
				mu.Lock()
				completed++
				if done.PayerMemberID == w.aM.ID {
					hotWant -= done.Amount
				} else {
					hotWant += done.Amount
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	close(stop)
	lockerWG.Wait()

	if completed != workers*ops {
		t.Errorf("%d of %d trades completed", completed, workers*ops)
	}
	if timeouts.Load() == 0 {
		t.Error("no posting ever timed out: the contention scenario is too weak to test anything")
	}
	if got := w.balance(w.a).Balance; got != hotWant {
		t.Errorf("hot account balance %d, completed trades say %d (lost or doubled update)", got, hotWant)
	}
	var tx, entries int
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM transactions WHERE status = 'completed'`).Scan(&tx); err != nil {
		t.Fatal(err)
	}
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM entries`).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if tx != completed || entries != 2*tx {
		t.Errorf("completed transactions %d (reported %d), entries %d: partial state", tx, completed, entries)
	}
	sumInvariants(t, w, "qa011-sustained")
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("verify: %v", rep.Findings)
	}
}
