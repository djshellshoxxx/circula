package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// bgCarol makes carol an administrator through break-glass only, in a network
// with dual control on (newDC: two lasting administrators, threshold 1000).
func bgCarol(t *testing.T) (*dcWorld, domain.Actor, *domain.Member) {
	t.Helper()
	d := newDC(t)
	carol, carolM := d.Member(d.admin, d.net, "carol@example.org")
	d.openBG(time.Hour)
	tu.Must(d.Svc.GrantBreakGlassAdmin(d.Ctx, sys, service.GrantBreakGlassInput{
		Network: d.net.ID, Login: "carol@example.org", Reason: "Temporary recovery access"}))
	return d, carol, carolM
}

// A3-F02, DEC-014 (accepted 2026-12-03): break-glass authority may read and
// stabilise only. Every value-moving or credential path refuses it. The list
// matches the guarded-path table in docs/specs/addenda/SEC-013.md.
func TestBreakGlassAdminRefusedOnValueAndCredentialPaths(t *testing.T) {
	d, carol, _ := bgCarol(t)
	pa := d.pending(5000) // proposed by the founder, waiting for a second administrator
	trade := d.Trade(d.net.ID, d.a, d.b, d.aM, d.bM, 300)
	dispute := tu.Must(d.open(d.a, trade.ID))
	limit := int64(200000)
	adjust := service.AdjustInput{MemberID: d.aM.ID, Amount: 10, Direction: service.AdjustCredit, Reason: "support session"}
	paths := map[string]func() error{
		"CreateAdjustment": func() error {
			adjust.IdempotencyKey = d.Key()
			_, err := d.Svc.CreateAdjustment(d.Ctx, carol, d.net.ID, adjust)
			return err
		},
		"CreateAdjustmentRequest": func() error {
			adjust.IdempotencyKey = d.Key()
			_, err := d.Svc.CreateAdjustmentRequest(d.Ctx, carol, d.net.ID, adjust)
			return err
		},
		"ApproveAdjustment": func() error {
			_, err := d.Svc.ApproveAdjustment(d.Ctx, carol, d.net.ID, pa.ID)
			return err
		},
		"RejectAdjustment": func() error {
			_, err := d.Svc.RejectAdjustment(d.Ctx, carol, d.net.ID, pa.ID)
			return err
		},
		"SetCreditLimit": func() error {
			return d.Svc.SetCreditLimit(d.Ctx, carol, d.net.ID, service.SetLimitInput{MemberID: d.aM.ID, Limit: &limit, Reason: "support session"})
		},
		"SetCreditLimitView": func() error {
			_, err := d.Svc.SetCreditLimitView(d.Ctx, carol, d.net.ID, service.SetLimitInput{MemberID: d.aM.ID, Limit: &limit, Reason: "support session"})
			return err
		},
		"ReverseTransaction": func() error {
			_, err := d.reverse(carol, trade.ID, 100, "support session")
			return err
		},
		"ResolveDispute": func() error {
			_, err := d.resolve(carol, dispute.ID, domain.OutcomeUpheld, 0, "support session")
			return err
		},
		"RetryDisputePosting": func() error {
			_, err := d.Svc.RetryDisputePosting(d.Ctx, carol, d.net.ID, dispute.ID)
			return err
		},
		"DecideReReview": func() error {
			_, err := d.Svc.DecideReReview(d.Ctx, carol, d.net.ID, service.ReReviewDecideInput{DisputeID: dispute.ID,
				Outcome: "upheld", Rationale: "support session", IdempotencyKey: d.Key()})
			return err
		},
		"CreateInvitation": func() error {
			_, _, err := d.Svc.CreateInvitation(d.Ctx, carol, d.net.ID, service.InviteInput{})
			return err
		},
		"DecideMembership": func() error {
			_, err := d.Svc.DecideMembership(d.Ctx, carol, d.net.ID, service.MembershipUpdate{MemberID: d.bM.ID, Reason: "support session"}, true)
			return err
		},
		"AdminResetPassword": func() error {
			_, err := d.Svc.AdminResetPassword(d.Ctx, carol, d.net.ID, d.bM.ID, "support session")
			return err
		},
	}
	for name, call := range paths {
		t.Run(name, func(t *testing.T) {
			err := call()
			wantCode(t, err, domain.ErrForbidden)
			if !strings.Contains(err.Error(), "break-glass") {
				t.Fatalf("refusal does not name break-glass: %v", err)
			}
		})
	}
	if decidable := tu.Must(d.Svc.DecidableAdjustments(d.Ctx, carol, d.net.ID, []string{pa.ID})); decidable[pa.ID] {
		t.Error("a break-glass administrator was offered a dual-control decision")
	}
	if d.balance(d.a).Balance != -300 || d.balance(d.b).Balance != 300 {
		t.Fatal("a refused break-glass call moved value")
	}
	if got := tu.Must(d.Svc.GetPendingAdjustment(d.Ctx, d.admin, d.net.ID, pa.ID)); got.Status != domain.PendingOpen {
		t.Fatalf("refused decision changed the request: %s", got.Status)
	}
	// Control: a lasting administrator still decides it.
	tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, pa.ID))
}

// DEC-014: stabilising actions stay open to break-glass authority: reads,
// reinstating a member, announcements, taking up a dispute for review. A
// lasting reviewer role is not taken away by a break-glass admin grant.
func TestBreakGlassAdminMayStabilise(t *testing.T) {
	d, carol, carolM := bgCarol(t)
	tu.Must(d.Svc.AdminListMembers(d.Ctx, carol, d.net.ID, nil, service.Page{}))
	tu.Must(0, d.Svc.SuspendMember(d.Ctx, d.admin, d.net.ID, d.bM.ID, "under review"))
	tu.Must(0, d.Svc.RestoreMember(d.Ctx, carol, d.net.ID, d.bM.ID, "cleared"))
	tu.Must(d.Svc.CreateAnnouncement(d.Ctx, carol, d.net.ID, service.AnnouncementInput{Title: "Maintenance", Body: "Back soon",
		IdempotencyKey: d.Key()}))
	trade := d.Trade(d.net.ID, d.a, d.b, d.aM, d.bM, 300)
	dispute := tu.Must(d.open(d.a, trade.ID))
	tu.Must(d.Svc.StartDisputeReview(d.Ctx, carol, d.net.ID, dispute.ID))
	tu.Must(0, d.Svc.AssignRole(d.Ctx, d.admin, d.net.ID, carolM.ID, domain.RoleReviewer))
	tu.Must(d.resolve(carol, dispute.ID, domain.OutcomeDismissed, 0, "delivered"))
}

// DEC-014 (b): a session names a second operator who is not the operator.
func TestBreakGlassSecondOperatorRequiredAndDistinct(t *testing.T) {
	w := newWorld(t, nil)
	for _, second := range []string{"", "   ", " olga ", "OLGA"} {
		_, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{Network: "demo", Operator: "Olga",
			SecondOperator: second, Reason: "ticket 42", TTL: time.Hour})
		wantCode(t, err, domain.ErrValidation)
	}
	if n := len(tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{}))); n != 0 {
		t.Fatalf("refused opens left %d sessions", n)
	}
	b := w.openBG(time.Hour)
	if b.SecondOperator != "Sam Second" {
		t.Errorf("returned session second operator = %q", b.SecondOperator)
	}
	listed := tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{}))
	if len(listed) != 1 || listed[0].SecondOperator != "Sam Second" {
		t.Fatalf("operator listing: %+v", listed)
	}
}

// DEC-014 (c): every active administrator of the network, and nobody else, is
// told in the inbox when a session opens and when it closes or expires.
func TestBreakGlassNoticesToAdministrators(t *testing.T) {
	for _, ending := range []string{"closed", "expired"} {
		t.Run(ending, func(t *testing.T) {
			d := newDC(t)
			b := d.openBG(time.Hour)
			for _, admin := range []domain.Actor{d.admin, d.admin2} {
				got := notificationBodies(t, d.world, admin, service.NotifBreakGlassOpened)
				if len(got) != 1 {
					t.Fatalf("open notices: %v", got)
				}
				for _, want := range []string{"Olga", "Sam Second", "ticket 42: repair", "expires"} {
					if !strings.Contains(got[0], want) {
						t.Errorf("open notice %q lacks %q", got[0], want)
					}
				}
			}
			want := "(expired)"
			if ending == "closed" {
				tu.Must(d.Svc.CloseBreakGlass(d.Ctx, sys, b.ID, "repair finished"))
				want = "repair finished"
			} else {
				d.Clock.Advance(time.Hour)
				if n := tu.Must(d.Svc.ExpireBreakGlass(d.Ctx, sys)); n != 1 {
					t.Fatalf("expired %d sessions", n)
				}
			}
			for _, admin := range []domain.Actor{d.admin, d.admin2} {
				got := notificationBodies(t, d.world, admin, service.NotifBreakGlassClosed)
				if len(got) != 1 || !strings.Contains(got[0], want) || !strings.Contains(got[0], "Sam Second") {
					t.Fatalf("%s notices: %v", ending, got)
				}
			}
			for _, kind := range []string{service.NotifBreakGlassOpened, service.NotifBreakGlassClosed} {
				if got := notificationBodies(t, d.world, d.a, kind); len(got) != 0 {
					t.Errorf("a plain member received %s: %v", kind, got)
				}
			}
		})
	}
}

// A3-04 (DEC-014 d): the operator resets an administrator's password only
// while EVERY network they administer has a live session; it fails closed.
// A person who administers nothing needs no session.
func TestOperatorResetPasswordNeedsSessionPerAdminNetwork(t *testing.T) {
	w := newWorld(t, nil)
	other, _ := w.Network(w.admin, "other", nil)
	reset := func(login string) error {
		_, err := w.Svc.OperatorResetPassword(w.Ctx, domain.SystemActor("test-operator"), login, "ticket 7: lost password")
		return err
	}
	err := reset("admin@example.org")
	wantCode(t, err, domain.ErrForbidden)
	w.openBG(time.Hour) // demo only
	err = reset("admin@example.org")
	wantCode(t, err, domain.ErrForbidden)
	if !strings.Contains(err.Error(), "other") {
		t.Errorf("refusal does not name the network without a session: %v", err)
	}
	tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{Network: other.ID, Operator: "Olga",
		SecondOperator: "Sam Second", Reason: "ticket 7", TTL: time.Hour}))
	if err := reset("admin@example.org"); err != nil {
		t.Fatalf("reset with a session for every administered network: %v", err)
	}
	if err := reset("ana@example.org"); err != nil {
		t.Fatalf("reset of a plain member: %v", err)
	}
	// An expired session no longer counts.
	w.Clock.Advance(time.Hour)
	wantCode(t, reset("admin@example.org"), domain.ErrForbidden)
}

// A3-04 (DEC-014 d): the operator's threshold change needs a live session.
func TestOperatorSetDualControlNeedsSession(t *testing.T) {
	w := newWorld(t, nil)
	set := func(v int64) error {
		return w.Svc.OperatorSetDualControl(w.Ctx, domain.SystemActor("test-operator"), "demo", v, "ticket 8")
	}
	wantCode(t, set(1000), domain.ErrForbidden)
	w.openBG(time.Hour)
	tu.Must(0, set(1000))
	if got := tu.Must(w.Svc.GetNetwork(w.Ctx, w.admin, w.net.ID)).Policy.DualControlThreshold; got != 1000 {
		t.Fatalf("threshold = %d", got)
	}
	w.Clock.Advance(time.Hour)
	wantCode(t, set(2000), domain.ErrForbidden)
}

// DEC-014 (d): migrate is not gated but leaves a platform-scope record.
func TestRecordMigrationAuditsAtPlatformScope(t *testing.T) {
	w := newWorld(t, nil)
	wantCode(t, w.Svc.RecordMigration(w.Ctx, w.admin, 25, 26), domain.ErrForbidden)
	tu.Must(0, w.Svc.RecordMigration(w.Ctx, domain.SystemActor("migrate"), 25, 26))
	if got := countStr(w.auditActions(""), service.ActDatabaseMigrated); got != 1 {
		t.Fatalf("platform migrate events = %d", got)
	}
	if got := countStr(w.auditActions(w.net.ID), service.ActDatabaseMigrated); got != 0 {
		t.Fatalf("network migrate events = %d", got)
	}
}
