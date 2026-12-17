package service_test

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

const supersedePassword = "correct horse battery"

// An administrator's deferred request followed by the member's own self request
// upgrades the pending deferral to self semantics: once processed, the result
// equals an immediate self erasure of the same member.
func TestSelfRequestSupersedesPendingAdminDeferral(t *testing.T) {
	wi, di := parityWorld(t)
	tu.Must(wi.Svc.WithdrawDispute(wi.Ctx, wi.b, wi.net.ID, di.ID))
	ledgerI := wi.ledgerState(t)
	rep, err := wi.Svc.EraseMyData(wi.Ctx, wi.a, wi.net.ID, "", supersedePassword)
	if err != nil {
		t.Fatalf("immediate self erasure: %v", err)
	}
	want := wi.parityState(t, wi.aM.PersonID, rep.MemberID, ledgerI)
	if want.LoginKept {
		t.Fatal("fixture: immediate self erasure kept the login")
	}

	wd, dd := parityWorld(t)
	ledgerD := wd.ledgerState(t)
	_, err = wd.Svc.AnonymiseMember(wd.Ctx, wd.admin, wd.net.ID, wd.aM.ID, "admin request")
	wantCode(t, err, domain.ErrBlocked)
	_, err = wd.Svc.EraseMyData(wd.Ctx, wd.a, wd.net.ID, "", supersedePassword)
	wantCode(t, err, domain.ErrBlocked)
	if n := wd.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ?`, wd.aM.ID); n != 1 {
		t.Fatalf("pending deferral rows after upgrade: %d, want 1", n)
	}
	if n := wd.count(t, `SELECT COUNT(*) FROM erasure_deferral_supersessions s JOIN erasure_deferrals d ON d.id = s.deferral_id
		WHERE d.member_id = ? AND d.requested_by = 'admin' AND s.superseded_by = 'self'`, wd.aM.ID); n != 1 {
		t.Fatalf("admin deferral not superseded by self: %d", n)
	}
	if n := countOfAction(wd.auditActions(wd.net.ID), domain.ActErasureDeferralSuperseded); n != 1 {
		t.Fatalf("erasure.deferral_superseded events: %d, want 1", n)
	}

	tu.Must(wd.Svc.WithdrawDispute(wd.Ctx, wd.b, wd.net.ID, dd.ID))
	rp := tu.Must(wd.Svc.ProcessDeferredErasures(wd.Ctx))
	if rp.Processed != 1 || rp.Blocked != 0 {
		t.Fatalf("processing report: %+v", rp)
	}
	got := wd.parityState(t, wd.aM.PersonID, wd.aM.ID, ledgerD)
	if got != want {
		t.Errorf("admin-then-self end state differs from immediate self erasure:\nimmediate %+v\ndeferred  %+v", want, got)
	}
	if got.LoginKept {
		t.Error("login kept after a superseded self request was processed")
	}
}

// A self deferral is not downgraded by a later administrator request.
func TestAdminRequestDoesNotDowngradePendingSelfDeferral(t *testing.T) {
	w, d := parityWorld(t)
	_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", supersedePassword)
	wantCode(t, err, domain.ErrBlocked)
	_, err = w.Svc.AnonymiseMember(w.Ctx, w.admin, w.net.ID, w.aM.ID, "admin request")
	wantCode(t, err, domain.ErrBlocked)

	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ?`, w.aM.ID); n != 1 {
		t.Fatalf("deferral rows: %d, want 1", n)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_supersessions`); n != 0 {
		t.Fatalf("admin request changed the pending self deferral: %d supersessions", n)
	}
	if n := countOfAction(w.auditActions(w.net.ID), domain.ActErasureDeferralSuperseded); n != 0 {
		t.Fatalf("superseded events after an admin request: %d", n)
	}

	tu.Must(w.Svc.WithdrawDispute(w.Ctx, w.b, w.net.ID, d.ID))
	tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if n := w.count(t, `SELECT COUNT(*) FROM persons WHERE login = ?`, anaLogin); n != 0 {
		t.Fatal("login kept: the pending self deferral was downgraded to admin")
	}
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActMemberAnonymised}))
	if len(evs) != 1 || !strings.Contains(evs[0].SummaryAfter, `"self":true`) {
		t.Errorf("member.anonymised does not record self: %+v", evs)
	}
}

// A self request while a self deferral is pending, and a repeated self request
// after an upgrade, add no pending row, no supersession and no second event.
func TestRepeatedSelfRequestsKeepOnePendingRow(t *testing.T) {
	w, _ := deferredWorld(t)
	_, err := w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", supersedePassword)
	wantCode(t, err, domain.ErrBlocked)
	_, err = w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", supersedePassword)
	wantCode(t, err, domain.ErrBlocked)
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ?`, w.aM.ID); n != 1 {
		t.Fatalf("pending self rows after a repeat: %d, want 1", n)
	}
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_supersessions`); n != 0 {
		t.Fatalf("self-on-self recorded a supersession: %d", n)
	}

	// Upgrade once from an admin deferral, then repeat: still one supersession.
	wa, _ := deferredWorld(t)
	_, err = wa.Svc.AnonymiseMember(wa.Ctx, wa.admin, wa.net.ID, wa.aM.ID, "request")
	wantCode(t, err, domain.ErrBlocked)
	for i := 0; i < 2; i++ {
		_, err = wa.Svc.EraseMyData(wa.Ctx, wa.a, wa.net.ID, "", supersedePassword)
		wantCode(t, err, domain.ErrBlocked)
	}
	if n := wa.count(t, `SELECT COUNT(*) FROM erasure_deferrals WHERE member_id = ?`, wa.aM.ID); n != 1 {
		t.Fatalf("pending rows after upgrade and repeat: %d, want 1", n)
	}
	if n := wa.count(t, `SELECT COUNT(*) FROM erasure_deferral_supersessions`); n != 1 {
		t.Fatalf("supersessions: %d, want 1", n)
	}
	if n := countOfAction(wa.auditActions(wa.net.ID), domain.ActErasureDeferralSuperseded); n != 1 {
		t.Fatalf("superseded events: %d, want 1", n)
	}
}

// A system (operator) deferral is also upgraded by a self request.
func TestSelfRequestSupersedesPendingSystemDeferral(t *testing.T) {
	w, d := deferredWorld(t)
	_, err := w.Svc.AnonymiseMember(w.Ctx, domain.SystemActor("cli-erase-member"), w.net.ID, w.aM.ID, "operator request")
	wantCode(t, err, domain.ErrBlocked)
	_, err = w.Svc.EraseMyData(w.Ctx, w.a, w.net.ID, "", supersedePassword)
	wantCode(t, err, domain.ErrBlocked)
	if n := w.count(t, `SELECT COUNT(*) FROM erasure_deferral_supersessions`); n != 1 {
		t.Fatalf("supersessions after self on system deferral: %d, want 1", n)
	}
	tu.Must(w.Svc.WithdrawDispute(w.Ctx, w.b, w.net.ID, d.ID))
	tu.Must(w.Svc.ProcessDeferredErasures(w.Ctx))
	if n := w.count(t, `SELECT COUNT(*) FROM persons WHERE login = ?`, anaLogin); n != 0 {
		t.Fatal("login kept after a self request superseded the operator deferral")
	}
}
