package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-011 owner decision, accepted 2026-12-03: options C, A.1 and B.1.

func (d *dcWorld) direct(by domain.Actor, m *domain.Member, amt int64, dir service.AdjustDirection) (*domain.Transaction, error) {
	return d.Svc.CreateAdjustment(d.Ctx, by, d.net.ID, service.AdjustInput{MemberID: m.ID, Amount: amt, Direction: dir,
		Reason: "correction", IdempotencyKey: d.Key()})
}

func wantApproval(t *testing.T, err error, mention string) {
	t.Helper()
	if domain.CodeOf(err) != domain.CodeApprovalRequired || !strings.Contains(err.Error(), mention) {
		t.Fatalf("want approval-required naming %q, got %v", mention, err)
	}
}

// Option C: splitting a large adjustment into pieces at or under the threshold
// is stopped once one administrator's 24-hour total would exceed it. The
// request flow then routes the piece to a second administrator.
func TestRollingCapBlocksSplitAdjustments(t *testing.T) {
	d := newDC(t)
	for _, amt := range []int64{600, 400} { // 1000 in all: at the cap, not over it
		tu.Must(d.direct(d.admin, d.aM, amt, service.AdjustCredit))
	}
	_, err := d.direct(d.admin, d.aM, 1, service.AdjustCredit)
	wantApproval(t, err, "24 hours")
	r := tu.Must(d.request(d.admin, d.aM, 1, service.AdjustCredit))
	if r.Pending == nil || r.Tx != nil {
		t.Fatalf("over-the-cap request was not routed to approval: %+v", r)
	}
	if got := d.balance(d.a).Balance; got != 1000 {
		t.Fatalf("balance = %d after a refused piece", got)
	}
	// An approved posting counts for neither administrator, and the cap is per administrator.
	tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, r.Pending.ID))
	tu.Must(d.direct(d.admin2, d.aM, 1000, service.AdjustCredit))
}

// Option C: debits and credits both count by absolute amount; nothing nets out.
func TestRollingCapCountsDebitsAndCredits(t *testing.T) {
	d := newDC(t)
	tu.Must(d.direct(d.admin, d.aM, 600, service.AdjustCredit))
	_, err := d.direct(d.admin, d.aM, 500, service.AdjustDebit) // nets to +100 but moves 1100
	wantApproval(t, err, "24 hours")
}

// Option C: the window is the last 24 hours by the service clock. A posting
// counts until exactly 24 hours after it.
func TestRollingCapWindowBoundary(t *testing.T) {
	d := newDC(t)
	tu.Must(d.direct(d.admin, d.aM, 1000, service.AdjustCredit))
	d.Clock.Advance(24*time.Hour - time.Millisecond) // just inside
	_, err := d.direct(d.admin, d.aM, 1, service.AdjustCredit)
	wantApproval(t, err, "24 hours")
	d.Clock.Advance(time.Millisecond) // just outside
	tu.Must(d.direct(d.admin, d.aM, 1000, service.AdjustCredit))
}

// Options C and A.1: a reversal of an adjustment within the threshold is
// allowed, counts toward the administrator's total and is checked against it.
// Reversals of trades are not adjustments and neither count nor are checked.
func TestRollingCapCountsAdjustmentReversals(t *testing.T) {
	d := newDC(t)
	adj := tu.Must(d.direct(d.admin, d.aM, 600, service.AdjustCredit))
	tu.Must(d.reverse(d.admin, adj.ID, 300, "partly wrong")) // 900
	_, err := d.direct(d.admin, d.aM, 101, service.AdjustCredit)
	wantApproval(t, err, "24 hours")
	tu.Must(d.direct(d.admin, d.aM, 100, service.AdjustCredit)) // exactly 1000
	_, err = d.reverse(d.admin, adj.ID, 1, "over the cap")
	wantApproval(t, err, "opposite adjustment")
	trade := d.Trade(d.net.ID, d.b, d.a, d.bM, d.aM, 500)
	tu.Must(d.reverse(d.admin, trade.ID, 500, "fraudulent trade"))
}

// Option A.1: reversing more than the threshold of an adjustment needs a
// second administrator (post the opposite adjustment as a request); at the
// threshold it is allowed.
func TestLargeAdjustmentReversalNeedsSecondAdmin(t *testing.T) {
	d := newDC(t)
	posted := tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, d.pending(5000).ID))
	for _, amt := range []int64{0, 5000, 1001} { // 0 is the full remaining amount
		_, err := d.reverse(d.admin2, posted.ID, amt, "wrong member")
		wantApproval(t, err, "opposite adjustment")
	}
	if got := d.balance(d.a).Balance; got != 5000 {
		t.Fatalf("refused reversals moved value: %d", got)
	}
	tu.Must(d.reverse(d.admin2, posted.ID, 1000, "partly wrong"))
	if r := tu.Must(d.request(d.admin2, d.aM, 4000, service.AdjustDebit)); r.Pending == nil {
		t.Fatal("the opposite adjustment did not go to a second administrator")
	}
}

// Option B.1: an administrator cannot raise a member's limit, the default
// limit or the sign-up grant by more than the threshold in one step. Raising
// by exactly the threshold and lowering are allowed.
func TestLargeLimitRaiseRefusedForAdministrators(t *testing.T) {
	d := newDC(t) // default credit limit 100000, threshold 1000
	set := func(by domain.Actor, v *int64) error {
		return d.Svc.SetCreditLimit(d.Ctx, by, d.net.ID, service.SetLimitInput{MemberID: d.aM.ID, Limit: v, Reason: "limit review"})
	}
	lim := func(v int64) *int64 { return &v }
	wantApproval(t, set(d.admin, lim(101001)), "circula credit-limit")
	_, err := d.Svc.SetCreditLimitView(d.Ctx, d.admin2, d.net.ID, service.SetLimitInput{MemberID: d.aM.ID, Limit: lim(101001), Reason: "limit review"})
	wantApproval(t, err, "circula credit-limit")
	tu.Must(0, set(d.admin, lim(101000)))
	tu.Must(0, set(d.admin, lim(1000))) // lowering is never capped
	wantApproval(t, set(d.admin2, lim(2001)), "circula credit-limit")
	// Removing the override restores the default, a raise of 99000.
	wantApproval(t, set(d.admin, nil), "circula credit-limit")
	if got := d.balance(d.a).CreditLimit; got != 1000 {
		t.Fatalf("credit limit = %d after refused raises", got)
	}

	n := tu.Must(d.Svc.GetNetwork(d.Ctx, d.admin, d.net.ID))
	change := func(mod func(*domain.Policy)) error {
		pol := n.Policy
		mod(&pol)
		_, err := d.Svc.UpdatePolicy(d.Ctx, d.admin, d.net.ID, service.PolicyChange{Policy: pol, Reason: "limits", IdempotencyKey: d.Key()})
		return err
	}
	wantApproval(t, change(func(p *domain.Policy) { p.DefaultCreditLimit += 1001 }), "circula network-limits")
	wantApproval(t, change(func(p *domain.Policy) { p.SignupGrant += 1001 }), "circula network-limits")
	tu.Must(0, change(func(p *domain.Policy) { p.DefaultCreditLimit += 1000 }))
}

// D6: with one administrator none of the running-total rules apply. A
// threshold cannot be set with one administrator, so the second one leaves.
func TestRunningTotalsNeedTwoAdministrators(t *testing.T) {
	d := newDC(t)
	tu.Must(0, d.Svc.RevokeRole(d.Ctx, sys, d.net.ID, d.admin2M.ID, domain.RoleAdmin))
	if th := tu.Must(d.Svc.GetNetwork(d.Ctx, d.admin, d.net.ID)).Policy.DualControlThreshold; th != 1000 {
		t.Fatalf("threshold = %d; the case needs it still set", th)
	}
	var first *domain.Transaction
	for range 3 {
		tx := tu.Must(d.direct(d.admin, d.aM, 1000, service.AdjustCredit))
		if first == nil {
			first = tx
		}
	}
	tu.Must(d.reverse(d.admin, first.ID, 1000, "duplicate"))
	raised := int64(150000)
	tu.Must(0, d.Svc.SetCreditLimit(d.Ctx, d.admin, d.net.ID, service.SetLimitInput{MemberID: d.aM.ID, Limit: &raised, Reason: "limit review"}))
	pol := tu.Must(d.Svc.GetNetwork(d.Ctx, d.admin, d.net.ID)).Policy
	pol.DefaultCreditLimit += 50000
	tu.Must(d.Svc.UpdatePolicy(d.Ctx, d.admin, d.net.ID, service.PolicyChange{Policy: pol, Reason: "limits", IdempotencyKey: d.Key()}))
}

// Option B.1: the operator commands make the raises administrators cannot,
// only inside a live break-glass session, with a reason, audited at platform
// and network scope; the member is told (SEC-012).
func TestOperatorLimitCommandsNeedBreakGlass(t *testing.T) {
	d := newDC(t)
	op := domain.SystemActor("test-operator")
	member := service.OperatorCreditLimitInput{Network: "demo", Login: "ana@example.org", Limit: 500000, Reason: "ticket 12: approved raise"}
	def, grant := int64(600000), int64(5000)
	network := service.OperatorNetworkLimitsInput{Network: "demo", DefaultCreditLimit: &def, SignupGrant: &grant, Reason: "ticket 13"}
	wantCode(t, d.Svc.OperatorSetCreditLimit(d.Ctx, op, member), domain.ErrForbidden)
	wantCode(t, d.Svc.OperatorSetNetworkLimits(d.Ctx, op, network), domain.ErrForbidden)
	b := d.openBG(time.Hour)
	wantCode(t, d.Svc.OperatorSetCreditLimit(d.Ctx, d.admin, member), domain.ErrForbidden) // not the operator
	noReason := member
	noReason.Reason = " "
	wantCode(t, d.Svc.OperatorSetCreditLimit(d.Ctx, op, noReason), domain.ErrValidation)

	tu.Must(0, d.Svc.OperatorSetCreditLimit(d.Ctx, op, member))
	if got := d.balance(d.a).CreditLimit; got != 500000 {
		t.Fatalf("credit limit = %d", got)
	}
	if got := notificationBodies(t, d.world, d.a, service.NotifAdminLimit); len(got) != 1 || !strings.HasPrefix(got[0], "The platform operator") {
		t.Fatalf("member notices: %v", got)
	}
	tu.Must(0, d.Svc.OperatorSetNetworkLimits(d.Ctx, op, network))
	pol := tu.Must(d.Svc.GetNetwork(d.Ctx, d.admin, d.net.ID)).Policy
	if pol.DefaultCreditLimit != def || pol.SignupGrant != grant {
		t.Fatalf("policy = %+v", pol)
	}
	for _, scope := range []string{"", d.net.ID} {
		acts := d.auditActions(scope)
		if countStr(acts, domain.ActLimitChanged) != 1 || countStr(acts, domain.ActPolicyChanged) < 1 {
			t.Errorf("scope %q audit: %v", scope, acts)
		}
	}
	lower := int64(1)
	wantCode(t, d.Svc.OperatorSetNetworkLimits(d.Ctx, op, service.OperatorNetworkLimitsInput{Network: "demo",
		DefaultCreditLimit: &lower, Reason: "ticket 14"}), domain.ErrValidation)
	tu.Must(d.Svc.CloseBreakGlass(d.Ctx, sys, b.ID, "done"))
	wantCode(t, d.Svc.OperatorSetCreditLimit(d.Ctx, op, member), domain.ErrForbidden)
}
