package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-021 temporary appointment (owner direction 2026-12-16). An appointment by
// administrator recovery lasts domain.AdminRecoveryTermLength (14 days). While it
// runs the appointee has the ordinary administrator powers, except that they may
// not grant or revoke the administrator role. When it ends the role stops
// counting (lazily, from the injected clock), the network is administrator
// required again, and the operator expiry command revokes the role.

// appointed finalises a dual-approved request on a network without an
// administrator, so that the requester (w.a) holds a running temporary term.
func (w *world) appointed(t *testing.T) {
	t.Helper()
	req := w.dualApproved(t)
	w.Clock.Advance(48 * time.Hour)
	tu.Must(w.finalizeRecovery(req.ID, "Ravi"))
	if !w.isAdmin(w.a) {
		t.Fatal("appointee is not an administrator after finalisation")
	}
}

// liveAdmins counts the member's administrator role assignments that are not
// revoked (adminGrants also counts revoked rows).
func (w *world) liveAdmins(memberID string) int {
	w.T.Helper()
	var n int
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM role_assignments WHERE network_id = ? AND member_id = ?
		AND role = 'admin' AND revoked_at IS NULL`, w.net.ID, memberID).Scan(&n); err != nil {
		w.T.Fatal(err)
	}
	return n
}

func (w *world) expireTerms(by domain.Actor) (int, error) {
	return w.Svc.ExpireAdminRecoveryTerms(w.Ctx, by)
}

// The term is 14 days from the applied time; powers work at 13d23h and end at 14d.
func TestGOV021TermPowersEndAt14Days(t *testing.T) {
	w := newWorld(t, nil)
	w.appointed(t)
	var applied, ends int64
	if err := w.Store.DB().QueryRow(`SELECT applied_at, term_ends_at FROM admin_recovery_terms WHERE network_id = ?`,
		w.net.ID).Scan(&applied, &ends); err != nil {
		t.Fatalf("no term row recorded: %v", err)
	}
	if want := int64(domain.AdminRecoveryTermLength / time.Millisecond); ends-applied != want {
		t.Fatalf("term length = %d ms, want %d", ends-applied, want)
	}
	w.Clock.Advance(domain.AdminRecoveryTermLength - time.Hour) // 13 days 23 hours
	if !w.isAdmin(w.a) {
		t.Fatal("temporary administrator refused at 13 days 23 hours")
	}
	w.Clock.Advance(time.Hour) // 14 days
	if w.isAdmin(w.a) {
		t.Fatal("temporary administrator still has powers at 14 days")
	}
	if !tu.Must(w.Svc.GetNetwork(w.Ctx, w.a, w.net.ID)).AdminRequired {
		t.Fatal("network is not administrator required after the term")
	}
	// The grant row is untouched by the lazy end: only the expiry command revokes it.
	if w.liveAdmins(w.aM.ID) != 1 {
		t.Fatal("lazy term end revoked the role row; only the expiry command may")
	}
}

// The expiry command revokes an ended term once, audits it and tells the members.
func TestGOV021TermExpireRevokesOnceAndAudits(t *testing.T) {
	w := newWorld(t, nil)
	w.appointed(t)
	w.Clock.Advance(domain.AdminRecoveryTermLength - time.Minute)
	if n := tu.Must(w.expireTerms(recoveryOp)); n != 0 {
		t.Fatalf("expired a running term: %d", n)
	}
	if w.liveAdmins(w.aM.ID) != 1 {
		t.Fatal("a running term was revoked")
	}
	w.Clock.Advance(time.Minute)
	if _, err := w.expireTerms(w.a); err == nil {
		t.Fatal("a member ran the operator expiry command")
	}
	ledger := ledgerDigest(t, w)
	if n := tu.Must(w.expireTerms(recoveryOp)); n != 1 {
		t.Fatalf("expired %d terms, want 1", n)
	}
	if w.liveAdmins(w.aM.ID) != 0 {
		t.Fatal("expired term still holds the administrator role")
	}
	if n := tu.Must(w.expireTerms(recoveryOp)); n != 0 {
		t.Fatalf("second run expired %d terms, want 0 (idempotent)", n)
	}
	if ledgerDigest(t, w) != ledger {
		t.Fatal("term expiry changed the ledger")
	}
	evs := tu.Must(w.Svc.ListAdminRecoveryEvents(w.Ctx, w.a, w.net.ID, service.AuditQuery{Limit: 500}))
	n := 0
	for _, e := range evs {
		if e.Action == domain.ActAdminRecoveryTermEnded {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("term expiry audited %d times, want 1", n)
	}
	if !hasKind(w.inbox(w.a), service.NotifAdminRecoveryTermEnded) || !hasKind(w.inbox(w.b), service.NotifAdminRecoveryTermEnded) {
		t.Fatal("term expiry notice did not reach the members")
	}
}

// A temporary administrator cannot grant or revoke the administrator role,
// including for themselves or another administrator. Reviewer roles stay open.
func TestGOV021TempAdminCannotChangeAdminRoles(t *testing.T) {
	w := newWorld(t, nil)
	w.appointed(t)
	w.Clock.Advance(24 * time.Hour)
	wantCode(t, w.Svc.AssignRole(w.Ctx, w.a, w.net.ID, w.bM.ID, domain.RoleAdmin), domain.ErrForbidden)
	wantCode(t, w.Svc.AssignRole(w.Ctx, w.a, w.net.ID, w.aM.ID, domain.RoleAdmin), domain.ErrForbidden)
	wantCode(t, w.Svc.RevokeRole(w.Ctx, w.a, w.net.ID, w.adminM.ID, domain.RoleAdmin), domain.ErrForbidden)
	wantCode(t, w.Svc.RevokeRole(w.Ctx, w.a, w.net.ID, w.aM.ID, domain.RoleAdmin), domain.ErrForbidden)
	if w.liveAdmins(w.adminM.ID) != 1 || w.liveAdmins(w.aM.ID) != 1 || w.liveAdmins(w.bM.ID) != 0 {
		t.Fatal("a refused administrator role change changed the roles")
	}
	if err := w.Svc.AssignRole(w.Ctx, w.a, w.net.ID, w.bM.ID, domain.RoleReviewer); err != nil {
		t.Fatalf("temporary administrator refused a reviewer role: %v", err)
	}
}

// A normally appointed administrator is unaffected by the term rules: the
// expiry command leaves their role alone and they keep granting and revoking.
func TestGOV021PermanentAdminUnaffectedByTermRules(t *testing.T) {
	w := newWorld(t, nil)
	if err := w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, w.aM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(3 * domain.AdminRecoveryTermLength)
	if n := tu.Must(w.expireTerms(recoveryOp)); n != 0 {
		t.Fatalf("expiry touched a permanent administrator: %d", n)
	}
	if !w.isAdmin(w.a) || w.liveAdmins(w.aM.ID) != 1 {
		t.Fatal("permanent administrator lost the role")
	}
	if err := w.Svc.AssignRole(w.Ctx, w.a, w.net.ID, w.bM.ID, domain.RoleAdmin); err != nil {
		t.Fatalf("permanent administrator cannot grant: %v", err)
	}
	if err := w.Svc.RevokeRole(w.Ctx, w.a, w.net.ID, w.bM.ID, domain.RoleAdmin); err != nil {
		t.Fatalf("permanent administrator cannot revoke: %v", err)
	}
}

// After the term the network is administrator required and a new request may be made.
func TestGOV021NewRequestAfterTermEnds(t *testing.T) {
	w := newWorld(t, nil)
	w.appointed(t)
	w.Clock.Advance(domain.AdminRecoveryTermLength)
	if _, err := w.askRecovery(w.b); err != nil {
		t.Fatalf("new request after the term ended: %v", err)
	}
}

// The term row is append-only: it cannot be updated or deleted.
func TestGOV021TermRowIsAppendOnly(t *testing.T) {
	w := newWorld(t, nil)
	w.appointed(t)
	if _, err := w.Store.DB().Exec(`UPDATE admin_recovery_terms SET term_ends_at = term_ends_at + 1`); err == nil {
		t.Fatal("term row was updated")
	}
	if _, err := w.Store.DB().Exec(`DELETE FROM admin_recovery_terms`); err == nil {
		t.Fatal("term row was deleted")
	}
}
