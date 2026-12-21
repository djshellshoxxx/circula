package service_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type disputeTrace struct {
	ID    string
	Input struct {
		Command, Outcome    string
		Amount              int64 `json:"amount,string"`
		Remaining           int64 `json:"remaining,string"`
		Roles, Conflicts    []string
		Resetters           []string `json:"resetter_conflicts"`
		Inactive, Responded bool
		MissingMFA          bool    `json:"mfa_missing"`
		RecoveryAge         *int64  `json:"recovery_age_ms"`
		ResponseDue         *int64  `json:"response_due_ms"`
		WaiveReason         *string `json:"waive_reason"`
		Rationale           *string
		Suspended           bool `json:"network_inactive"`
		Competing           bool `json:"competing_dispute"`
	}
	Expected struct {
		Result   string
		Reversal int64 `json:"reversal,string"`
		Waived   bool
	}
}

// CPS-012: reproduce the shared decision facts through service calls. The
// synthetic role and conflict flags never enter the decision command itself.
func TestCPSDisputeDecisions(t *testing.T) {
	var suite struct {
		Protocol string
		Vectors  []disputeTrace
	}
	raw, err := os.ReadFile("../../docs/protocols/dispute-vectors.json")
	noErr(t, err)
	noErr(t, json.Unmarshal(raw, &suite))
	if suite.Protocol != "CPS-012" || len(suite.Vectors) != 46 {
		t.Fatalf("unexpected suite %q with %d vectors", suite.Protocol, len(suite.Vectors))
	}
	for _, v := range suite.Vectors {
		t.Run(v.ID, func(t *testing.T) { runDisputeTrace(t, v) })
	}
}

func runDisputeTrace(t *testing.T, v disputeTrace) {
	in := v.Input
	w := newWorld(t, func(p *domain.Policy) {
		if in.ResponseDue != nil {
			p.ResponsePeriodDays = 1
		}
	})
	net := w.net.ID
	const login = "decider@example.org"
	actor, member := w.Member(w.admin, w.net, login)
	if in.RecoveryAge != nil || len(in.Resetters) > 0 {
		resetAndRegrant(t, w, actor, member, login)
		age := service.CredentialRecoveryCooldown
		if in.RecoveryAge != nil {
			age = time.Duration(*in.RecoveryAge) * time.Millisecond
		}
		w.Clock.Advance(age)
		actor = cooldownLogin(t, w, login, newPW)
	} else {
		// The payer creates and opens the case. The payee accepts it.
		if slices.Contains(in.Conflicts, "acceptor") {
			actor, member = w.b, w.bM
		} else if slices.Contains(in.Conflicts, "party") || slices.Contains(in.Conflicts, "creator") || slices.Contains(in.Conflicts, "opener") {
			actor, member = w.a, w.aM
		}
		if slices.Contains(in.Roles, "reviewer") {
			noErr(t, w.Svc.AssignRole(w.Ctx, w.admin, net, member.ID, domain.RoleReviewer))
		}
	}
	if slices.Contains(in.Roles, "admin") || slices.Contains(in.Conflicts, "reversal-author") {
		noErr(t, w.Svc.AssignRole(w.Ctx, w.admin, net, member.ID, domain.RoleAdmin))
	}
	if slices.Contains(in.Roles, "break-glass") {
		w.openBG(time.Hour)
		tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{Network: net, Login: login, Reason: "temporary support"}))
	}
	if in.Inactive {
		noErr(t, w.Svc.SuspendMember(w.Ctx, w.admin, net, member.ID, "inactive"))
	}

	payer, payerM := w.a, w.aM
	if slices.Contains(in.Resetters, "opener") || slices.Contains(in.Resetters, "requester") {
		payer, payerM = w.admin, w.adminM
	}
	original := max(in.Remaining, 60)
	reversedByActor := slices.Contains(in.Conflicts, "reversal-author")
	if reversedByActor || slices.Contains(in.Resetters, "reversal-author") {
		original++
	}
	tx := w.Trade(net, payer, w.b, payerM, w.bM, original)
	if reversedByActor {
		tu.Must(w.reverse(actor, tx.ID, 1, "correction"))
		noErr(t, w.Svc.RevokeRole(w.Ctx, w.admin, net, member.ID, domain.RoleAdmin))
	} else if slices.Contains(in.Resetters, "reversal-author") {
		tu.Must(w.reverse(w.admin, tx.ID, 1, "correction"))
	}
	d := tu.Must(w.open(payer, tx.ID))
	if in.Responded {
		noErr(t, w.respond(w.b, d.ID, "delivered"))
	}
	if in.ResponseDue != nil {
		w.Clock.Advance(24*time.Hour - time.Duration(*in.ResponseDue)*time.Millisecond)
	}
	if in.Command == "rereview" {
		first, _ := w.reviewer()
		if slices.Contains(in.Conflicts, "original-reviewer") {
			first = actor
		}
		if slices.Contains(in.Resetters, "original-reviewer") {
			first = w.admin
		}
		outcome := domain.OutcomeDismissed
		if original > in.Remaining {
			outcome = domain.OutcomePartiallyUpheld
		}
		tu.Must(w.resolve(first, d.ID, outcome, original-in.Remaining, "first decision"))
		noErr(t, w.rereview(payer, d.ID, "review again"))
		if in.Competing {
			tu.Must(w.open(payer, tx.ID))
		}
		if in.Suspended {
			noErr(t, w.Svc.SuspendNetwork(w.Ctx, w.admin, net, "paused"))
		}
	}

	svc := w.Svc
	if in.MissingMFA {
		svc = tu.Must(service.New(w.Store, service.Config{Clock: w.Clock, RequireMFAForAdmins: true}))
	}
	rationale := "ok"
	if in.Rationale != nil {
		rationale = *in.Rationale
	}
	before := dbChecksum(t, w.Env)
	var err error
	action := domain.ActDisputeResolved
	switch in.Command {
	case "resolve":
		req := service.ResolveInput{DisputeID: d.ID, Outcome: domain.DisputeOutcome(in.Outcome), Amount: in.Amount, Rationale: rationale, IdempotencyKey: w.Key()}
		if in.WaiveReason != nil {
			req.WaiveResponse, req.WaiveReason = true, *in.WaiveReason
		}
		_, err = svc.ResolveDispute(w.Ctx, actor, net, req)
	case "rereview":
		action = domain.ActDisputeReReviewDecide
		_, err = svc.DecideReReview(w.Ctx, actor, net, service.ReReviewDecideInput{DisputeID: d.ID, Outcome: in.Outcome, Amount: in.Amount, Rationale: rationale, IdempotencyKey: w.Key()})
	default:
		t.Fatalf("unknown command %q", in.Command)
	}
	if v.Expected.Result != "allowed" {
		if string(domain.CodeOf(err)) != v.Expected.Result {
			t.Fatalf("got %v, want %s", err, v.Expected.Result)
		}
		if dbChecksum(t, w.Env) != before {
			t.Fatal("refused decision changed stored state")
		}
		return
	}
	noErr(t, err)
	if reversal := w.txStatus(tx.ID).ReversedTotal - (original - in.Remaining); reversal != v.Expected.Reversal {
		t.Fatalf("reversal %d, want %d", reversal, v.Expected.Reversal)
	}
	ev := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, net, service.AuditQuery{Action: action, TargetID: d.ID}))
	if len(ev) != 1 || ev[0].ActorID != member.ID || strings.Contains(ev[0].Reason, "response waived:") != v.Expected.Waived {
		t.Fatal("decision audit count, actor or waiver mismatch")
	}
}
