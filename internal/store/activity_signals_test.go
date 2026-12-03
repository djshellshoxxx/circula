package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// signalFixture is a network with two members and signals switched off, so
// the service raises nothing on its own and each test writes its own rows.
func signalFixture(t *testing.T) (*testutil.Env, *domain.Network, *domain.Member, *domain.Member) {
	t.Helper()
	e := testutil.NewEnv(t)
	admin := e.Person("admin")
	net, _ := e.Network(admin, "signals", func(p *domain.Policy) { p.ActivitySignalsEnabled = false })
	_, a := e.Member(admin, net, "alice")
	_, b := e.Member(admin, net, "bob")
	return e, net, a, b
}

func signalRow(netID, id, kind, member, other string, period time.Time) store.ActivitySignal {
	return store.ActivitySignal{ID: id, NetworkID: netID, Kind: kind, MemberID: member, OtherMemberID: other,
		PeriodStart: period, Window: time.Hour, Observed: 21, Threshold: 20, RaisedAt: period.Add(time.Minute)}
}

func insertSignal(t *testing.T, e *testutil.Env, s store.ActivitySignal) bool {
	t.Helper()
	var inserted bool
	if err := e.Store.Update(e.Ctx, func(tx store.Tx) (err error) {
		inserted, err = tx.InsertActivitySignal(s)
		return err
	}); err != nil {
		t.Fatalf("insert %s: %v", s.ID, err)
	}
	return inserted
}

// SEC-026: one signal per network, kind, member (or pair) and period is a
// database fact; a second insert for the same key writes nothing, in the same
// unit or a later one, and other periods, kinds and members are independent.
func TestSEC026SignalStoreOncePerPeriod(t *testing.T) {
	e, net, a, b := signalFixture(t)
	period := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	lo, hi := a.ID, b.ID
	if hi < lo {
		lo, hi = hi, lo
	}
	if !insertSignal(t, e, signalRow(net.ID, "sig-1", domain.SignalVelocity, a.ID, "", period)) {
		t.Fatal("first velocity signal not inserted")
	}
	if insertSignal(t, e, signalRow(net.ID, "sig-2", domain.SignalVelocity, a.ID, "", period)) {
		t.Fatal("second velocity signal for the same period inserted")
	}
	if err := e.Store.Update(e.Ctx, func(tx store.Tx) error {
		for _, id := range []string{"sig-3", "sig-4"} {
			ok, err := tx.InsertActivitySignal(signalRow(net.ID, id, domain.SignalReciprocal, lo, hi, period))
			if err != nil {
				return err
			}
			if ok != (id == "sig-3") {
				t.Errorf("reciprocal %s inserted=%v", id, ok)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []store.ActivitySignal{
		signalRow(net.ID, "sig-5", domain.SignalVelocity, a.ID, "", period.Add(time.Hour)), // next period
		signalRow(net.ID, "sig-6", domain.SignalVelocity, b.ID, "", period),                // other member
	} {
		if !insertSignal(t, e, s) {
			t.Errorf("%s not inserted", s.ID)
		}
	}
	var got []string
	if err := e.Store.View(e.Ctx, func(tx store.Tx) error {
		rows, err := tx.ListActivitySignals(net.ID, store.ActivitySignalFilter{Limit: 50})
		for _, r := range rows {
			got = append(got, r.ID)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"sig-6", "sig-5", "sig-3", "sig-1"}; !equalStrings(got, want) {
		t.Fatalf("stored signals %v, want %v (newest id first)", got, want)
	}
}

// SEC-026: a signal is never edited, only resolved once. The database refuses
// every UPDATE except the open-to-resolved transition, refuses a second
// resolution and a row inserted already resolved, lets REPLACE neither
// overwrite a stored signal by id nor by key, and the CHECK and foreign-key
// constraints refuse malformed rows. Deleting is allowed (retention, erasure).
func TestSEC026SignalRowsResolveOnce(t *testing.T) {
	e, net, a, b := signalFixture(t)
	period := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	insertSignal(t, e, signalRow(net.ID, "sig-1", domain.SignalVelocity, a.ID, "", period))
	db := e.Store.DB()
	raised := period.Add(time.Minute).UnixMilli()
	for _, q := range []string{
		`UPDATE activity_signals SET observed = 99 WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET threshold = 1 WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET member_id = '` + b.ID + `' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET kind = 'reciprocal' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET id = 'sig-x' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET raised_at = raised_at + 1 WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET resolved_at = NULL WHERE id = 'sig-1'`, // no-op update of an open row
		// A resolution needs every column, a known outcome and a reason.
		`UPDATE activity_signals SET resolved_at = ` + itoa64(raised) + ` WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET resolved_at = ` + itoa64(raised) + `, resolved_by = '` + b.ID + `', outcome = 'bogus', resolution_reason = 'x' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET resolved_at = ` + itoa64(raised) + `, resolved_by = '` + b.ID + `', outcome = 'no-action', resolution_reason = '  ' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET resolved_at = ` + itoa64(raised-1) + `, resolved_by = '` + b.ID + `', outcome = 'no-action', resolution_reason = 'x' WHERE id = 'sig-1'`,
		`INSERT OR REPLACE INTO activity_signals(id,network_id,kind,member_id,period_start,window_ms,observed,threshold,raised_at)
			VALUES ('sig-1','` + net.ID + `','velocity','` + b.ID + `',0,3600000,99,1,1)`,
		// Never inserted resolved.
		`INSERT INTO activity_signals(id,network_id,kind,member_id,period_start,window_ms,observed,threshold,raised_at,resolved_at,resolved_by,outcome,resolution_reason)
			VALUES ('sig-r','` + net.ID + `','velocity','` + b.ID + `',0,3600000,99,1,1,2,'` + a.ID + `','no-action','x')`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("accepted: %s", q)
		}
	}
	// REPLACE on the deduplication key is a no-op, not an overwrite.
	if _, err := db.Exec(`INSERT OR REPLACE INTO activity_signals(id,network_id,kind,member_id,period_start,window_ms,observed,threshold,raised_at)
		VALUES ('sig-other',?,'velocity',?,?,3600000,99,1,?)`, net.ID, a.ID, period.UnixMilli(), period.UnixMilli()+1); err != nil {
		t.Fatalf("key REPLACE: %v", err)
	}
	var id string
	var observed, n int
	testutil.Must(0, db.QueryRow(`SELECT id, observed FROM activity_signals`).Scan(&id, &observed))
	testutil.Must(0, db.QueryRow(`SELECT COUNT(*) FROM activity_signals`).Scan(&n))
	if n != 1 || id != "sig-1" || observed != 21 {
		t.Fatalf("stored signal changed: n=%d id=%s observed=%d", n, id, observed)
	}
	// The one permitted update: open to resolved, once.
	resolve := func(by, outcome, reason string) (bool, error) {
		var done bool
		err := e.Store.Update(e.Ctx, func(tx store.Tx) (err error) {
			done, err = tx.ResolveActivitySignal(net.ID, "sig-1", by, outcome, reason, period.Add(2*time.Minute))
			return err
		})
		return done, err
	}
	if done, err := resolve(b.ID, domain.SignalActionTaken, "looked into it"); err != nil || !done {
		t.Fatalf("resolve = %v, %v", done, err)
	}
	if done, err := resolve(a.ID, domain.SignalNoAction, "again"); err != nil || done {
		t.Fatalf("second resolve = %v, %v; want no change", done, err)
	}
	for _, q := range []string{
		`UPDATE activity_signals SET resolution_reason = 'edited' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET outcome = 'no-action' WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET resolved_at = resolved_at + 1 WHERE id = 'sig-1'`,
		`UPDATE activity_signals SET resolved_at = NULL, resolved_by = NULL, outcome = NULL, resolution_reason = NULL WHERE id = 'sig-1'`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("accepted on a resolved signal: %s", q)
		}
	}
	var gotBy, gotOutcome, gotReason string
	testutil.Must(0, db.QueryRow(`SELECT resolved_by, outcome, resolution_reason FROM activity_signals WHERE id = 'sig-1'`).Scan(&gotBy, &gotOutcome, &gotReason))
	if gotBy != b.ID || gotOutcome != domain.SignalActionTaken || gotReason != "looked into it" {
		t.Fatalf("resolution changed: %s %s %s", gotBy, gotOutcome, gotReason)
	}
	// A resolver of another network is refused by the composite foreign key.
	other, otherMember := e.Network(e.Person("carol"), "elsewhere", nil)
	_ = otherMember
	insertSignal(t, e, signalRow(net.ID, "sig-2", domain.SignalVelocity, b.ID, "", period))
	if _, err := db.Exec(`UPDATE activity_signals SET resolved_at = ?, resolved_by = ?, outcome = 'no-action', resolution_reason = 'x' WHERE id = 'sig-2'`,
		raised+1, otherMember.ID); err == nil {
		t.Error("resolver from another network accepted")
	}
	_ = other
	// Deleting is allowed: the purge job and member erasure do it.
	if _, err := db.Exec(`DELETE FROM activity_signals WHERE id = 'sig-1'`); err != nil {
		t.Fatalf("delete refused: %v", err)
	}
	lo, hi := a.ID, b.ID
	if hi < lo {
		lo, hi = hi, lo
	}
	foreign, _ := e.Network(e.Person("dave"), "elsewhere2", nil)
	bad := []store.ActivitySignal{
		func() store.ActivitySignal {
			s := signalRow(net.ID, "b1", domain.SignalVelocity, a.ID, "", period.Add(3*time.Hour))
			s.Observed = 20 // not above the threshold
			return s
		}(),
		signalRow(net.ID, "b2", domain.SignalReciprocal, hi, lo, period),     // pair not ordered
		signalRow(net.ID, "b3", domain.SignalVelocity, a.ID, b.ID, period),   // velocity names one member
		signalRow(net.ID, "b4", domain.SignalReciprocal, a.ID, "", period),   // reciprocal needs two
		signalRow(foreign.ID, "b5", domain.SignalVelocity, a.ID, "", period), // member of another network
		signalRow(net.ID, "b6", "bogus", a.ID, "", period.Add(2*time.Hour)),  // unknown kind
		func() store.ActivitySignal {
			s := signalRow(net.ID, "b7", domain.SignalVelocity, b.ID, "", period.Add(4*time.Hour))
			s.RaisedAt = period.Add(6 * time.Hour)
			return s
		}(),
	}
	for _, s := range bad {
		err := e.Store.Update(e.Ctx, func(tx store.Tx) error { _, err := tx.InsertActivitySignal(s); return err })
		if err == nil {
			t.Errorf("malformed signal %s accepted", s.ID)
		}
	}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// SEC-026: the purge query deletes only signals resolved before the cutoff and
// reports them per network; erasure deletes every signal naming the member as
// either member of a pair, open or resolved, in that network only.
func TestSEC026SignalDeletes(t *testing.T) {
	e, net, a, b := signalFixture(t)
	admin := e.Person("admin2")
	net2, _ := e.Network(admin, "second", nil)
	_, c := e.Member(admin, net2, "carol")
	lo, hi := a.ID, b.ID
	if hi < lo {
		lo, hi = hi, lo
	}
	p := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for i, s := range []store.ActivitySignal{
		signalRow(net.ID, "old", domain.SignalVelocity, a.ID, "", p),
		signalRow(net.ID, "new", domain.SignalVelocity, b.ID, "", p),
		signalRow(net.ID, "open", domain.SignalVelocity, b.ID, "", p.Add(time.Hour)),
		signalRow(net.ID, "pair", domain.SignalReciprocal, lo, hi, p.Add(2*time.Hour)),
		signalRow(net2.ID, "other", domain.SignalVelocity, c.ID, "", p),
	} {
		_ = i
		insertSignal(t, e, s)
	}
	resolveAt := func(net, id, by string, at time.Time) {
		testutil.Must(0, e.Store.Update(e.Ctx, func(tx store.Tx) error {
			_, err := tx.ResolveActivitySignal(net, id, by, domain.SignalNoAction, "ok", at)
			return err
		}))
	}
	resolveAt(net.ID, "old", b.ID, p.Add(time.Hour))
	resolveAt(net.ID, "new", a.ID, p.Add(48*time.Hour))
	resolveAt(net2.ID, "other", c.ID, p.Add(time.Hour))
	var del map[string]int64
	testutil.Must(0, e.Store.Update(e.Ctx, func(tx store.Tx) (err error) {
		del, err = tx.DeleteResolvedSignalsBefore(p.Add(24*time.Hour), p.Add(24*time.Hour), 100)
		return err
	}))
	if del[net.ID] != 1 || del[net2.ID] != 1 || len(del) != 2 {
		t.Fatalf("purged %v, want one signal in each network", del)
	}
	var n int64
	testutil.Must(0, e.Store.Update(e.Ctx, func(tx store.Tx) (err error) {
		n, err = tx.DeleteSignalsOfMember(net.ID, a.ID)
		return err
	}))
	if n != 1 { // only the pair; "old" is gone, "new" names b, "open" names b
		t.Fatalf("erasure of a deleted %d signals, want 1 (the pair)", n)
	}
	var ids []string
	testutil.Must(0, e.Store.View(e.Ctx, func(tx store.Tx) error {
		rows, err := tx.ListActivitySignals(net.ID, store.ActivitySignalFilter{Limit: 50})
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return err
	}))
	if !equalStrings(ids, []string{"open", "new"}) {
		t.Fatalf("left %v, want [open new]", ids)
	}
}

// SEC-026: a savepoint rolls back only its own writes, including the audit
// chain head and the post-commit audit sink, and the unit stays usable.
func TestSEC026SavepointRollsBackOnlyItsWrites(t *testing.T) {
	e, net, a, _ := signalFixture(t)
	var sunk []string
	e.Store.SetAuditSink(func(ev *domain.AuditEvent) { sunk = append(sunk, ev.ID) })
	defer e.Store.SetAuditSink(nil)
	period := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	boom := errors.New("signal failed")
	err := e.Store.Update(e.Ctx, func(tx store.Tx) error {
		seq, prev, err := tx.LastAudit(net.ID)
		if err != nil {
			return err
		}
		ev := func(id string) *domain.AuditEvent {
			return &domain.AuditEvent{ID: id, NetworkID: net.ID, Seq: seq + 1, OccurredAt: period, ActorType: domain.ActorSystem,
				Action: "x.y", PrevHash: prev, Hash: "h-" + id}
		}
		got := tx.Savepoint(func() error {
			if _, err := tx.InsertActivitySignal(signalRow(net.ID, "sig-rolled-back", domain.SignalVelocity, a.ID, "", period)); err != nil {
				return err
			}
			if err := tx.InsertAudit(ev("audit-rolled-back")); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(got, boom) {
			t.Errorf("Savepoint returned %v, want the callback error", got)
		}
		// The rolled-back head no longer blocks the same sequence number.
		if err := tx.InsertAudit(ev("audit-kept")); err != nil {
			return err
		}
		return tx.Savepoint(func() error {
			_, err := tx.InsertActivitySignal(signalRow(net.ID, "sig-kept", domain.SignalVelocity, a.ID, "", period))
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	rows := testutil.Must(e.Store.DB().Query(`SELECT id FROM activity_signals UNION ALL SELECT id FROM audit_events WHERE id LIKE 'audit-%'`))
	for rows.Next() {
		var id string
		testutil.Must(0, rows.Scan(&id))
		ids = append(ids, id)
	}
	_ = rows.Close()
	sort.Strings(ids)
	if want := []string{"audit-kept", "sig-kept"}; !equalStrings(ids, want) {
		t.Fatalf("committed rows %v, want %v", ids, want)
	}
	if !equalStrings(sunk, []string{"audit-kept"}) {
		t.Fatalf("audit sink got %v, want only the committed event", sunk)
	}
}

// SEC-026: the counts behind the signals. Proposals count by proposer in any
// later status; completed trades count per direction, by completion time.
func TestSEC026SignalCounts(t *testing.T) {
	e := testutil.NewEnv(t)
	admin := e.Person("admin")
	net, _ := e.Network(admin, "counts", func(p *domain.Policy) { p.ActivitySignalsEnabled = false })
	a, am := e.Member(admin, net, "alice")
	b, bm := e.Member(admin, net, "bob")
	start := e.Clock.Now()
	e.Trade(net.ID, a, b, am, bm, 100)
	e.Trade(net.ID, a, b, am, bm, 100)
	e.Clock.Advance(time.Minute)
	e.Trade(net.ID, b, a, bm, am, 100)
	open := testutil.Must(e.Svc.ProposeTransaction(e.Ctx, a, net.ID, service.ProposeInput{CounterpartyID: bm.ID,
		Direction: service.ProposerIsPaid, Amount: 1, IdempotencyKey: e.Key()}))
	testutil.Must(e.Svc.CancelTransaction(e.Ctx, a, net.ID, service.CancelInput{TxID: open.ID, IdempotencyKey: e.Key()}))
	if err := e.Store.View(context.Background(), func(tx store.Tx) error {
		check := func(what string, got, want int) {
			if got != want {
				t.Errorf("%s = %d, want %d", what, got, want)
			}
		}
		n, err := tx.CountProposalsSince(net.ID, am.ID, start.Add(-time.Millisecond), e.Clock.Now())
		if err != nil {
			return err
		}
		check("alice's proposals", n, 3)
		n, err = tx.CountProposalsSince(net.ID, am.ID, start, e.Clock.Now())
		if err != nil {
			return err
		}
		check("alice's proposals strictly after the first instant", n, 1)
		ab, ba, err := tx.CountCompletedTradesBetween(net.ID, am.AccountID, bm.AccountID, start.Add(-time.Millisecond), e.Clock.Now())
		if err != nil {
			return err
		}
		check("alice to bob", ab, 2)
		check("bob to alice", ba, 1)
		ab, ba, err = tx.CountCompletedTradesBetween(net.ID, am.AccountID, bm.AccountID, start, e.Clock.Now())
		if err != nil {
			return err
		}
		check("alice to bob after start", ab, 0)
		check("bob to alice after start", ba, 1)
		// A clock rollback must exclude events later than the triggering
		// instant, while still including events exactly at that instant.
		n, err = tx.CountProposalsSince(net.ID, am.ID, start.Add(-time.Millisecond), start)
		if err != nil {
			return err
		}
		check("proposals through the first instant", n, 2)
		ab, ba, err = tx.CountCompletedTradesBetween(net.ID, am.AccountID, bm.AccountID, start.Add(-time.Millisecond), start)
		if err != nil {
			return err
		}
		check("alice to bob through the first instant", ab, 2)
		check("bob to alice through the first instant", ba, 0)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// SEC-026: migration 0027 is additive; a database at v18 upgrades with its
// existing rows unchanged and starts with no signals.
func TestSEC026SignalMigrationIsAdditive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	ctx := context.Background()
	legacy := testutil.Must(store.OpenAtVersion(ctx, path, 18))
	seedV1Ledger(t, legacy.DB())
	before := rowCounts(t, legacy.DB(), "transactions", "entries", "audit_events", "members", "network_policies")
	testutil.Must(0, legacy.Close())
	st := testutil.Must(store.Open(ctx, path))
	defer func() { _ = st.Close() }()
	if after := rowCounts(t, st.DB(), "transactions", "entries", "audit_events", "members", "network_policies"); !equalCounts(before, after) {
		t.Fatalf("row counts changed by the migration: %v -> %v", before, after)
	}
	var n int
	testutil.Must(0, st.DB().QueryRow(`SELECT COUNT(*) FROM activity_signals`).Scan(&n))
	if n != 0 {
		t.Fatalf("migration created %d signals", n)
	}
	// The legacy policy has no signal fields. Upgrading must not silently
	// activate surveillance under provisional thresholds, or rewrite that
	// historical policy to add the new defaults.
	if err := st.View(ctx, func(tx store.Tx) error {
		net, err := tx.GetNetwork("n1")
		if err != nil {
			return err
		}
		if net.Policy.ActivitySignalsEnabled {
			t.Fatal("upgrading a legacy policy enabled activity signals")
		}
		if net.Policy.VelocitySignalProposals != domain.DefaultVelocitySignalProposals ||
			net.Policy.ReciprocalSignalTrades != domain.DefaultReciprocalSignalTrades {
			t.Fatalf("legacy policy lacks usable opt-in thresholds: %+v", net.Policy)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var policyJSON string
	testutil.Must(0, st.DB().QueryRow(`SELECT policy_json FROM network_policies WHERE network_id = 'n1' AND version = 1`).Scan(&policyJSON))
	if policyJSON != `{"dispute_window_days":30}` {
		t.Fatalf("migration rewrote historical policy: %s", policyJSON)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalCounts(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// SEC-026 retention: a resolved signal past retention is kept while its
// counting window is still open, because deleting it would free the window's
// one-signal slot and the same window could raise it again. Once the window
// has ended it is deleted, and re-inserting that period is a new signal only
// then.
func TestSEC026PurgeKeepsSignalsOfOpenWindows(t *testing.T) {
	e, net, a, b := signalFixture(t)
	lo, hi := a.ID, b.ID
	if hi < lo {
		lo, hi = hi, lo
	}
	p := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	long := signalRow(net.ID, "long", domain.SignalReciprocal, lo, hi, p)
	long.Window = 365 * 24 * time.Hour
	insertSignal(t, e, long)
	testutil.Must(0, e.Store.Update(e.Ctx, func(tx store.Tx) error {
		_, err := tx.ResolveActivitySignal(net.ID, "long", a.ID, domain.SignalNoAction, "ok", p.Add(24*time.Hour))
		return err
	}))
	purge := func(now time.Time) int64 {
		var del map[string]int64
		testutil.Must(0, e.Store.Update(e.Ctx, func(tx store.Tx) (err error) {
			del, err = tx.DeleteResolvedSignalsBefore(now.Add(-90*24*time.Hour), now, 100)
			return err
		}))
		return del[net.ID]
	}
	// 200 days on: resolved long ago, window open until day 365.
	if n := purge(p.Add(200 * 24 * time.Hour)); n != 0 {
		t.Fatalf("purged %d signals of an open window", n)
	}
	again := signalRow(net.ID, "again", domain.SignalReciprocal, lo, hi, p)
	again.Window = long.Window
	if insertSignal(t, e, again) {
		t.Fatal("the kept signal must still hold its window's slot")
	}
	// The window ends on day 365; one millisecond before, still kept.
	if n := purge(p.Add(long.Window - time.Millisecond)); n != 0 {
		t.Fatalf("purged %d signals before the window ended", n)
	}
	if n := purge(p.Add(long.Window)); n != 1 {
		t.Fatalf("purged %d signals after the window ended, want 1", n)
	}
}
