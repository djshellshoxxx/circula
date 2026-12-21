package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-021 objection period (owner direction 2026-12-16): after the second
// approval a request waits 48 hours. Any active member other than the
// requester may object once; an objection stops the procedure. After the
// window an operator finalises it, and only then is the appointment applied.

// dualApproved produces a request in its objection period, approved by Olga and
// Piet, on a network without an administrator.
func (w *world) dualApproved(t *testing.T) *domain.AdminRecoveryRequest {
	t.Helper()
	w.orphan()
	req := tu.Must(w.askRecovery(w.a))
	tu.Must(w.approveRecovery(req.ID, "Olga"))
	out := tu.Must(w.approveRecovery(req.ID, "Piet"))
	if out.Request.Status != domain.AdminRecoveryObjectionPeriod || out.Request.ObjectionEndsAt == nil {
		t.Fatalf("second approval = %+v", out.Request)
	}
	if !out.Request.ObjectionEndsAt.Equal(w.Clock.Now().Add(48 * time.Hour)) {
		t.Fatalf("objection ends %v, want 48 hours after the second approval", out.Request.ObjectionEndsAt)
	}
	if w.adminGrants(w.aM.ID) != 0 || w.isAdmin(w.a) {
		t.Fatal("the second approval appointed before the objection period ended")
	}
	return out.Request
}

func (w *world) objectRecovery(by domain.Actor, id string) (*domain.AdminRecoveryRequest, error) {
	return w.Svc.ObjectAdminRecovery(w.Ctx, by, w.net.ID, id, service.AdminRecoveryInput{IdempotencyKey: w.Key()})
}

func (w *world) finalizeRecovery(id, operator string) (*domain.AdminRecoveryRequest, error) {
	return w.Svc.FinalizeAdminRecovery(w.Ctx, recoveryOp, service.AdminRecoveryDecision{Network: w.net.Slug, RequestID: id,
		Operator: operator, Reason: "objection period ended; no objection; identity confirmed"})
}

// Objection at 47h59m stops the procedure for good.
func TestGOV021ObjectionAt47h59mStopsIt(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	ledger := ledgerDigest(t, w)
	w.Clock.Advance(48*time.Hour - time.Minute)
	got := tu.Must(w.objectRecovery(w.b, req.ID))
	if got.Status != domain.AdminRecoveryObjected {
		t.Fatalf("status after objection = %s", got.Status)
	}
	if w.adminGrants(w.aM.ID) != 0 || w.isAdmin(w.a) {
		t.Fatal("objected request appointed an administrator")
	}
	_, err := w.finalizeRecovery(req.ID, "Ravi")
	wantCode(t, err, domain.ErrInvalidState)
	w.Clock.Advance(7 * 24 * time.Hour)
	if n, err := w.Svc.ExpireAdminRecovery(w.Ctx, recoveryOp); err != nil || n != 0 {
		t.Fatalf("expiry of an objected request = %d, %v", n, err)
	}
	if ledgerDigest(t, w) != ledger {
		t.Fatal("objection changed the ledger")
	}
	// Members hear that the procedure stopped; the objector is not named.
	if !hasKind(w.inbox(w.a), service.NotifAdminRecoveryObjected) || !hasKind(w.inbox(w.b), service.NotifAdminRecoveryObjected) {
		t.Fatal("objection notice did not reach every member")
	}
	evs := tu.Must(w.Svc.ListAdminRecoveryEvents(w.Ctx, w.a, w.net.ID, service.AuditQuery{Limit: 500}))
	found := false
	for _, e := range evs {
		if e.Action == domain.ActAdminRecoveryObjected {
			found = true
			if e.ActorID != "" {
				t.Fatalf("members see the objector id %q", e.ActorID)
			}
		}
	}
	if !found {
		t.Fatal("objection was not audited at network scope")
	}
}

// Finalising inside the window is refused; at the end of it, it applies.
func TestGOV021FinalizeAt47h59mRefusedAt48hApplies(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	ledger := ledgerDigest(t, w)
	w.Clock.Advance(48*time.Hour - time.Minute)
	_, err := w.finalizeRecovery(req.ID, "Ravi")
	wantCode(t, err, domain.ErrInvalidState)
	if w.adminGrants(w.aM.ID) != 0 {
		t.Fatal("refused finalisation appointed")
	}
	w.Clock.Advance(time.Minute)
	done := tu.Must(w.finalizeRecovery(req.ID, "Ravi"))
	if ledgerDigest(t, w) != ledger {
		t.Fatal("finalising the appointment changed the ledger")
	}
	if done.Status != domain.AdminRecoveryApplied || done.ClosedBy != "Ravi" || done.RoleAssignment == "" {
		t.Fatalf("finalised = %+v", done)
	}
	if !w.isAdmin(w.a) || w.adminGrants(w.aM.ID) != 1 || tu.Must(w.Svc.GetNetwork(w.Ctx, w.a, w.net.ID)).AdminRequired {
		t.Fatal("finalised request did not appoint the administrator")
	}
	if !hasKind(w.inbox(w.b), service.NotifAdminRecoveryApplied) {
		t.Fatal("appointment notice did not reach members")
	}
}

// A second objection, by anyone, is refused: one objection ends the request.
func TestGOV021SecondObjectionRefused(t *testing.T) {
	w := newWorld(t, nil)
	third, _ := w.Member(w.admin, w.net, "dora@example.org") // before the administrator is suspended
	req := w.dualApproved(t)
	tu.Must(w.objectRecovery(w.b, req.ID))
	_, err := w.objectRecovery(third, req.ID)
	wantCode(t, err, domain.ErrInvalidState)
	_, err = w.objectRecovery(w.b, req.ID)
	wantCode(t, err, domain.ErrInvalidState)
}

// The requester cannot object to their own request.
func TestGOV021RequesterCannotObject(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	w.Clock.Advance(time.Hour)
	_, err := w.objectRecovery(w.a, req.ID)
	wantCode(t, err, domain.ErrForbidden)
	got := tu.Must(w.Svc.ListAdminRecoveryRequests(w.Ctx, w.b, w.net.ID, service.Page{}))
	if len(got) != 1 || got[0].Status != domain.AdminRecoveryObjectionPeriod {
		t.Fatalf("requester objection changed the request: %+v", got)
	}
}

// Someone who is not a member of the network cannot object.
func TestGOV021NonMemberCannotObject(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	outsider := w.Person("outsider@example.org")
	if _, err := w.objectRecovery(outsider, req.ID); err == nil {
		t.Fatal("a non-member objected")
	}
	got := tu.Must(w.Svc.ListAdminRecoveryRequests(w.Ctx, w.b, w.net.ID, service.Page{}))
	if len(got) != 1 || got[0].Status != domain.AdminRecoveryObjectionPeriod {
		t.Fatalf("non-member objection changed the request: %+v", got)
	}
}

// Finalising is refused when an administrator appeared during the window.
func TestGOV021FinalizeRefusedWhenAdminAppeared(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	// The former administrator is reinstated directly: an administrator exists again.
	if _, err := w.Store.DB().Exec(`UPDATE members SET status='active' WHERE id = ?`, w.adminM.ID); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(48 * time.Hour)
	_, err := w.finalizeRecovery(req.ID, "Ravi")
	wantCode(t, err, domain.ErrInvalidState)
	if w.adminGrants(w.aM.ID) != 0 {
		t.Fatal("finalised while an administrator was active")
	}
}

// Finalising needs an operator other than either approving operator.
func TestGOV021FinalizeNeedsThirdOperator(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	w.Clock.Advance(48 * time.Hour)
	for _, same := range []string{"Olga", "piet", " OLGA "} {
		_, err := w.finalizeRecovery(req.ID, same)
		wantCode(t, err, domain.ErrForbidden)
	}
	if w.adminGrants(w.aM.ID) != 0 {
		t.Fatal("an approving operator finalised alone")
	}
}

// An objection period is not cut short by the request's own seven-day expiry:
// the window may end after it, and the objection is still possible.
func TestGOV021ObjectionPeriodOutlivesRequestExpiry(t *testing.T) {
	w := newWorld(t, nil)
	w.orphan()
	req := tu.Must(w.askRecovery(w.a))
	tu.Must(w.approveRecovery(req.ID, "Olga"))
	w.Clock.Advance(domain.AdminRecoveryTTL - 2*time.Hour) // second approval just before the request expires
	tu.Must(w.approveRecovery(req.ID, "Piet"))
	w.Clock.Advance(3 * time.Hour) // past ExpiresAt, still inside the objection window
	got := tu.Must(w.Svc.ListAdminRecoveryRequests(w.Ctx, w.b, w.net.ID, service.Page{}))
	if len(got) != 1 || got[0].Status != domain.AdminRecoveryObjectionPeriod || !got[0].CanObject {
		t.Fatalf("after the request TTL: %+v", got)
	}
	if out := tu.Must(w.objectRecovery(w.b, req.ID)); out.Status != domain.AdminRecoveryObjected {
		t.Fatalf("objection after the request TTL: %+v", out)
	}
}

func TestGOV021UnfinalizedObjectionPeriodExpires(t *testing.T) {
	w := newWorld(t, nil)
	req := w.dualApproved(t)
	w.Clock.Advance(48*time.Hour + domain.AdminRecoveryFinalizeWindow - time.Millisecond)
	if n, err := w.Svc.ExpireAdminRecovery(w.Ctx, recoveryOp); err != nil || n != 0 {
		t.Fatalf("expired early: %d, %v", n, err)
	}
	w.Clock.Advance(time.Millisecond)
	if n, err := w.Svc.ExpireAdminRecovery(w.Ctx, recoveryOp); err != nil || n != 1 {
		t.Fatalf("expiry = %d, %v", n, err)
	}
	_, err := w.finalizeRecovery(req.ID, "Ravi")
	wantCode(t, err, domain.ErrInvalidState)
	if w.adminGrants(w.aM.ID) != 0 {
		t.Fatal("expired request appointed")
	}
}
