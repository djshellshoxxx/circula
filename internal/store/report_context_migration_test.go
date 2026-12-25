package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-025 / DAT-042: the compatible rebuild preserves the original report
// fields, indexes and membership FK, adds no inferred relation, and rolls back
// late DDL failure before retry/reopen. Non-null context is network-bound and
// immutable; old context-free named-column inserts remain valid.
func TestReportDisputeContextMigrationPreservesAndRetries(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "report-context-upgrade.db")
	legacy := tu.Must(store.OpenAtVersion(ctx, path, 24))
	t.Cleanup(func() { _ = legacy.Close() })
	addTermTableForFixture(t, legacy)
	ids := &tu.IDs{}
	cfg := service.Config{IDs: ids, Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8}}
	e := &tu.Env{T: t, Ctx: ctx, Store: legacy, Svc: tu.Must(service.New(legacy, cfg))}
	admin := e.Person("context-admin")
	net, adminM := e.Network(admin, "report-context", nil)
	alice, aliceM := e.Member(admin, net, "context-alice")
	bob, bobM := e.Member(admin, net, "context-bob")
	listing := tu.Must(e.Svc.CreateListing(ctx, bob, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Retained report listing", IdempotencyKey: e.Key(),
	}))
	trade := e.Trade(net.ID, alice, bob, aliceM, bobM, 100)
	first := tu.Must(e.Svc.OpenDispute(ctx, alice, net.ID, service.OpenDisputeInput{
		TxID: trade.ID, Category: "other", Statement: "Retained first case", IdempotencyKey: e.Key(),
	}))
	tu.Must(e.Svc.WithdrawDispute(ctx, alice, net.ID, first.ID))
	second := tu.Must(e.Svc.OpenDispute(ctx, bob, net.ID, service.OpenDisputeInput{
		TxID: trade.ID, Category: "other", Statement: "Retained second case", IdempotencyKey: e.Key(),
	}))
	farNet, _ := e.Network(admin, "far-report-context", nil)
	farA, farAM := e.Member(admin, farNet, "far-context-a")
	farB, farBM := e.Member(admin, farNet, "far-context-b")
	farTrade := e.Trade(farNet.ID, farA, farB, farAM, farBM, 100)
	farCase := tu.Must(e.Svc.OpenDispute(ctx, farA, farNet.ID, service.OpenDisputeInput{
		TxID: farTrade.ID, Category: "other", Statement: "Other network case", IdempotencyKey: e.Key(),
	}))
	created := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	memberReport := &store.Report{ID: ids.New(), NetworkID: net.ID, ReporterID: aliceM.ID,
		TargetType: service.ReportMember, TargetID: bobM.ID, Category: "other", Note: "Original member note",
		Status: "open", CreatedAt: created}
	listingReport := &store.Report{ID: ids.New(), NetworkID: net.ID, ReporterID: aliceM.ID,
		TargetType: service.ReportListing, TargetID: listing.ID, Category: "scam", Note: "Original listing note",
		Status: "handled", CreatedAt: created, HandledBy: adminM.ID, HandledAt: &created, HandlingNote: "Original handling note"}
	transactionReport := &store.Report{ID: ids.New(), NetworkID: net.ID, ReporterID: bobM.ID,
		TargetType: service.ReportTransaction, TargetID: trade.ID, Category: "other", Note: "Original transaction note",
		Status: "open", CreatedAt: created}
	oldReports := []*store.Report{memberReport, listingReport, transactionReport}
	for _, report := range oldReports {
		tu.Must(0, insertHistoricalReport(legacy.DB(), *report))
	}
	// AUD4-F02 backfill: resets made before migration 33 are visible only in the
	// platform audit events. Seed an administrator reset, an operator reset, a
	// network-scope member reset (not a platform reset, must be ignored) and an
	// unrelated recovery event.
	resetAt := created.Add(time.Hour)
	operatorAt := created.Add(2 * time.Hour)
	seedLegacyAudit(t, legacy.DB(),
		domain.AuditEvent{ID: ids.New(), OccurredAt: resetAt, ActorType: domain.ActorPerson, ActorID: admin.PersonID,
			Action: domain.ActPersonPasswordReset, TargetType: "person", TargetID: alice.PersonID, Reason: "seeded"},
		domain.AuditEvent{ID: ids.New(), OccurredAt: operatorAt, ActorType: domain.ActorOperator,
			Action: domain.ActPersonPasswordReset, TargetType: "person", TargetID: bob.PersonID, Reason: "seeded"},
		domain.AuditEvent{ID: ids.New(), NetworkID: net.ID, OccurredAt: resetAt, ActorType: domain.ActorAdmin, ActorID: adminM.ID,
			Action: domain.ActMemberPasswordReset, TargetType: "member", TargetID: aliceM.ID, Reason: "seeded"},
		domain.AuditEvent{ID: ids.New(), OccurredAt: operatorAt, ActorType: domain.ActorPerson, ActorID: alice.PersonID,
			Action: domain.ActPersonRecovered, TargetType: "person", TargetID: alice.PersonID})
	wantResets := []string{
		fmt.Sprintf(`["%s","%s","admin",%d]`, alice.PersonID, admin.PersonID, resetAt.UnixMilli()),
		fmt.Sprintf(`["%s",null,"operator",%d]`, bob.PersonID, operatorAt.UnixMilli()),
	}
	before := tu.Snapshot(t, legacy.DB())
	// v26 adds event_date. Compare all ten old fields (in original row order)
	// separately across the combined upgrade, then check that new context is NULL.
	noticesBefore := historicalNotifications(t, legacy.DB())
	shape := reportSchemaShape(t, legacy.DB())
	var originalSQL string
	tu.Must(0, legacy.DB().QueryRow("SELECT sql FROM sqlite_master WHERE name='reports'").Scan(&originalSQL))
	// This fails after the copied table replaces the original and all three
	// original indexes have been recreated.
	_, err := legacy.DB().Exec("CREATE INDEX reports_dispute ON networks(name)")
	tu.Must(0, err)
	dropTermTableBeforeUpgrade(t, legacy)
	dropTermTableBeforeUpgrade(t, legacy)
	tu.Must(0, legacy.Close())
	failed, err := store.Open(ctx, path)
	if err == nil {
		_ = failed.Close()
		t.Fatal("late context index collision did not refuse migration 25")
	}
	if !strings.Contains(err.Error(), "0025_report_dispute_context") {
		t.Fatalf("failure was outside the intended migration: %v", err)
	}
	legacy = tu.Must(store.OpenAtVersion(ctx, path, 24))
	addTermTableForFixture(t, legacy)
	if changed := before.Changed(tu.Snapshot(t, legacy.DB())); len(changed) != 0 {
		t.Fatalf("failed context migration changed durable data: %v", changed)
	}
	var version, temporary, contextColumns int
	var rolledBackSQL string
	tu.Must(0, legacy.DB().QueryRow("SELECT MAX(version) FROM schema_migrations").Scan(&version))
	tu.Must(0, legacy.DB().QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='reports_next'").Scan(&temporary))
	tu.Must(0, legacy.DB().QueryRow("SELECT COUNT(*) FROM pragma_table_info('reports') WHERE name='dispute_id'").Scan(&contextColumns))
	tu.Must(0, legacy.DB().QueryRow("SELECT sql FROM sqlite_master WHERE name='reports'").Scan(&rolledBackSQL))
	if version != 24 || temporary != 0 || contextColumns != 0 || rolledBackSQL != originalSQL || !reflect.DeepEqual(reportSchemaShape(t, legacy.DB()), shape) {
		t.Fatal("failed context migration left a partial schema")
	}
	_, err = legacy.DB().Exec("DROP INDEX reports_dispute")
	tu.Must(0, err)
	dropTermTableBeforeUpgrade(t, legacy)
	tu.Must(0, legacy.Close())
	delete(before.Tables, "schema_migrations")
	delete(before.Tables, "notifications") // every old value is compared below
	delete(before.Tables, "reports")       // all original fields and row count are compared separately
	for pass := 0; pass < 2; pass++ {
		upgraded := tu.Must(store.Open(ctx, path))
		t.Cleanup(func() { _ = upgraded.Close() })
		after := tu.Snapshot(t, upgraded.DB())
		delete(after.Tables, "schema_migrations")
		delete(after.Tables, "reports")
		delete(after.Tables, "notifications")
		// Migration 27 (SEC-026) adds activity_signals; the upgrade must leave it empty.
		var signals int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM activity_signals").Scan(&signals))
		if signals != 0 {
			t.Fatalf("upgrade invented %d activity signals", signals)
		}
		delete(after.Tables, "activity_signals")
		// Migration 28 (GOV-021) adds admin_recovery_requests; the upgrade must leave it empty.
		var recoveries int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM admin_recovery_requests").Scan(&recoveries))
		if recoveries != 0 {
			t.Fatalf("upgrade invented %d administrator recovery requests", recoveries)
		}
		delete(after.Tables, "admin_recovery_requests")
		// Migration 31 (AUD4-F02) adds person_credential_recovery; the upgrade must leave it empty.
		var recovered int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM person_credential_recovery").Scan(&recovered))
		if recovered != 0 {
			t.Fatalf("upgrade invented %d credential cooldown rows", recovered)
		}
		delete(after.Tables, "person_credential_recovery")
		// Migration 33 (AUD4-F02) adds credential_reset_log and backfills the
		// platform reset audit events seeded above: admin resets with their
		// performer, operator resets with none, nothing else.
		if got := resetLogRows(t, upgraded.DB()); !reflect.DeepEqual(got, wantResets) {
			t.Fatalf("credential_reset_log = %v, want %v", got, wantResets)
		}
		delete(after.Tables, "credential_reset_log")
		// Migration 32 (SEC-018) adds the deferred-erasure tables; the upgrade must leave them empty.
		var deferrals int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM erasure_deferrals").Scan(&deferrals))
		if deferrals != 0 {
			t.Fatalf("upgrade invented %d erasure deferrals", deferrals)
		}
		delete(after.Tables, "erasure_deferrals")
		delete(after.Tables, "erasure_deferral_outcomes")
		// Migration 34 (SEC-018 self supersession) adds the supersession table; it must be empty too.
		var supersessions int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM erasure_deferral_supersessions").Scan(&supersessions))
		if supersessions != 0 {
			t.Fatalf("upgrade invented %d erasure deferral supersessions", supersessions)
		}
		delete(after.Tables, "erasure_deferral_supersessions")
		// Migration 36 (community governance) adds seven tables; the upgrade must leave them empty.
		for _, tbl := range []string{
			"policy_objections",
			"governance_proposals",
			"governance_proposal_reviews",
			"governance_proposal_objections",
			"reviewer_recusals",
			"reviewer_nominations",
			"reviewer_nomination_objections",
		} {
			var rows int
			tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM "+tbl).Scan(&rows))
			if rows != 0 {
				t.Fatalf("upgrade invented %d rows in %s", rows, tbl)
			}
			delete(after.Tables, tbl)
		}
		// Migration 37 (SEC-013, DECISIONS §6) adds emergency accountability tables; the upgrade must leave them empty.
		for _, tbl := range []string{"break_glass_notifications", "break_glass_reports", "break_glass_reviews"} {
			var n int
			tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM "+tbl).Scan(&n))
			if n != 0 {
				t.Fatalf("upgrade invented %d rows in %s", n, tbl)
			}
			delete(after.Tables, tbl)
		}
		if !reflect.DeepEqual(noticesBefore, historicalNotifications(t, upgraded.DB())) {
			t.Fatal("context migration/reopen changed historical notification values")
		}
		var dated int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM notifications WHERE event_date IS NOT NULL").Scan(&dated))
		if dated != 0 {
			t.Fatal("migration inferred dates on legacy notifications")
		}
		if changed := before.Changed(after); len(changed) != 0 {
			t.Fatalf("context migration/reopen changed unrelated data: %v", changed)
		}
		current := reportSchemaShape(t, upgraded.DB())
		if current["columns"] != shape["columns"]+"|dispute_id:TEXT:0:NULL:0" {
			t.Fatal("the original twelve columns changed during the rebuild")
		}
		for key, value := range shape {
			if key != "columns" && key != "foreign_keys" && current[key] != value {
				t.Fatalf("original report index %s changed", key)
			}
		}
		for _, oldFK := range strings.Split(shape["foreign_keys"], "|") {
			if !strings.Contains("|"+current["foreign_keys"]+"|", "|"+oldFK+"|") {
				t.Fatal("the original reporter membership FK changed")
			}
		}
		var linked, reportCount int
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM reports WHERE dispute_id IS NOT NULL").Scan(&linked))
		tu.Must(0, upgraded.DB().QueryRow("SELECT COUNT(*) FROM reports").Scan(&reportCount))
		if linked != 0 || reportCount != len(oldReports) {
			t.Fatal("migration inferred case relations, duplicated or lost reports")
		}
		for _, want := range oldReports {
			if got := readHistoricalReport(t, upgraded.DB(), net.ID, want.ID); !reflect.DeepEqual(got, want) {
				t.Fatalf("original report values changed: got %+v want %+v", got, want)
			}
		}
		if pass == 1 {
			e.Store, e.Svc = upgraded, tu.Must(service.New(upgraded, cfg))
			tu.Must(e.Svc.HandleReport(ctx, admin, net.ID, service.HandleReportInput{ReportID: memberReport.ID, IdempotencyKey: e.Key()}))
			filed := tu.Must(e.Svc.CreateReport(ctx, alice, net.ID, service.ReportInput{
				TargetType: service.ReportMember, TargetID: bobM.ID, DisputeID: first.ID,
				Category: "other", Note: "New explicit context", IdempotencyKey: e.Key(),
			}))
			if filed.DisputeID != first.ID {
				t.Fatal("current writer/reader did not persist case context")
			}
			for _, caseID := range []string{ids.New(), farCase.ID} {
				candidate := *filed
				candidate.ID, candidate.DisputeID, candidate.Status = ids.New(), caseID, "handled"
				if err := upgraded.Update(ctx, func(tx store.Tx) error { return tx.InsertReport(candidate) }); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
					t.Fatalf("missing or cross-network context was not refused by the FK: %v", err)
				}
			}
			for _, change := range []struct {
				id string
				to any
			}{{filed.ID, second.ID}, {filed.ID, nil}, {listingReport.ID, first.ID}} {
				if _, err := upgraded.DB().Exec("UPDATE reports SET dispute_id=? WHERE id=?", change.to, change.id); err == nil || !strings.Contains(err.Error(), "report dispute context is immutable") {
					t.Fatalf("context was redirected, removed or attached after creation: %v", err)
				}
			}
			contextFree := *listingReport
			contextFree.ID = ids.New()
			tu.Must(0, insertHistoricalReport(upgraded.DB(), contextFree))
			var contextIsNull bool
			tu.Must(0, upgraded.DB().QueryRow("SELECT dispute_id IS NULL FROM reports WHERE id=?", contextFree.ID).Scan(&contextIsNull))
			if !contextIsNull {
				t.Fatal("legacy named-column insert acquired a case relation")
			}
		}
		tu.Must(0, upgraded.Close())
	}
}

// seedLegacyAudit appends events to a v24 fixture with the same columns and hash
// chain (per network) the service writes.
func seedLegacyAudit(t *testing.T, db *sql.DB, events ...domain.AuditEvent) {
	t.Helper()
	for _, e := range events {
		var seq int64
		var prev string
		if err := db.QueryRow(`SELECT seq, hash FROM audit_events WHERE network_id = ? ORDER BY seq DESC LIMIT 1`,
			e.NetworkID).Scan(&seq, &prev); err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		e.Seq, e.PrevHash = seq+1, prev
		e.Hash = service.AuditHash(&e)
		if _, err := db.Exec(`INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,
			target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, e.ID, e.NetworkID, e.Seq, e.OccurredAt.UnixMilli(), string(e.ActorType),
			e.ActorID, e.Action, e.TargetType, e.TargetID, e.RequestID, e.IdemRef, "", "", e.Reason, e.PrevHash, e.Hash); err != nil {
			t.Fatal(err)
		}
	}
}

// resetLogRows returns credential_reset_log in sequence order as SQLite JSON
// arrays (person, performer or null, kind, reset time in milliseconds).
func resetLogRows(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT json_array(person_id,performed_by,kind,reset_at) FROM credential_reset_log ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// historicalNotifications reads every stored v24 notification field. Raw SQLite
// JSON arrays preserve NULL, integer and text values without using current DTOs.
func historicalNotifications(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT json_array(id,network_id,member_id,kind,title,body,link,dedupe_key,created_at,read_at)
		FROM notifications ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var result []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}
