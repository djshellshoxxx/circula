package store_test

import (
	"context"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/store"
)

// INSERT OR REPLACE resolves a key conflict by deleting the old row, and
// SQLite skips DELETE triggers for that implicit delete unless
// recursive_triggers is on. Every connection the store opens must therefore
// turn it on, or the append-only triggers (DAT-010, DAT-011) can be bypassed
// by overwriting audit rows, rewinding an audit head or rewriting a
// consistency run in place.
func TestReplaceCannotOverwriteAppendOnlyRows(t *testing.T) {
	s := openStore(t)
	seed(t, s)
	db := s.DB()
	for _, q := range []string{
		`INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,action,target_type,target_id,hash)
			VALUES ('e1','n1',1,1,'member','x','t','t1','h1')`,
		`INSERT INTO audit_heads(network_id,seq,hash) VALUES ('n1',1,'h1')`,
		`INSERT INTO consistency_runs(id,network_id,started_at,finished_at,ok,findings) VALUES ('r1','n1',1,2,0,'bad')`,
		`INSERT INTO network_terms(network_id,version,body,published_by,published_at) VALUES ('n1',1,'a','b',1)`,
		`INSERT INTO terms_acceptances(network_id,member_id,version,accepted_at) VALUES ('n1','mp1',1,1)`,
		`INSERT INTO member_erasures(member_id,network_id,person_id,erased_at,person_erased) VALUES ('mp1','n1','p1',1,0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}
	for _, tc := range []struct{ name, replace, check string }{
		{"audit_events", `INSERT OR REPLACE INTO audit_events(id,network_id,seq,occurred_at,actor_type,action,target_type,target_id,hash)
			VALUES ('e1','n1',1,1,'member','x','t','t1','FORGED')`,
			`SELECT hash FROM audit_events WHERE id='e1'`},
		{"audit_events by seq", `INSERT OR REPLACE INTO audit_events(id,network_id,seq,occurred_at,actor_type,action,target_type,target_id,hash)
			VALUES ('e2','n1',1,1,'member','x','t','t1','FORGED')`,
			`SELECT hash FROM audit_events WHERE network_id='n1' AND seq=1`},
		{"audit_heads", `INSERT OR REPLACE INTO audit_heads(network_id,seq,hash) VALUES ('n1',0,'rewound')`,
			`SELECT hash FROM audit_heads WHERE network_id='n1'`},
		{"consistency_runs", `INSERT OR REPLACE INTO consistency_runs(id,network_id,started_at,finished_at,ok,findings)
			VALUES ('r1','n1',1,2,1,'')`,
			`SELECT findings FROM consistency_runs WHERE id='r1'`},
		{"network_terms", `INSERT OR REPLACE INTO network_terms(network_id,version,body,published_by,published_at)
			VALUES ('n1',1,'rewritten','b',1)`,
			`SELECT body FROM network_terms WHERE network_id='n1' AND version=1`},
		{"terms_acceptances", `INSERT OR REPLACE INTO terms_acceptances(network_id,member_id,version,accepted_at)
			VALUES ('n1','mp1',1,999)`,
			`SELECT CAST(accepted_at AS TEXT) FROM terms_acceptances WHERE member_id='mp1'`},
		{"member_erasures", `INSERT OR REPLACE INTO member_erasures(member_id,network_id,person_id,erased_at,person_erased)
			VALUES ('mp1','n1','p1',999,1)`,
			`SELECT CAST(erased_at AS TEXT) FROM member_erasures WHERE member_id='mp1'`},
	} {
		var before string
		if err := db.QueryRow(tc.check).Scan(&before); err != nil {
			t.Fatalf("%s: read before: %v", tc.name, err)
		}
		if _, err := db.Exec(tc.replace); err == nil {
			t.Errorf("%s: INSERT OR REPLACE overwrote an append-only row", tc.name)
		}
		var after string
		if err := db.QueryRow(tc.check).Scan(&after); err != nil || after != before {
			t.Errorf("%s: row changed from %q to %q (err %v)", tc.name, before, after, err)
		}
	}
}

// Every pooled connection, not just the first, must carry the setting.
func TestRecursiveTriggersOnEveryConnection(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	var conns []interface{ Close() error }
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for i := 0; i < 4; i++ {
		c, err := s.DB().Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
		var on int
		if err := c.QueryRowContext(ctx, `PRAGMA recursive_triggers`).Scan(&on); err != nil || on != 1 {
			t.Fatalf("connection %d: recursive_triggers = %d (err %v), want 1", i, on, err)
		}
	}
}

// The audit head still advances through its legitimate upsert, which is an
// UPDATE (not a REPLACE) and so is unaffected by recursive_triggers.
func TestAuditHeadStillAdvancesWithRecursiveTriggers(t *testing.T) {
	s := openStore(t)
	netID, _, _, _ := seed(t, s)
	ctx := context.Background()
	err := s.Update(ctx, func(tx store.Tx) error {
		for seq := int64(1); seq <= 3; seq++ {
			e := &domain.AuditEvent{ID: "ev" + string(rune('0'+seq)), NetworkID: netID, Seq: seq, ActorType: domain.ActorType("member"),
				Action: "x", TargetType: "network", TargetID: netID, Hash: "h" + string(rune('0'+seq))}
			if err := tx.InsertAudit(e); err != nil {
				return err
			}
		}
		seq, hash, found, err := tx.AuditHead(netID)
		if err != nil || !found || seq != 3 || hash != "h3" {
			t.Errorf("head = %d %q found=%v err=%v, want 3 h3", seq, hash, found, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
