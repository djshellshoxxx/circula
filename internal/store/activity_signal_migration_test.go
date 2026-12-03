package store_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-026: migration 0027 adds activity_signals empty and changes no existing
// row. A signal is one row per network, kind, member (pair) and window; only
// its observed count may rise; it cannot be deleted; and it can name only
// members of its own network. The detector reads are network-scoped.
func TestActivitySignalMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "signals.db")
	legacy := tu.Must(store.OpenAtVersion(ctx, path, 26))
	seedV1Ledger(t, legacy.DB()) // n1: m1 pays m2 in trade t1 (proposed at 1 ms, completed at 2 ms)
	for _, q := range []string{
		`INSERT INTO persons(id,login,password_hash,created_at) VALUES ('p3','p3','h',1)`,
		`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n2','Other','other','active',0,1)`,
		`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,joined_at) VALUES ('m3','n2','p3','C','active','invite',1)`,
	} {
		if _, err := legacy.DB().Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	before := tu.Snapshot(t, legacy.DB())
	tu.Must(0, legacy.Close())

	db := tu.Must(store.Open(ctx, path))
	t.Cleanup(func() { _ = db.Close() })
	raw := db.DB()
	var version, rows, indexes int
	tu.Must(0, raw.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version))
	tu.Must(0, raw.QueryRow(`SELECT COUNT(*) FROM activity_signals`).Scan(&rows))
	tu.Must(0, raw.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name IN
		('activity_signals_velocity_window','activity_signals_reciprocal_window','activity_signals_list','tx_trade_proposed_at','tx_trade_completed_at')`).Scan(&indexes))
	if version != 27 || rows != 0 || indexes != 5 {
		t.Fatalf("version %d, rows %d, indexes %d", version, rows, indexes)
	}
	after := tu.Snapshot(t, raw)
	delete(before.Tables, "schema_migrations")
	delete(after.Tables, "schema_migrations")
	delete(after.Tables, "activity_signals") // new and empty, checked above
	if ch := before.Changed(after); len(ch) != 0 {
		t.Fatalf("migration changed existing data: %v", ch)
	}

	at := func(ms int64) time.Time { return time.UnixMilli(ms).UTC() }
	win := store.SignalWindow{Window: time.Hour, From: at(0), Until: at(10), Threshold: 0}
	sig := store.ActivitySignal{ID: "s1", NetworkID: "n1", Kind: store.SignalVelocity, MemberID: "m1",
		WindowStart: at(0), WindowEnd: at(3_600_000), Threshold: 1, Observed: 2, CreatedAt: at(5), UpdatedAt: at(5)}
	if err := db.Update(ctx, func(tx store.Tx) error {
		bursts, err := tx.ProposalBursts("n1", win)
		if err != nil {
			return err
		}
		if len(bursts) != 1 || bursts[0].MemberID != "m1" || bursts[0].Count != 1 || !bursts[0].WindowStart.Equal(at(0)) {
			t.Errorf("bursts = %+v", bursts)
		}
		if other, err := tx.ProposalBursts("n2", win); err != nil || len(other) != 0 {
			t.Errorf("other network bursts = %+v, %v", other, err)
		}
		// One direction only: no reciprocal pattern, whatever the threshold.
		if pairs, err := tx.ReciprocalTrades("n1", win); err != nil || len(pairs) != 0 {
			t.Errorf("one-way pairs = %+v, %v", pairs, err)
		}
		created, err := tx.RecordActivitySignal(sig)
		if err != nil || !created {
			t.Fatalf("first record: %v %v", created, err)
		}
		again := sig
		again.ID, again.Observed, again.UpdatedAt = "s2", 5, at(9)
		if created, err := tx.RecordActivitySignal(again); err != nil || created {
			t.Fatalf("same window recorded twice: %v %v", created, err)
		}
		lower := again
		lower.ID, lower.Observed, lower.UpdatedAt = "s3", 3, at(20)
		if created, err := tx.RecordActivitySignal(lower); err != nil || created {
			t.Fatalf("lower count: %v %v", created, err)
		}
		list, err := tx.ListActivitySignals("n1", store.SignalFilter{Limit: 10})
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != "s1" || list[0].Observed != 5 || !list[0].UpdatedAt.Equal(at(9)) || !list[0].CreatedAt.Equal(at(5)) {
			t.Errorf("list = %+v", list)
		}
		if mine, err := tx.ListActivitySignals("n1", store.SignalFilter{ExcludeMemberID: "m1", Limit: 10}); err != nil || len(mine) != 0 {
			t.Errorf("subject exclusion = %+v, %v", mine, err)
		}
		if other, err := tx.ListActivitySignals("n2", store.SignalFilter{Limit: 10}); err != nil || len(other) != 0 {
			t.Errorf("other network lists %+v, %v", other, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	refused := map[string]string{
		"delete":             `DELETE FROM activity_signals WHERE id = 's1'`,
		"lower observed":     `UPDATE activity_signals SET observed = 4 WHERE id = 's1'`,
		"change threshold":   `UPDATE activity_signals SET threshold = 2 WHERE id = 's1'`,
		"change member":      `UPDATE activity_signals SET member_id = 'm2' WHERE id = 's1'`,
		"move window":        `UPDATE activity_signals SET window_start = 1 WHERE id = 's1'`,
		"earlier update":     `UPDATE activity_signals SET updated_at = 1 WHERE id = 's1'`,
		"duplicate velocity": `INSERT INTO activity_signals VALUES ('x1','n1','velocity','m1',NULL,0,3600000,1,2,5,5)`,
		"velocity pair":      `INSERT INTO activity_signals VALUES ('x2','n1','velocity','m2','m1',0,60,1,2,5,5)`,
		"reciprocal alone":   `INSERT INTO activity_signals VALUES ('x3','n1','reciprocal','m1',NULL,0,60,1,2,5,5)`,
		"unordered pair":     `INSERT INTO activity_signals VALUES ('x4','n1','reciprocal','m2','m1',0,60,1,2,5,5)`,
		"not above":          `INSERT INTO activity_signals VALUES ('x5','n1','velocity','m2',NULL,0,60,2,2,5,5)`,
		"empty window":       `INSERT INTO activity_signals VALUES ('x6','n1','velocity','m2',NULL,60,60,1,2,5,5)`,
		"zero threshold":     `INSERT INTO activity_signals VALUES ('x7','n1','velocity','m2',NULL,0,60,0,2,5,5)`,
		"unknown kind":       `INSERT INTO activity_signals VALUES ('x8','n1','other','m2',NULL,0,60,1,2,5,5)`,
		"other network":      `INSERT INTO activity_signals VALUES ('x9','n2','velocity','m1',NULL,0,60,1,2,5,5)`,
		"other network pair": `INSERT INTO activity_signals VALUES ('xa','n1','reciprocal','m1','m3',0,60,1,2,5,5)`,
	}
	for name, q := range refused {
		if _, err := raw.Exec(q); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for _, q := range []string{
		`UPDATE activity_signals SET observed = 7, updated_at = 30 WHERE id = 's1'`,
		`INSERT INTO activity_signals VALUES ('ok','n1','reciprocal','m1','m2',0,60,1,2,5,5)`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	var n int
	tu.Must(0, raw.QueryRow(`SELECT COUNT(*) FROM activity_signals`).Scan(&n))
	if n != 2 {
		t.Fatalf("rows = %d", n)
	}
	var plan strings.Builder
	r := tu.Must(raw.Query(`EXPLAIN QUERY PLAN SELECT COUNT(*) FROM transactions WHERE network_id = 'n1' AND kind = 'trade' AND proposed_at >= 0 AND proposed_at <= 10`))
	for r.Next() {
		var id, parent, unused int
		var detail string
		tu.Must(0, r.Scan(&id, &parent, &unused, &detail))
		plan.WriteString(detail + ";")
	}
	tu.Must(0, r.Close())
	if !strings.Contains(plan.String(), "tx_trade_proposed_at") {
		t.Errorf("proposal window read does not use its index: %s", plan.String())
	}
}
