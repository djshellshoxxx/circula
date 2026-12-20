package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// TestARC016CancelBeforeCommitRollsBackAndLeavesStoreUsable proves that if the
// request context is cancelled inside Update after writes have executed and
// right before COMMIT, SQLite rolls back completely, emits no post-commit audit
// sink events, and stays clean for subsequent commits.
func TestARC016CancelBeforeCommitRollsBackAndLeavesStoreUsable(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "arc016_cancel.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	var sinkCount atomic.Int64
	st.SetAuditSink(func(*domain.AuditEvent) {
		sinkCount.Add(1)
	})

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// Seed a baseline person so the database is non-empty.
	if err := st.Update(ctx, func(tx store.Tx) error {
		return tx.InsertPerson(&domain.Person{
			ID:        "018f0000-0000-7000-8000-000000000001",
			Login:     "baseline@example.org",
			CreatedAt: now,
		}, "h")
	}); err != nil {
		t.Fatalf("baseline commit: %v", err)
	}

	before := tu.Snapshot(t, st.DB())
	sinkBefore := sinkCount.Load()

	// Cancel ctx inside fn AFTER writing a row and appending an audit event,
	// then return nil so SQLite.run reaches the pre-COMMIT context check.
	reqCtx, cancel := context.WithCancel(ctx)
	err = st.Update(reqCtx, func(tx store.Tx) error {
		if err := tx.InsertPerson(&domain.Person{
			ID:        "018f0000-0000-7000-8000-000000000002",
			Login:     "rolledback@example.org",
			CreatedAt: now,
		}, "h"); err != nil {
			return err
		}
		if err := tx.InsertAudit(&domain.AuditEvent{
			ID:         "018f0000-0000-7000-8000-0000000000a2",
			Seq:        1,
			ActorType:  domain.ActorSystem,
			Action:     "test.cancelled",
			TargetType: "person",
			TargetID:   "018f0000-0000-7000-8000-000000000002",
			OccurredAt: now,
		}); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Update with ctx cancelled before COMMIT: err = %v, want context.Canceled", err)
	}

	if changed := before.Changed(tu.Snapshot(t, st.DB())); len(changed) != 0 {
		t.Fatalf("database changed after cancelled pre-COMMIT unit: %v", changed)
	}
	if got := sinkCount.Load(); got != sinkBefore {
		t.Fatalf("post-commit audit sink fired %d times on rolled-back unit; want 0", got-sinkBefore)
	}

	// Verify the pool and write gate remain healthy for subsequent commits.
	if err := st.Update(ctx, func(tx store.Tx) error {
		return tx.InsertPerson(&domain.Person{
			ID:        "018f0000-0000-7000-8000-000000000003",
			Login:     "aftercancel@example.org",
			CreatedAt: now,
		}, "h")
	}); err != nil {
		t.Fatalf("subsequent commit after rollback: %v", err)
	}

	if err := st.View(ctx, func(tx store.Tx) error {
		if _, _, err := tx.GetPersonByLogin("rolledback@example.org"); err == nil {
			t.Errorf("rolled-back person unexpectedly persisted")
		}
		if _, _, err := tx.GetPersonByLogin("aftercancel@example.org"); err != nil {
			t.Errorf("subsequent committed person missing: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestARC016AlreadyCancelledContextNeverStartsUpdate proves that an already
// cancelled context fails fast before invoking fn.
func TestARC016AlreadyCancelledContextNeverStartsUpdate(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "arc016_precancel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()

	called := false
	err = st.Update(cancelledCtx, func(store.Tx) error {
		called = true
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Update with already-cancelled ctx: err = %v, want context.Canceled", err)
	}
	if called {
		t.Fatal("Update invoked fn despite already-cancelled context")
	}
}

// TestARC016PostingCancelledBeforeCommitRollsBackLedger proves at the
// service+SQLite boundary that cancelling the context right before COMMIT of an
// AcceptTransaction posting leaves the trade proposed, entries empty, balances
// untouched, and VerifyLedger clean.
func TestARC016PostingCancelledBeforeCommitRollsBackLedger(t *testing.T) {
	var cancelNext context.CancelFunc
	fx := tu.NewEnvWith(t, func(inner store.Store) store.Store {
		return &cancelBeforeCommitStore{Store: inner, cancel: &cancelNext}
	})
	admin := fx.Person("admin@example.org")
	net, _ := fx.Network(admin, "arc016-net", nil)
	alice, _ := fx.Member(admin, net, "alice@example.org")
	bob, bobM := fx.Member(admin, net, "bob@example.org")

	proposed := tu.Must(fx.Svc.ProposeTransaction(fx.Ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         2500,
		IdempotencyKey: fx.Key(),
	}))
	before := tu.Snapshot(t, fx.Store.DB())

	postCtx, cancel := context.WithCancel(fx.Ctx)
	defer cancel()
	cancelNext = cancel

	idemKey := fx.Key()
	_, err := fx.Svc.AcceptTransaction(postCtx, bob, net.ID, service.TxRef{
		TxID:           proposed.ID,
		IdempotencyKey: idemKey,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("AcceptTransaction cancelled before COMMIT: err = %v, want context.Canceled", err)
	}
	if changed := before.Changed(tu.Snapshot(t, fx.Store.DB())); len(changed) != 0 {
		t.Fatalf("ledger state changed after pre-COMMIT cancellation: %v", changed)
	}

	// Retry with the same IdempotencyKey after cancellation must succeed cleanly.
	completed, err := fx.Svc.AcceptTransaction(fx.Ctx, bob, net.ID, service.TxRef{
		TxID:           proposed.ID,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		t.Fatalf("retry AcceptTransaction after rollback: %v", err)
	}
	if completed.Status != domain.TxCompleted {
		t.Fatalf("retry status = %s, want completed", completed.Status)
	}
	rep := tu.Must(fx.Svc.VerifyLedger(fx.Ctx, domain.SystemActor("arc016-test"), net.ID))
	if !rep.OK || len(rep.Findings) != 0 {
		t.Fatalf("VerifyLedger failed after rollback + retry: %+v", rep)
	}
}

type cancelBeforeCommitStore struct {
	store.Store
	cancel *context.CancelFunc
}

func (s *cancelBeforeCommitStore) Update(ctx context.Context, fn func(store.Tx) error) error {
	return s.Store.Update(ctx, func(tx store.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		if s.cancel != nil && *s.cancel != nil {
			c := *s.cancel
			*s.cancel = nil
			c()
		}
		return nil
	})
}
