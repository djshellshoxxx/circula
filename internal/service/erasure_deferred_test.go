package service_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// deferredWorld: ana trades with ben, then departs; ben opens a dispute on the
// trade afterwards, so the departed member's erasure is blocked by a live dispute.
func deferredWorld(t *testing.T) (*world, *domain.Dispute) {
	t.Helper()
	w := newWorld(t, nil)
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	w.depart(w.admin, w.aM)
	d := tu.Must(w.Svc.OpenDispute(w.Ctx, w.b, w.net.ID, service.OpenDisputeInput{TxID: tx.ID, Category: "other", Statement: "late", IdempotencyKey: w.Key()}))
	return w, d
}

func (w *world) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := w.Store.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *world) displayName(t *testing.T, memberID string) string {
	t.Helper()
	var name string
	if err := w.Store.DB().QueryRow(`SELECT display_name FROM members WHERE id = ?`, memberID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

// ledgerState captures everything the ledger keeps: account balances and entries.
func (w *world) ledgerState(t *testing.T) string {
	t.Helper()
	var balances string
	if err := w.Store.DB().QueryRow(`SELECT group_concat(id || ':' || balance, ',') FROM (
		SELECT id, balance FROM accounts WHERE network_id = ? ORDER BY id)`, w.net.ID).Scan(&balances); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s|entries=%d|sum=%d", balances,
		w.count(t, `SELECT COUNT(*) FROM entries WHERE network_id = ?`, w.net.ID),
		w.count(t, `SELECT COALESCE(SUM(amount),0) FROM entries WHERE network_id = ?`, w.net.ID))
}

func anyContains(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

func countOfAction(actions []string, want string) int {
	n := 0
	for _, a := range actions {
		if a == want {
			n++
		}
	}
	return n
}

func countOfKind(kinds []string, want string) int { return countOfAction(kinds, want) }

// A blocked erasure records a deferral, an audit event and a notice; nothing is erased.
func TestErasureDeferredOnOpenDispute(t *testing.T) {
	w, _ := deferredWorld(t)
	before := w.displayName(t, w.aM.ID)

	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	var de *domain.Error
	if !asDomain(err, &de) || !anyContains(de.Blockers, "unresolved dispute") {
		t.Fatalf("blockers: %+v", de)
	}

	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE network_id = ? AND member_id = ? AND person_id = ?
		AND reason_code = 'open_dispute' AND requested_by = 'admin'`, w.net.ID, w.aM.ID, w.aM.PersonID); n != 1 {
		t.Fatalf("deferral rows: %d, want 1", n)
	}
	if n := countOfAction(w.auditActions(w.net.ID), domain.ActErasureDeferred); n != 1 {
		t.Fatalf("erasure.deferred audit events: %d, want 1", n)
	}
	if n := countOfKind(w.inbox(w.admin), service.NotifErasureDeferred); n != 1 {
		t.Fatalf("notices to the requester: %d, want 1", n)
	}
	if got := w.displayName(t, w.aM.ID); got != before {
		t.Fatalf("name changed by a deferred erasure: %q", got)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM member_erasures`); n != 0 {
		t.Fatalf("member erased although blocked: %d", n)
	}
}

// Repeating the request while deferred adds no second pending row, event or notice.
func TestErasureDeferredDuplicateRequest(t *testing.T) {
	w, _ := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	actions, kinds := len(w.auditActions(w.net.ID)), len(w.inbox(w.admin))

	_, err = w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request again")
	wantCode(t, err, domain.ErrBlocked)
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals`); n != 1 {
		t.Fatalf("deferral rows after a repeat: %d, want 1", n)
	}
	if len(w.auditActions(w.net.ID)) != actions || len(w.inbox(w.admin)) != kinds {
		t.Fatal("a repeated request wrote another audit event or notice")
	}
}

// Processing while the dispute is still open changes nothing.
func TestErasureDeferredProcessWhileBlocked(t *testing.T) {
	w, _ := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	before := w.displayName(t, w.aM.ID)

	rep := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if rep.Processed != 0 || rep.Blocked != 1 {
		t.Fatalf("report: %+v, want 0 processed, 1 blocked", rep)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals`); n != 1 {
		t.Fatalf("deferral removed while blocked: %d rows", n)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_outcomes`); n != 0 {
		t.Fatalf("deferral marked done while blocked: %d", n)
	}
	if w.displayName(t, w.aM.ID) != before || w.count(t, `SELECT COUNT(*) FROM member_erasures`) != 0 {
		t.Fatal("processing while blocked erased something")
	}
}

// Once the dispute is closed the deferred erasure runs, is marked done and is audited.
// The re-run is a no-op. The ledger is unchanged.
func TestErasureDeferredProcessedAfterDisputeClosed(t *testing.T) {
	w, d := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	ledger := w.ledgerState(t)

	tu.Must(w.Svc.StartDisputeReview(w.Ctx, w.admin, w.net.ID, d.ID))
	tu.Must(w.Svc.ResolveDispute(w.Ctx, w.admin, w.net.ID, service.ResolveInput{DisputeID: d.ID,
		Outcome: domain.OutcomeDismissed, Rationale: "no case", IdempotencyKey: w.Key()}))

	rep := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if rep.Processed != 1 || rep.Blocked != 0 {
		t.Fatalf("report: %+v, want 1 processed", rep)
	}
	if name := w.displayName(t, w.aM.ID); !strings.HasPrefix(name, "Former member ") {
		t.Fatalf("name not replaced: %q", name)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM member_erasures WHERE member_id = ?`, w.aM.ID); n != 1 {
		t.Fatalf("member_erasures rows: %d", n)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_outcomes o JOIN erasure_deferrals d ON d.id = o.deferral_id
		WHERE d.member_id = ? AND o.outcome = 'done'`, w.aM.ID); n != 1 {
		t.Fatalf("deferral not marked done: %d", n)
	}
	actions := w.auditActions(w.net.ID)
	if countOfAction(actions, domain.ActErasureDeferralDone) != 1 || countOfAction(actions, domain.ActMemberAnonymised) != 1 {
		t.Fatalf("audit after processing: %v", actions)
	}
	if got := w.ledgerState(t); got != ledger {
		t.Fatalf("ledger changed by erasure:\nbefore %s\nafter  %s", ledger, got)
	}
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatal(rep.Findings)
	}

	// Idempotent re-run: nothing pending, nothing written.
	again := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if again.Processed != 0 || again.Blocked != 0 {
		t.Fatalf("re-run report: %+v", again)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM member_erasures`); n != 1 {
		t.Fatalf("re-run erased again: %d", n)
	}
	if n := countOfAction(w.auditActions(w.net.ID), domain.ActMemberAnonymised); n != 1 {
		t.Fatalf("re-run audited again: %d", n)
	}
}

// An administrator's deferred request never removes the login (A3-05).
func TestErasureDeferredAdminKeepsLogin(t *testing.T) {
	w, d := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	tu.Must(w.Svc.StartDisputeReview(w.Ctx, w.admin, w.net.ID, d.ID))
	tu.Must(w.Svc.ResolveDispute(w.Ctx, w.admin, w.net.ID, service.ResolveInput{DisputeID: d.ID,
		Outcome: domain.OutcomeDismissed, Rationale: "no case", IdempotencyKey: w.Key()}))
	tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if n := w.count(t, `SELECT COUNT(*) FROM persons WHERE login = ?`, anaLogin); n != 1 {
		t.Fatalf("login removed by an administrator's deferred erasure: %d", n)
	}
}

// The member's own deferred request is recorded as self and, once processed, erases the login
// (the member passed the password step-up when asking).
func TestErasureDeferredSelfRequest(t *testing.T) {
	w, d := deferredWorld(t)
	_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", "correct horse battery")
	wantCode(t, err, domain.ErrBlocked)
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ? AND requested_by = 'self'`, w.aM.ID); n != 1 {
		t.Fatalf("self deferral rows: %d", n)
	}
	tu.Must(w.Svc.StartDisputeReview(w.Ctx, w.admin, w.net.ID, d.ID))
	tu.Must(w.Svc.ResolveDispute(w.Ctx, w.admin, w.net.ID, service.ResolveInput{DisputeID: d.ID,
		Outcome: domain.OutcomeDismissed, Rationale: "no case", IdempotencyKey: w.Key()}))
	rep := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if rep.Processed != 1 {
		t.Fatalf("report: %+v", rep)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM persons WHERE login = ?`, anaLogin); n != 0 {
		t.Fatal("login kept after the member's own deferred erasure")
	}
}

// The operator CLI path (System actor) is recorded with its own requester kind,
// not the administrator kind: an operator deferral is an operator request.
func TestErasureDeferredSystemRequestRecorded(t *testing.T) {
	w, _ := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("cli-erase-member"), w.net.ID, w.aM.ID, "operator request")
	wantCode(t, err, domain.ErrBlocked)
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ? AND requested_by = 'system'`, w.aM.ID); n != 1 {
		t.Fatalf("system deferral rows: %d, want 1", n)
	}
	// The system requester has no member, so the data subject is told instead.
	if n := countOfKind(w.inbox(w.a), service.NotifErasureDeferred); n != 1 {
		t.Fatalf("notices to the member: %d", n)
	}
}

// An operator's deferred erasure removes the login once processed, as a direct
// operator erasure does (A3-05 restricts tenant administrators, not the operator).
func TestErasureDeferredSystemRequestErasesLogin(t *testing.T) {
	w, d := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("cli-erase-member"), w.net.ID, w.aM.ID, "operator request")
	wantCode(t, err, domain.ErrBlocked)
	tu.Must(w.Svc.StartDisputeReview(w.Ctx, w.admin, w.net.ID, d.ID))
	tu.Must(w.Svc.ResolveDispute(w.Ctx, w.admin, w.net.ID, service.ResolveInput{DisputeID: d.ID,
		Outcome: domain.OutcomeDismissed, Rationale: "no case", IdempotencyKey: w.Key()}))
	rep := tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if rep.Processed != 1 {
		t.Fatalf("report: %+v", rep)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM persons WHERE login = ?`, anaLogin); n != 0 {
		t.Fatal("login kept after an operator's deferred erasure; a direct operator erasure removes it")
	}
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_outcomes o JOIN erasure_deferrals d ON d.id = o.deferral_id
		WHERE d.member_id = ? AND o.outcome = 'done'`, w.aM.ID); n != 1 {
		t.Fatalf("deferral not marked done: %d", n)
	}
}

// Deferral rows and their outcomes are append-only at the database level.
func TestErasureDeferralRowsAreAppendOnly(t *testing.T) {
	w, _ := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	if _, err := w.Store.DB().Exec(`UPDATE erasure_deferrals SET requested_by = 'self'`); err == nil {
		t.Fatal("a deferral row was updated")
	}
	if _, err := w.Store.DB().Exec(`DELETE FROM erasure_deferrals`); err == nil {
		t.Fatal("a deferral row was deleted")
	}
	// A second deferral for the same member is refused by the database, too.
	if _, err := w.Store.DB().Exec(`INSERT INTO erasure_deferrals(id,network_id,member_id,person_id,requested_at,reason_code,requested_by)
		SELECT 'dup', network_id, member_id, person_id, requested_at, reason_code, requested_by FROM erasure_deferrals`); err == nil {
		t.Fatal("a second deferral for one member was stored")
	}
}
