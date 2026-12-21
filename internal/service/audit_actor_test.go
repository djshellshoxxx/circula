package service_test

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// DOM-036: the audit event of an administrator reversal names the acting
// administrator, carries the stated reason, and concerns both parties. A
// refused reversal writes no such event.
func TestAdministratorReversalAuditNamesActorAndReason(t *testing.T) {
	w := newWorld(t, nil)
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	reversed := func() []*domain.AuditEvent {
		return tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActTxReversed}))
	}

	_, err := w.reverse(w.a, tx.ID, 0, "I want my money back") // a party is refused
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.reverse(w.admin, tx.ID, 0, "") // no reason is refused
	wantCode(t, err, domain.ErrValidation)
	if n := len(reversed()); n != 0 {
		t.Fatalf("refused reversals wrote %d reversal events", n)
	}

	const reason = "refund: wrong item delivered"
	tu.Must(w.reverse(w.admin, tx.ID, 400, reason))
	evs := reversed()
	if len(evs) != 1 {
		t.Fatalf("reversal events = %d, want 1", len(evs))
	}
	e := evs[0]
	if e.ActorType != domain.ActorAdmin || e.ActorID != w.adminM.ID {
		t.Errorf("actor %s %s, want admin %s", e.ActorType, e.ActorID, w.adminM.ID)
	}
	if e.Reason != reason || e.NetworkID != w.net.ID || e.TargetType != "transaction" || e.TargetID == "" || e.TargetID == tx.ID {
		t.Errorf("event %+v: reason, network or target wrong (target must be the reversal, not the original)", e)
	}
	if !strings.Contains(e.SummaryBefore, tx.ID) || !strings.Contains(e.SummaryAfter, `"amount":400`) {
		t.Errorf("summaries %q -> %q", e.SummaryBefore, e.SummaryAfter)
	}
	if len(e.SubjectIDs) != 2 || !containsAll(e.SubjectIDs, w.aM.ID, w.bM.ID) {
		t.Errorf("subjects %v, want both parties", e.SubjectIDs)
	}
}

// DOM-038: the audit event of a dispute decision records the reviewer who
// decided, as a reviewer, and the decision without leaking the rationale text.
func TestDisputeDecisionAuditRecordsTheReviewer(t *testing.T) {
	w := newWorld(t, nil)
	rev, revM := w.reviewer()
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	d := tu.Must(w.open(w.a, tx.ID))
	resolved := func() []*domain.AuditEvent {
		return tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActDisputeResolved, TargetID: d.ID}))
	}

	_, err := w.resolve(w.b, d.ID, domain.OutcomeDismissed, 0, "not mine to decide") // a party is refused
	wantCode(t, err, domain.ErrForbidden)
	if n := len(resolved()); n != 0 {
		t.Fatalf("a refused decision wrote %d decision events", n)
	}

	const rationale = "the buyer confirmed receipt in the thread"
	tu.Must(w.resolve(rev, d.ID, domain.OutcomeDismissed, 0, rationale))
	evs := resolved()
	if len(evs) != 1 {
		t.Fatalf("decision events = %d, want 1", len(evs))
	}
	e := evs[0]
	if e.ActorType != domain.ActorReviewer || e.ActorID != revM.ID {
		t.Errorf("actor %s %s, want reviewer %s", e.ActorType, e.ActorID, revM.ID)
	}
	if e.TargetType != "dispute" || e.NetworkID != w.net.ID || !strings.Contains(e.SummaryAfter, string(domain.OutcomeDismissed)) {
		t.Errorf("event %+v", e)
	}
	if strings.Contains(e.Reason, rationale) || strings.Contains(e.SummaryAfter, rationale) {
		t.Errorf("the audit event repeats the rationale: %q / %q", e.Reason, e.SummaryAfter)
	}
	if len(e.SubjectIDs) != 2 || !containsAll(e.SubjectIDs, w.aM.ID, w.bM.ID) {
		t.Errorf("subjects %v, want both parties", e.SubjectIDs)
	}
}

func containsAll(have []string, want ...string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}
