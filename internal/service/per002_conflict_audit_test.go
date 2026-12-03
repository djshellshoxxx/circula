package service_test

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// PER-002 / SEC-010 / DOM-038: a reviewer or administrator who is a party to the
// transaction, or who took part in it by reversing, cannot decide the dispute.
// The refused attempt leaves the dispute, the ledger and the audit trail
// untouched: no audit event is written for it (DOM-010: refusals are for
// operational logs, not the audit trail), while the permitted decision that
// follows writes exactly one dispute.resolved event.
func TestPER002ConflictedDecisionRefusedWithoutAuditEvent(t *testing.T) {
	w := newWorld(t, nil)
	rev, _ := w.reviewer()
	adm2, adm2M := w.Member2(w.admin, "adm2@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, adm2M.ID, domain.RoleAdmin))
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, w.bM.ID, domain.RoleReviewer))

	// d1: the administrator is the payer. d2: adm2 reversed part of the trade.
	t1 := w.Trade(w.net.ID, w.admin, w.b, w.adminM, w.bM, 100)
	d1 := tu.Must(w.open(w.b, t1.ID))
	t2 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 200)
	tu.Must(w.reverse(adm2, t2.ID, 50, "partial"))
	d2 := tu.Must(w.open(w.a, t2.ID))

	cases := []struct {
		name string
		by   domain.Actor
		id   string
		out  domain.DisputeOutcome
	}{
		{"administrator party, dismiss", w.admin, d1.ID, domain.OutcomeDismissed},
		{"administrator party, uphold", w.admin, d1.ID, domain.OutcomeUpheld},
		{"reviewer party (counterparty of the opener), dismiss", w.b, d1.ID, domain.OutcomeDismissed},
		{"reviewer who is the opener and a party", w.b, d2.ID, domain.OutcomeUpheld},
		{"administrator who reversed part of it", adm2, d2.ID, domain.OutcomeDismissed},
		{"administrator who reversed part of it, uphold", adm2, d2.ID, domain.OutcomeUpheld},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := qa016State(t, w)
			_, err := w.resolve(c.by, c.id, c.out, 0, "my own matter")
			wantCode(t, err, domain.ErrForbidden)
			if after := qa016State(t, w); after != before {
				t.Errorf("refused decision changed state:\n before %+v\n after  %+v", before, after)
			}
			if n := len(tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActDisputeResolved, Limit: 50}))); n != 0 {
				t.Errorf("%d %s events after a refusal", n, domain.ActDisputeResolved)
			}
		})
	}

	// The same refusal applies to starting the review.
	before := qa016State(t, w)
	_, err := w.Svc.StartDisputeReview(w.Ctx, w.admin, w.net.ID, d1.ID)
	wantCode(t, err, domain.ErrForbidden)
	if after := qa016State(t, w); after != before {
		t.Errorf("refused review start changed state:\n before %+v\n after  %+v", before, after)
	}

	// An independent reviewer decides: exactly one resolved event, by that reviewer.
	tu.Must(w.resolve(rev, d1.ID, domain.OutcomeDismissed, 0, "no case"))
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActDisputeResolved, Limit: 50}))
	if len(evs) != 1 || evs[0].TargetID != d1.ID {
		t.Errorf("resolved events = %+v, want one for %s", evs, d1.ID)
	}
}
