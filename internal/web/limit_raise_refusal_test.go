package web

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-011 option B.1 (accepted 2026-12-03): an administrator's limit raise
// above the dual-control threshold is refused, and the form says in plain
// words that the platform operator makes it, without the command name.
func TestLimitRaiseRefusalNamesOperator(t *testing.T) {
	w := newWorld(t)
	env := w.env
	if err := env.Svc.AssignRole(env.Ctx, domain.SystemActor("fixture"), w.net.ID, w.bobM.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	pol := w.net.Policy
	pol.DualControlThreshold = 1000
	testutil.Must(env.Svc.UpdatePolicy(env.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "dual control", IdempotencyKey: env.Key()}))
	raised := pol.DefaultCreditLimit + 5000
	err := env.Svc.SetCreditLimit(env.Ctx, w.admin, w.net.ID, service.SetLimitInput{
		MemberID: w.aliceM.ID, Limit: &raised, Reason: "large raise"})
	if domain.CodeOf(err) != domain.CodeApprovalRequired {
		t.Fatalf("large raise: %v", err)
	}
	sum, fields, ok := refusalRC(w).refuse(err)
	if !ok || len(fields) != 0 || !strings.Contains(sum, "platform operator") || strings.Contains(sum, "circula") {
		t.Fatalf("refusal = %q %v %v", sum, fields, ok)
	}
}
