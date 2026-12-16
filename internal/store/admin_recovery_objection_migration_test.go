package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-021 / migration 0029 (objection period): the rebuild of
// admin_recovery_requests keeps every row of a version-28 database unchanged,
// the upgraded table accepts the objection step and still refuses a direct
// approved-to-applied step, and its append-only triggers and indexes are back.
func TestGOV021ObjectionMigrationPreservesRequests(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "recovery-objection.db")
	legacy := tu.Must(store.OpenAtVersion(ctx, path, 28))
	t.Cleanup(func() { _ = legacy.Close() })
	addTermTableForFixture(t, legacy)
	ids := &tu.IDs{}
	cfg := service.Config{IDs: ids, Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}}
	e := &tu.Env{T: t, Ctx: ctx, Store: legacy, Svc: tu.Must(service.New(legacy, cfg))}
	admin := e.Person("administrator")
	net, _ := e.Network(admin, "recovery", nil)
	_, ana := e.Member(admin, net, "ana")
	_, ben := e.Member(admin, net, "ben")
	_, cara := e.Member(admin, net, "cara")
	_, dora := e.Member(admin, net, "dora")
	db := legacy.DB()
	// Requests start as requested and walk the transitions 0028 allows, in order;
	// one open request per member at a time.
	seeds := []string{
		// role of the applied request's requester
		fmt.Sprintf(`INSERT INTO role_assignments(id,network_id,member_id,role,granted_at) VALUES ('ra-ana','%s','%s','admin',1)`, net.ID, ana.ID),
		// requested, waiting for a first approval
		fmt.Sprintf(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,requested_at,expires_at)
			VALUES ('rq','%s','%s',1000,3601000)`, net.ID, ben.ID),
		// approved by one operator
		fmt.Sprintf(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,requested_at,expires_at)
			VALUES ('ra','%s','%s',1000,3601000)`, net.ID, cara.ID),
		`UPDATE admin_recovery_requests SET status='approved', first_operator='Olga', first_reason='ticket 1', first_approved_at=2000 WHERE id='ra'`,
		// refused by an operator
		fmt.Sprintf(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,requested_at,expires_at)
			VALUES ('rf','%s','%s',1000,3601000)`, net.ID, dora.ID),
		`UPDATE admin_recovery_requests SET status='refused', closed_by='Olga', closed_reason='ticket 2', closed_at=3000 WHERE id='rf'`,
		// expired without a decision
		fmt.Sprintf(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,requested_at,expires_at)
			VALUES ('rx','%s','%s',1000,3601000)`, net.ID, dora.ID),
		`UPDATE admin_recovery_requests SET status='expired', closed_reason='expired', closed_at=3601000 WHERE id='rx'`,
		// applied under 0028: two approvals and the appointment, no objection window
		fmt.Sprintf(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,requested_at,expires_at)
			VALUES ('rp','%s','%s',1000,3601000)`, net.ID, ana.ID),
		`UPDATE admin_recovery_requests SET status='approved', first_operator='Olga', first_reason='ticket 3', first_approved_at=2000 WHERE id='rp'`,
		`UPDATE admin_recovery_requests SET status='applied', closed_by='Piet', closed_reason='ticket 3', closed_at=3000, role_assignment_id='ra-ana' WHERE id='rp'`,
		// superseded by another applied request
		fmt.Sprintf(`INSERT INTO admin_recovery_requests(id,network_id,requester_member_id,requested_at,expires_at)
			VALUES ('rs','%s','%s',1000,3601000)`, net.ID, ana.ID),
		`UPDATE admin_recovery_requests SET status='superseded', closed_reason='another recovery request was applied', closed_at=3000 WHERE id='rs'`,
	}
	for _, q := range seeds {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed: %v\n%s", err, q)
		}
	}
	const dump = `SELECT id,network_id,requester_member_id,status,requested_at,expires_at,first_operator,first_reason,
		COALESCE(first_approved_at,-1),closed_by,closed_reason,COALESCE(closed_at,-1),COALESCE(role_assignment_id,'')
		FROM admin_recovery_requests ORDER BY id`
	before := dumpRows(t, db, dump)
	if len(before) != 6 {
		t.Fatalf("seeded %d requests, want 6", len(before))
	}
	dropTermTableBeforeUpgrade(t, legacy)
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded := tu.Must(store.Open(ctx, path))
	t.Cleanup(func() { _ = upgraded.Close() })
	udb := upgraded.DB()
	if after := dumpRows(t, udb, dump); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("upgrade changed the requests:\nbefore %v\nafter  %v", before, after)
	}
	var withObjection int
	if err := udb.QueryRow(`SELECT COUNT(*) FROM admin_recovery_requests WHERE second_approved_at IS NOT NULL OR objection_ends_at IS NOT NULL`).Scan(&withObjection); err != nil || withObjection != 0 {
		t.Fatalf("legacy requests gained objection fields: %d, %v", withObjection, err)
	}
	var triggers, indexes int
	if err := udb.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND tbl_name = 'admin_recovery_requests'`).Scan(&triggers); err != nil || triggers != 5 {
		t.Fatalf("triggers after upgrade = %d, %v; want 5", triggers, err)
	}
	if err := udb.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'admin_recovery_requests'
		AND name IN ('admin_recovery_open_member','admin_recovery_role','admin_recovery_objection_end','admin_recovery_network','admin_recovery_expiry')`).Scan(&indexes); err != nil || indexes != 5 {
		t.Fatalf("indexes after upgrade = %d, %v; want 5", indexes, err)
	}

	mustFail := func(what, q string) {
		t.Helper()
		if _, err := udb.Exec(q); err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
	mustFail("delete a request", `DELETE FROM admin_recovery_requests WHERE id = 'rq'`)
	mustFail("approved straight to applied", `UPDATE admin_recovery_requests SET status = 'applied', closed_by = 'Ravi',
		closed_reason = 'skip', closed_at = 4000, role_assignment_id = NULL WHERE id = 'ra'`)
	mustFail("second approval by the first operator", `UPDATE admin_recovery_requests SET status = 'objection_period',
		second_operator = 'olga', second_reason = 'x', second_approved_at = 4000, objection_ends_at = 4000 + 172800000 WHERE id = 'ra'`)
	mustFail("objection window of the wrong length", `UPDATE admin_recovery_requests SET status = 'objection_period',
		second_operator = 'Piet', second_reason = 'x', second_approved_at = 4000, objection_ends_at = 4000 + 3600000 WHERE id = 'ra'`)
	if _, err := udb.Exec(`UPDATE admin_recovery_requests SET status = 'objection_period', second_operator = 'Piet',
		second_reason = 'ticket 4', second_approved_at = 4000, objection_ends_at = 4000 + 172800000 WHERE id = 'ra'`); err != nil {
		t.Fatalf("second approval after the upgrade: %v", err)
	}
	mustFail("objection period with a changed first approval", `UPDATE admin_recovery_requests SET first_operator = 'Piet' WHERE id = 'ra'`)
	if _, err := udb.Exec(`UPDATE admin_recovery_requests SET status = 'objected', closed_reason = 'objected during the objection period',
		closed_at = 5000 WHERE id = 'ra'`); err != nil {
		t.Fatalf("objection after the upgrade: %v", err)
	}
}

// dumpRows returns every row of the query, formatted, for an exact comparison.
func dumpRows(t *testing.T, db *sql.DB, q string) []string {
	t.Helper()
	rs, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rs.Close() }()
	cols, err := rs.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%v", vals))
	}
	if err := rs.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
