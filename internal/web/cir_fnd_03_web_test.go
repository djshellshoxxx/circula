package web

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// WS-1 (A3-F02, DEC-014): HTML admin member-restore refuses break-glass-only
// reinstatement of a suspended administrator or reviewer while still allowing
// ordinary suspended members.
func TestCIRFND03WebBreakGlassCannotRestorePrivilegedMember(t *testing.T) {
	w := newWorld(t)
	sys := domain.SystemActor("cir-fnd-03-web")
	tu.Must(0, w.env.Svc.AssignRole(w.env.Ctx, sys, w.net.ID, w.bobM.ID, domain.RoleReviewer))
	carol, _ := w.env.Member(w.admin, w.net, "carol@example.org")
	_ = carol
	tu.Must(0, w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "review"))

	tu.Must(w.env.Svc.OpenBreakGlass(w.env.Ctx, sys, service.OpenBreakGlassInput{
		Network: w.net.ID, Operator: "Olga", SecondOperator: "Sam Second", Reason: "incident", TTL: time.Hour,
	}))
	tu.Must(w.env.Svc.GrantBreakGlassAdmin(w.env.Ctx, sys, service.GrantBreakGlassInput{
		Network: w.net.ID, Login: "carol@example.org", Reason: "stabilise",
	}))

	bg := w.browser(t)
	bg.login("carol@example.org")
	form := bg.get(w.base() + "/admin/members/" + w.bobM.ID + "/restore")
	resp := bg.post(w.base()+"/admin/members/"+w.bobM.ID+"/restore", form, url.Values{"reason": {"attempting privileged restore"}})
	if resp.Status != 403 {
		t.Fatalf("break-glass restore of suspended reviewer returned %d, want 403", resp.Status)
	}
	got := tu.Must(w.env.Svc.AdminGetMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID))
	if got.Status != domain.MemberSuspended {
		t.Fatalf("reviewer status became %s after refused web restore", got.Status)
	}
}

// WS-7 (A3-10, DAT-025..028): the HTML invitation form carries an idempotency
// key so re-submitting the same form does not mint duplicate invitations.
func TestCIRFND03WebInvitationFormPreventsDoubleSubmit(t *testing.T) {
	w := newWorld(t)
	adm := w.browser(t)
	adm.login("admin@example.org")
	f := adm.get(w.base() + "/admin/invitations")
	if !strings.Contains(f.Body, `name="idem"`) {
		t.Fatal("admin invitations form is missing hidden idempotency key input")
	}
	first := adm.post(w.base()+"/admin/invitations", f, url.Values{"days": {"5"}})
	adm.mustContain(first, "Invitation created", "/join/")

	// Double-submit with the exact same form snapshot (same idem token) must NOT create a second invitation.
	second := adm.post(w.base()+"/admin/invitations", f, url.Values{"days": {"5"}})
	if second.Status != 409 {
		t.Fatalf("unexpected status on duplicate submit: %d", second.Status)
	}
	if strings.Contains(second.Body, "/join/") {
		t.Fatal("duplicate submit leaked or minted a second join link")
	}
	invs := tu.Must(w.env.Svc.ListInvitations(w.env.Ctx, w.admin, w.net.ID))
	var createdByAdmin int
	var originalID string
	for _, inv := range invs {
		if inv.ExpiresAt.Sub(inv.CreatedAt) == 5*24*time.Hour {
			createdByAdmin++
			originalID = inv.ID
		}
	}
	if createdByAdmin != 1 {
		t.Fatalf("double-submit created %d invitations with 5-day TTL, want 1", createdByAdmin)
	}

	adm.mustContain(second, "The original link is still valid.", "revoke this invitation", `aria-describedby="invitation-retry"`)
	path := w.base() + "/admin/invitations/" + originalID + "/revoke"
	adm.mustContain(second, `action="`+path+`"`)
	adm.post(path, second, nil)
	third := adm.post(w.base()+"/admin/invitations", f, url.Values{"days": {"5"}})
	if third.Status != 409 || strings.Contains(third.Body, "invitation-retry") || strings.Contains(third.Body, "/join/") {
		t.Fatalf("replaying a revoked invitation must not offer the original link or suggest revoking it: status %d", third.Status)
	}
	adm.mustContain(third, "Revoked")
}
