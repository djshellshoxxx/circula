//go:build linux

package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	truncateFixtureEnv = "CIRCULA_L9_WAL_TRUNCATE_FIXTURE"
	truncateKey        = "l9-checkpoint-wal-truncate"
)

type truncateFixture struct {
	walFaultFixture
	Prior string
}

type truncateEvidence struct {
	Committed  tu.State
	WAL        [sha256.Size]byte
	FailedFD   int32
	SQLiteCode int
}

// L9 / LED-4 / LED-6 / DAT-025. An error shrinking the WAL after checkpoint backfill
// must preserve both trades and the target's published idempotency result.
func TestSQLiteCheckpointWALTruncateFailurePreservesCommittedTrade(t *testing.T) {
	if raw := os.Getenv(truncateFixtureEnv); raw != "" {
		checkpointWALTruncateChild(t, raw)
		return
	}
	w := newWorld(t, nil)
	prior := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 1500))
	target := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 300))
	f := truncateFixture{walFaultFixture: walFaultFixture{Network: w.net.ID, Proposal: target.ID, Actor: w.b, Now: w.Clock.Now()}, Prior: prior.ID}
	var seq int
	var name string
	tu.Must(0, w.Store.DB().QueryRow("PRAGMA database_list").Scan(&seq, &name, &f.Path))
	tu.Must(0, w.Store.Close())

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), truncateFixtureEnv+"="+string(tu.Must(json.Marshal(f))))
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("checkpoint WAL truncate child: %v\n%s%s", err, out, diagnostics.String())
	}
	var evidence truncateEvidence
	tu.Must(0, json.Unmarshal(out, &evidence))
	t.Logf("checkpoint WAL ftruncate(fd=%d, length=0): SQLite code %d, original callback restored", evidence.FailedFD, evidence.SQLiteCode)
	if sha256.Sum256(tu.Must(os.ReadFile(f.Path+"-wal"))) != evidence.WAL {
		t.Fatal("WAL bytes changed after the failed truncate and abrupt exit")
	}
	reopen := func() {
		st := tu.Must(store.Open(w.Ctx, f.Path))
		t.Cleanup(func() { _ = st.Close() })
		st.DB().SetMaxOpenConns(1)
		st.DB().SetMaxIdleConns(1)
		w.Store = st
		w.Svc = tu.Must(service.New(st, service.Config{Clock: w.Clock, Argon: qa010Argon}))
		if changed := evidence.Committed.Changed(tu.Snapshot(t, st.DB())); len(changed) != 0 {
			t.Fatalf("reopen changed committed state: %v", changed)
		}
		requireVerified(t, w.Env, w.admin, f.Network)
	}
	reopen()
	observer := &countObs{}
	w.Svc.SetObserver(observer)
	sinkCalls := 0
	w.Store.SetAuditSink(func(*domain.AuditEvent) { sinkCalls++ })
	replay := tu.Must(w.Svc.AcceptTransaction(w.Ctx, f.Actor, f.Network, service.TxRef{TxID: f.Proposal, IdempotencyKey: truncateKey}))
	if replay.ID != f.Proposal || !replay.IsPosted() || observer.replayed.Load() != 1 || observer.posted.Load() != 0 || sinkCalls != 0 {
		t.Fatalf("replay id=%s status=%s replayed=%d posted=%d sink=%d", replay.ID, replay.Status, observer.replayed.Load(), observer.posted.Load(), sinkCalls)
	}
	if changed := evidence.Committed.Changed(tu.Snapshot(t, w.Store.DB())); len(changed) != 0 {
		t.Fatalf("original-key replay changed committed state: %v", changed)
	}
	requireWALTruncated(t, w.Store.DB(), f.Path)
	if sinkCalls != 0 || observer.posted.Load() != 0 || observer.replayed.Load() != 1 {
		t.Fatal("healthy checkpoint republished posting effects")
	}
	tu.Must(0, w.Store.Close())
	reopen()
	var integrity string
	tu.Must(0, w.Store.DB().QueryRow("PRAGMA integrity_check").Scan(&integrity))
	if integrity != "ok" {
		t.Fatalf("integrity after healthy checkpoint and reopen: %s", integrity)
	}
}

func requireWALTruncated(t *testing.T, db *sql.DB, path string) {
	t.Helper()
	var busy, frames, checkpointed int
	tu.Must(0, db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed))
	if size := tu.Must(os.Stat(path + "-wal")).Size(); busy != 0 || frames != 0 || checkpointed != 0 || size != 0 {
		t.Fatalf("checkpoint busy=%d frames=%d checkpointed=%d WAL bytes=%d", busy, frames, checkpointed, size)
	}
}

func checkpointWALTruncateChild(t *testing.T, raw string) {
	var f truncateFixture
	tu.Must(0, json.Unmarshal([]byte(raw), &f))
	ctx := context.Background()
	st := tu.Must(store.Open(ctx, f.Path))
	db := st.DB()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	tu.Must(db.Exec("PRAGMA wal_autocheckpoint=0"))
	e := &tu.Env{T: t, Ctx: ctx, Store: st}
	e.Svc = tu.Must(service.New(st, service.Config{Clock: walFaultClock{f.Now}, Argon: qa010Argon}))
	accept := func(id, key string) *domain.Transaction {
		return tu.Must(e.Svc.AcceptTransaction(ctx, f.Actor, f.Network, service.TxRef{TxID: id, IdempotencyKey: key}))
	}
	if !accept(f.Prior, truncateKey+"-prior").IsPosted() {
		t.Fatal("prior trade did not post")
	}
	probe := withWALTruncateHook(t, f.Path, false, func() {
		requireWALTruncated(t, db, f.Path)
	})
	if probe.forwarded != 1 || probe.failed != 0 {
		t.Fatalf("VFS did not forward prior WAL truncate: forwarded=%d failed=%d", probe.forwarded, probe.failed)
	}

	before := snapLedger(t, e, f.Network)
	prior := tu.Snapshot(t, db)
	observer := &countObs{}
	e.Svc.SetObserver(observer)
	sinkCalls := 0
	st.SetAuditSink(func(*domain.AuditEvent) { sinkCalls++ })
	posted := accept(f.Proposal, truncateKey)
	after := snapLedger(t, e, f.Network)
	committed := tu.Snapshot(t, db)
	if !posted.IsPosted() || posted.ID != f.Proposal || posted.Amount != 300 || posted.LedgerSeq != before.MaxSeq+1 ||
		after.Entries != before.Entries+2 || after.MaxSeq != posted.LedgerSeq || after.StatusEvents != before.StatusEvents+1 ||
		after.Balances[posted.PayerAccountID] != before.Balances[posted.PayerAccountID]-300 ||
		after.Balances[posted.PayeeAccountID] != before.Balances[posted.PayeeAccountID]+300 ||
		after.Idempotency != before.Idempotency+1 || committed.AuditEvents != prior.AuditEvents+1 ||
		committed.Tables["notifications"] == prior.Tables["notifications"] || committed.Tables["audit_heads"] == prior.Tables["audit_heads"] {
		t.Fatal("target trade did not commit its posting, sequence, history, audit, notice and idempotency record")
	}
	if sinkCalls != 1 || observer.posted.Load() != 1 || observer.replayed.Load() != 0 {
		t.Fatal("target trade did not publish exactly once before checkpoint")
	}
	wal := tu.Must(os.ReadFile(f.Path + "-wal"))
	if len(wal) <= 32 {
		t.Fatalf("expected committed WAL frames before truncate: %d bytes", len(wal))
	}
	var busy, frames, checkpointed int
	var fault error
	hook := withWALTruncateHook(t, f.Path, true, func() {
		fault = db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed)
	})
	var sqliteErr *sqlite.Error
	if hook.failed != 1 || !errors.As(fault, &sqliteErr) || sqliteErr.Code() != sqlite3.SQLITE_IOERR_TRUNCATE {
		t.Fatalf("want one WAL ftruncate(fd, 0) failure and SQLITE_IOERR_TRUNCATE: fd=%d failed=%d forwarded=%d busy=%d frames=%d checkpointed=%d error=%T %v",
			hook.failedFD, hook.failed, hook.forwarded, busy, frames, checkpointed, fault, fault)
	}
	if changed := committed.Changed(tu.Snapshot(t, db)); len(changed) != 0 {
		t.Fatalf("failed truncate changed live committed state: %v", changed)
	}
	requireVerified(t, e, domain.SystemActor("l9-wal-truncate"), f.Network)
	if sinkCalls != 1 || observer.posted.Load() != 1 || observer.replayed.Load() != 0 {
		t.Fatal("checkpoint failure republished the committed trade")
	}
	tu.Must(0, json.NewEncoder(os.Stdout).Encode(truncateEvidence{Committed: committed, WAL: sha256.Sum256(wal), FailedFD: hook.failedFD, SQLiteCode: sqliteErr.Code()}))
	// Leave DB, WAL and SHM as the child saw them. Last-close checkpointing
	// would change the files before the parent exercised recovery.
	os.Exit(0)
}
