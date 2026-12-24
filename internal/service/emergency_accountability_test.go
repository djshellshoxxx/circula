package service_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func TestEmergencyBreakGlass120mCapAndHistoricalUpgrade(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade.db")
	st, err := store.OpenAtVersion(ctx, dbPath, 34)
	if err != nil {
		t.Fatal(err)
	}
	// Seed minimal network + historical 4-hour session (14,400,000 ms) from pre-0037 schema.
	if _, err := st.DB().Exec(`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('n1','Hist','hist','active',0,1000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at) VALUES ('old-4h','n1','Olga','legacy',1000,14401000)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Upgrade to latest schema (includes 0037_emergency_accountability.sql).
	st, err = store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	// Historical 4h row remains intact.
	var span int64
	if err := st.DB().QueryRow(`SELECT expires_at - opened_at FROM break_glass_sessions WHERE id = 'old-4h'`).Scan(&span); err != nil {
		t.Fatalf("historical row lost: %v", err)
	}
	if span != 14400000 {
		t.Fatalf("historical row span = %d, want 14400000", span)
	}

	// New insert exceeding 120 minutes is rejected by the BEFORE INSERT trigger.
	if _, err := st.DB().Exec(`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at) VALUES ('new-bad','n1','Olga','too long',2000,7202001)`); err == nil {
		t.Fatal("trigger allowed new session longer than 120 minutes")
	}
	// Exact 120-minute insert succeeds.
	if _, err := st.DB().Exec(`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at) VALUES ('new-ok','n1','Olga','exact max',2000,7202000)`); err != nil {
		t.Fatalf("trigger rejected exact 120-minute session: %v", err)
	}
}

func TestEmergencyNotificationDelayLimitsAndDelivery(t *testing.T) {
	t.Run("validation bounds", func(t *testing.T) {
		w := newWorld(t, nil)
		badCases := []struct {
			name  string
			delay time.Duration
			cond  string
		}{
			{"negative delay", -time.Minute, ""},
			{"over 24h without condition", 24*time.Hour + time.Millisecond, ""},
			{"72h without condition", 72 * time.Hour, ""},
			{"over 72h with condition", 72*time.Hour + time.Millisecond, "legal_hold"},
			{"bad control char in condition", 30 * time.Hour, "legal\x00hold"},
		}
		for _, tc := range badCases {
			_, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
				Network: "demo", Operator: "Olga", SecondOperator: "Sam Second",
				Reason: "ticket 90", NotifyDelay: tc.delay, NotifyDelayCondition: tc.cond,
			})
			wantCode(t, err, domain.ErrValidation)
		}
		if got := len(tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{}))); got != 0 {
			t.Fatalf("refused deferred opens created %d sessions", got)
		}
	})

	t.Run("immediate default unchanged", func(t *testing.T) {
		w := newWorld(t, nil)
		w.openBG(time.Hour)
		if got := notificationBodies(t, w, w.admin, service.NotifBreakGlassOpened); len(got) != 1 {
			t.Fatalf("immediate open notices = %v, want 1", got)
		}
		if n := count(t, w.Env, `SELECT COUNT(*) FROM break_glass_notifications`); n != 0 {
			t.Fatalf("immediate open created %d deferred notification rows", n)
		}
	})

	t.Run("24h delay schedules, defers closed notice, and delivers at deadline", func(t *testing.T) {
		w := newWorld(t, nil)
		b := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second",
			Reason: "ticket 91", TTL: time.Hour, NotifyDelay: 24 * time.Hour,
		}))
		// No admin inbox notice yet, and no network-scope deferral leak.
		if got := notificationBodies(t, w, w.admin, service.NotifBreakGlassOpened); len(got) != 0 {
			t.Fatalf("deferred open notice delivered early: %v", got)
		}
		if got := countStr(w.auditActions(""), domain.ActBreakGlassNoticeDeferred); got != 1 {
			t.Fatalf("platform notice_deferred events = %d, want 1", got)
		}
		if got := countStr(w.auditActions(w.net.ID), domain.ActBreakGlassNoticeDeferred); got != 0 {
			t.Fatalf("notice_deferred leaked into network scope: %d", got)
		}

		// Close before deadline: closed notice must also be deferred to the same scheduled_for.
		tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "done early"))
		if got := notificationBodies(t, w, w.admin, service.NotifBreakGlassClosed); len(got) != 0 {
			t.Fatalf("closed notice bypassed active open-notice deferral: %v", got)
		}
		if n := count(t, w.Env, `SELECT COUNT(*) FROM break_glass_notifications WHERE session_id = ? AND delivered_at IS NULL`, b.ID); n != 2 {
			t.Fatalf("pending deferred notices = %d, want 2", n)
		}

		// Non-system actor cannot run delivery.
		wantCode(t, func() error {
			_, err := w.Svc.DeliverDueBreakGlassNotices(w.Ctx, w.admin)
			return err
		}(), domain.ErrForbidden)

		// One millisecond before 24h: nothing delivered.
		w.Clock.Advance(24*time.Hour - time.Millisecond)
		if n := tu.Must(w.Svc.DeliverDueBreakGlassNotices(w.Ctx, sys)); n != 0 {
			t.Fatalf("delivered %d notices early", n)
		}

		// Exactly at 24h: both opened and closed notices delivered and audited at both scopes.
		w.Clock.Advance(time.Millisecond)
		if n := tu.Must(w.Svc.DeliverDueBreakGlassNotices(w.Ctx, sys)); n != 2 {
			t.Fatalf("delivered %d notices at deadline, want 2", n)
		}
		if n := tu.Must(w.Svc.DeliverDueBreakGlassNotices(w.Ctx, sys)); n != 0 {
			t.Fatalf("idempotent re-delivery delivered %d notices", n)
		}
		if got := notificationBodies(t, w, w.admin, service.NotifBreakGlassOpened); len(got) != 1 {
			t.Fatalf("opened notices after delivery = %d, want 1", len(got))
		}
		if got := notificationBodies(t, w, w.admin, service.NotifBreakGlassClosed); len(got) != 1 {
			t.Fatalf("closed notices after delivery = %d, want 1", len(got))
		}
		if got := countStr(w.auditActions(""), domain.ActBreakGlassNoticeDelivered); got != 2 {
			t.Fatalf("platform notice_delivered events = %d, want 2", got)
		}
		if got := countStr(w.auditActions(w.net.ID), domain.ActBreakGlassNoticeDelivered); got != 2 {
			t.Fatalf("network notice_delivered events = %d, want 2", got)
		}
	})

	t.Run("72h delay with approved condition and DB triggers", func(t *testing.T) {
		w := newWorld(t, nil)
		b := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second",
			Reason: "ticket 92", TTL: time.Hour,
			NotifyDelay: 72 * time.Hour, NotifyDelayCondition: "legal_hold",
		}))
		// DB checks: >24h without condition rejected, >72h rejected, delete rejected.
		if _, err := w.Store.DB().Exec(`INSERT INTO break_glass_notifications(id,session_id,network_id,event_kind,scheduled_for,delay_condition,created_at)
			VALUES ('bad1',?,?,'opened',86400001,'',0)`, b.ID, w.net.ID); err == nil {
			t.Error("DB allowed >24h notice delay without condition")
		}
		if _, err := w.Store.DB().Exec(`INSERT INTO break_glass_notifications(id,session_id,network_id,event_kind,scheduled_for,delay_condition,created_at)
			VALUES ('bad2',?,?,'opened',259200001,'legal_hold',0)`, b.ID, w.net.ID); err == nil {
			t.Error("DB allowed >72h notice delay with condition")
		}
		if _, err := w.Store.DB().Exec(`DELETE FROM break_glass_notifications`); err == nil {
			t.Error("DB allowed deleting deferred notification")
		}
		w.Clock.Advance(72*time.Hour - time.Millisecond)
		if n := tu.Must(w.Svc.ExpireBreakGlass(w.Ctx, sys)); n != 1 {
			t.Fatalf("expired %d sessions, want 1", n)
		}
		if n := tu.Must(w.Svc.DeliverDueBreakGlassNotices(w.Ctx, sys)); n != 0 {
			t.Fatalf("delivered %d notices before 72h", n)
		}
		w.Clock.Advance(time.Millisecond)
		if n := tu.Must(w.Svc.DeliverDueBreakGlassNotices(w.Ctx, sys)); n != 2 {
			// 1 deferred opened + 1 deferred closed (from expiry while opened notice was pending)
			t.Fatalf("delivered %d notices at 72h, want 2", n)
		}
		// Once delivered, cannot update again.
		if _, err := w.Store.DB().Exec(`UPDATE break_glass_notifications SET delivered_at = delivered_at + 1000`); err == nil {
			t.Error("DB allowed updating an already delivered notification")
		}
	})
}

func TestEmergencyAccountabilityReportAndIndependentReviews(t *testing.T) {
	d := newDC(t)
	boss := d.Person("boss@example.org")
	other, _ := d.Network(boss, "other", nil)
	carol, _ := d.Member(d.admin, d.net, "carol@example.org")

	b := d.openBG(time.Hour)
	tu.Must(d.Svc.GrantBreakGlassAdmin(d.Ctx, sys, service.GrantBreakGlassInput{
		Network: d.net.ID, Login: "carol@example.org", Reason: "emergency read",
	}))

	// Cannot submit report or review while session is still open.
	_, err := d.Svc.SubmitBreakGlassReport(d.Ctx, sys, service.BreakGlassReportInput{
		SessionID: b.ID, AuthorOperator: "Olga", ActionsSummary: "checked balances",
		DataAccessedSummary: "accounts metadata", RemediationStatus: domain.RemediationResolved,
	})
	wantCode(t, err, domain.ErrInvalidState)
	_, err = d.Svc.ReviewBreakGlassSession(d.Ctx, sys, service.BreakGlassReviewInput{
		SessionID: b.ID, ReviewerOperator: "Ravi", Outcome: domain.ReviewOutcomeEscalationRequired, Findings: "premature",
	})
	wantCode(t, err, domain.ErrInvalidState)

	// Network admin cannot review while open either.
	_, err = d.Svc.RecordAdminBreakGlassReview(d.Ctx, d.admin, d.net.ID, service.AdminBreakGlassReviewInput{
		SessionID: b.ID, Outcome: domain.ReviewOutcomeCompliant, Findings: "still open",
	})
	wantCode(t, err, domain.ErrInvalidState)

	// Close session; test overdue boundary (23h59m59s not overdue, 24h overdue).
	tu.Must(d.Svc.CloseBreakGlass(d.Ctx, sys, b.ID, "finished"))
	d.Clock.Advance(24*time.Hour - time.Second)
	items := tu.Must(d.Svc.ListBreakGlassAccountability(d.Ctx, d.admin, d.net.ID, service.Page{}))
	if len(items) != 1 || items[0].Overdue || items[0].ReportDueAt == nil {
		t.Fatalf("at 23h59m59s: %+v", items)
	}
	d.Clock.Advance(time.Second)
	items = tu.Must(d.Svc.ListBreakGlassAccountability(d.Ctx, d.admin, d.net.ID, service.Page{}))
	if len(items) != 1 || !items[0].Overdue {
		t.Fatalf("at 24h without report expected overdue=true: %+v", items)
	}

	// Cross-tenant admin, plain member, and System actor refused on admin view.
	_, err = d.Svc.ListBreakGlassAccountability(d.Ctx, boss, d.net.ID, service.Page{})
	wantCode(t, err, domain.ErrNotFound)
	_, err = d.Svc.ListBreakGlassAccountability(d.Ctx, d.a, d.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)
	_, err = d.Svc.ListBreakGlassAccountability(d.Ctx, sys, d.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)

	// Without report, only escalation_required operator review is allowed.
	_, err = d.Svc.ReviewBreakGlassSession(d.Ctx, sys, service.BreakGlassReviewInput{
		SessionID: b.ID, ReviewerOperator: "Ravi", Outcome: domain.ReviewOutcomeCompliant, Findings: "no report yet",
	})
	wantCode(t, err, domain.ErrInvalidState)
	tu.Must(d.Svc.ReviewBreakGlassSession(d.Ctx, sys, service.BreakGlassReviewInput{
		SessionID: b.ID, ReviewerOperator: "Ravi", Outcome: domain.ReviewOutcomeEscalationRequired, Findings: "report overdue past 24h",
	}))

	// Submit report authored by a third label "Maya" to verify independence covers AuthorOperator too.
	rep := tu.Must(d.Svc.SubmitBreakGlassReport(d.Ctx, sys, service.BreakGlassReportInput{
		SessionID:           b.ID,
		AuthorOperator:      "Maya",
		ActionsSummary:      "inspected stuck ledger entry",
		DataAccessedSummary: "ledger metadata only",
		RemediationStatus:   domain.RemediationMonitoring,
		FollowUpNotes:       "watching next sweep",
	}))
	if rep.RemediationStatus != domain.RemediationMonitoring {
		t.Fatalf("remediation = %q", rep.RemediationStatus)
	}
	// Duplicate report refused with conflict.
	_, err = d.Svc.SubmitBreakGlassReport(d.Ctx, sys, service.BreakGlassReportInput{
		SessionID: b.ID, AuthorOperator: "Maya", ActionsSummary: "dup",
		DataAccessedSummary: "dup", RemediationStatus: domain.RemediationResolved,
	})
	wantCode(t, err, domain.ErrConflict)
	// Report table is strictly append-only.
	if _, err := d.Store.DB().Exec(`UPDATE break_glass_reports SET remediation_status = 'resolved' WHERE id = ?`, rep.ID); err == nil {
		t.Error("DB allowed updating break_glass_reports")
	}
	if _, err := d.Store.DB().Exec(`DELETE FROM break_glass_reports WHERE id = ?`, rep.ID); err == nil {
		t.Error("DB allowed deleting break_glass_reports")
	}

	// Admin was notified of the report.
	if got := notificationBodies(t, d.world, d.admin, service.NotifBreakGlassReport); len(got) != 1 {
		t.Fatalf("admin report notices = %v", got)
	}

	// Strict independence: Olga, Sam Second, and Maya (case/space-insensitive) MUST be refused.
	for _, same := range []string{"olga", " OLGA ", "sam second", "  Sam Second", "maya", " MAYA "} {
		_, err = d.Svc.ReviewBreakGlassSession(d.Ctx, sys, service.BreakGlassReviewInput{
			SessionID: b.ID, ReviewerOperator: same, Outcome: domain.ReviewOutcomeCompliant, Findings: "self review",
		})
		wantCode(t, err, domain.ErrForbidden)
	}

	// Independent operator review succeeds and notifies admins.
	rev := tu.Must(d.Svc.ReviewBreakGlassSession(d.Ctx, sys, service.BreakGlassReviewInput{
		SessionID: b.ID, ReviewerOperator: "Priya", Outcome: domain.ReviewOutcomeCompliant, Findings: "actions matched ticket 42",
	}))
	if got := notificationBodies(t, d.world, d.admin, service.NotifBreakGlassReviewed); len(got) != 2 {
		t.Fatalf("admin review notices = %d, want 2", len(got))
	}
	// Reviews table is strictly append-only.
	if _, err := d.Store.DB().Exec(`UPDATE break_glass_reviews SET findings = 'edited' WHERE id = ?`, rev.ID); err == nil {
		t.Error("DB allowed updating break_glass_reviews")
	}
	if _, err := d.Store.DB().Exec(`DELETE FROM break_glass_reviews WHERE id = ?`, rev.ID); err == nil {
		t.Error("DB allowed deleting break_glass_reviews")
	}

	// Open a second session to prove a break-glass-only admin cannot submit a network admin review.
	b2 := d.openBG(time.Hour)
	tu.Must(d.Svc.GrantBreakGlassAdmin(d.Ctx, sys, service.GrantBreakGlassInput{
		Network: d.net.ID, Login: "carol@example.org", Reason: "verify bgAdmin refusal",
	}))
	_, err = d.Svc.RecordAdminBreakGlassReview(d.Ctx, carol, d.net.ID, service.AdminBreakGlassReviewInput{
		SessionID: b.ID, Outcome: domain.ReviewOutcomeCompliant, Findings: "bg admin attempt",
	})
	wantCode(t, err, domain.ErrForbidden)
	tu.Must(d.Svc.CloseBreakGlass(d.Ctx, sys, b2.ID, "done"))

	// Cross-tenant admin cannot review demo's session.
	_, err = d.Svc.RecordAdminBreakGlassReview(d.Ctx, boss, other.ID, service.AdminBreakGlassReviewInput{
		SessionID: b.ID, Outcome: domain.ReviewOutcomeCompliant, Findings: "wrong network",
	})
	wantCode(t, err, domain.ErrNotFound)

	// Lasting active network admin review succeeds and audits both scopes.
	tu.Must(d.Svc.RecordAdminBreakGlassReview(d.Ctx, d.admin2, d.net.ID, service.AdminBreakGlassReviewInput{
		SessionID: b.ID, Outcome: domain.ReviewOutcomeConcernsNoted, Findings: "follow up on report timeliness",
	}))
	items = tu.Must(d.Svc.ListBreakGlassAccountability(d.Ctx, d.admin, d.net.ID, service.Page{}))
	var found *domain.BreakGlassAccountability
	for _, it := range items {
		if it.Session.ID == b.ID {
			found = it
		}
	}
	if found == nil || found.Overdue || found.Report == nil || len(found.OperatorReviews) != 2 || len(found.AdminReviews) != 1 {
		t.Fatalf("accountability view mismatch: %+v", found)
	}
	for _, act := range []string{domain.ActBreakGlassReportSubmitted, domain.ActBreakGlassReviewed, domain.ActBreakGlassAdminReviewed} {
		if countStr(d.auditActions(d.net.ID), act) == 0 || countStr(d.auditActions(""), act) == 0 {
			t.Errorf("missing %s at network or platform scope", act)
		}
	}
}

func TestEmergencyAbuseProtection(t *testing.T) {
	t.Run("rolling 24h cap, escalation, hard ceiling, and durable audit", func(t *testing.T) {
		w := newWorld(t, nil)
		for i := 0; i < 3; i++ {
			b := w.openBG(time.Hour)
			tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "done"))
		}
		// 4th session without escalation is blocked and audited.
		_, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "repeat 4",
		})
		wantCode(t, err, domain.ErrRateLimited)
		if n := countStr(w.auditActions(w.net.ID), domain.ActBreakGlassAbuseBlocked); n != 1 {
			t.Fatalf("network abuse_blocked audit = %d, want 1", n)
		}
		if n := countStr(w.auditActions(""), domain.ActBreakGlassAbuseBlocked); n != 1 {
			t.Fatalf("platform abuse_blocked audit = %d, want 1", n)
		}

		// Escalation operator matching op or second is refused and audited.
		_, err = w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "repeat 4",
			EscalationOperator: "olga", EscalationReason: "trying self escalation",
		})
		wantCode(t, err, domain.ErrRateLimited)

		// Distinct 3rd operator allows sessions 4, 5, 6 (up to hard cap 2*3 = 6).
		for i := 0; i < 3; i++ {
			b := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
				Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "escalated repeat",
				EscalationOperator: "Ravi", EscalationReason: "incident still active",
			}))
			tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "done"))
		}
		// 7th session is hard-blocked even with distinct escalation operator.
		_, err = w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "beyond hard cap",
			EscalationOperator: "Ravi", EscalationReason: "critical",
		})
		wantCode(t, err, domain.ErrRateLimited)
		if n := countStr(w.auditActions(w.net.ID), domain.ActBreakGlassAbuseBlocked); n != 3 {
			t.Fatalf("network abuse_blocked audit = %d, want 3", n)
		}
	})

	t.Run("overdue unreported session blocks new session until escalated or reported", func(t *testing.T) {
		w := newWorld(t, nil)
		b := w.openBG(time.Hour)
		tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "done"))
		w.Clock.Advance(24 * time.Hour) // now overdue without a report (outside 24h open cap)

		_, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "new incident",
		})
		wantCode(t, err, domain.ErrForbidden)
		if n := countStr(w.auditActions(w.net.ID), domain.ActBreakGlassAbuseBlocked); n != 1 {
			t.Fatalf("overdue block audit count = %d, want 1", n)
		}
		// Escalating with a prior operator is refused.
		_, err = w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Mina", SecondOperator: "Noor", Reason: "new incident",
			EscalationOperator: "Sam Second", EscalationReason: "urgent",
		})
		wantCode(t, err, domain.ErrForbidden)
		// Distinct third operator succeeds.
		b2 := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "new incident",
			EscalationOperator: "Ravi", EscalationReason: "active outage while report drafted",
		}))
		tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b2.ID, "done"))
		// Filing the overdue report clears the overdue block.
		tu.Must(w.Svc.SubmitBreakGlassReport(w.Ctx, sys, service.BreakGlassReportInput{
			SessionID: b.ID, AuthorOperator: "Olga", ActionsSummary: "repaired",
			DataAccessedSummary: "metadata", RemediationStatus: domain.RemediationResolved,
		}))
		w.openBG(time.Hour)
	})

	t.Run("configured cooldown blocks rapid reopen without distinct escalation", func(t *testing.T) {
		w := newWorldCfg(t, nil, func(c *service.Config) {
			c.BreakGlassCooldown = 30 * time.Minute
		})
		b := w.openBG(time.Hour)
		tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "done"))
		w.Clock.Advance(29*time.Minute + 59*time.Second)
		_, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{
			Network: "demo", Operator: "Olga", SecondOperator: "Sam Second", Reason: "too soon",
		})
		wantCode(t, err, domain.ErrForbidden)
		if n := countStr(w.auditActions(w.net.ID), domain.ActBreakGlassAbuseBlocked); n != 1 {
			t.Fatalf("cooldown block audit count = %d, want 1", n)
		}
		w.Clock.Advance(time.Second) // exact 30m end
		w.openBG(time.Hour)
	})
}

func TestOperatorResetMFAStarts72HourCooldown(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 100000 })
	rev, revM := w.Member(w.admin, w.net, "rev@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	enrol(t, w.Env, rev)
	id := cooldownOpenDispute(t, w)

	// Unlock alone must NOT trigger the 72-hour credential reset cooldown.
	tu.Must(w.Svc.OperatorUnlockLogin(w.Ctx, sys, "rev@example.org"))
	if at := tu.Must(func() (*time.Time, error) {
		var out *time.Time
		err := w.Store.View(w.Ctx, func(tx store.Tx) error {
			var e error
			out, e = tx.GetCredentialRecoveredAt(rev.PersonID)
			return e
		})
		return out, err
	}()); at != nil {
		t.Fatalf("OperatorUnlockLogin unexpectedly started credential cooldown: %v", at)
	}

	// OperatorResetMFA MUST start the 72-hour cooldown (AUD4-F02).
	if err := w.Svc.OperatorResetMFA(w.Ctx, sys, "rev@example.org", "lost authenticator"); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(71*time.Hour + 59*time.Minute)
	r := cooldownLogin(t, w, "rev@example.org", pw)
	if err := cooldownDecide(w, r, id); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("decision at 71h59m after MFA reset: %v, want forbidden", err)
	}
	w.Clock.Advance(time.Minute)
	r = cooldownLogin(t, w, "rev@example.org", pw)
	if err := cooldownDecide(w, r, id); err != nil {
		t.Fatalf("decision at 72h after MFA reset refused: %v", err)
	}
}

func TestPlatformSuspendSecondOperatorValidationAndAudit(t *testing.T) {
	w := newWorld(t, nil)
	// Same operator refused.
	err := w.Svc.PlatformSuspendNetwork(w.Ctx, sys, service.PlatformSuspendInput{
		Network: "demo", Operator: "Olga", SecondOperator: " olga ",
		Category: domain.SuspendLegalOrder, Reason: "court order",
	})
	wantCode(t, err, domain.ErrValidation)

	// Distinct second operator succeeds and is audited.
	noErr(t, w.Svc.PlatformSuspendNetwork(w.Ctx, sys, service.PlatformSuspendInput{
		Network: "demo", Operator: "Olga", SecondOperator: "Sam Second",
		Category: domain.SuspendLegalOrder, Reason: "court order",
	}))
	// Same operator refused on resume.
	err = w.Svc.PlatformResumeNetworkWithApproval(w.Ctx, sys, service.PlatformResumeInput{
		Network: "demo", Operator: "Olga", SecondOperator: "OLGA", Reason: "order lifted",
	})
	wantCode(t, err, domain.ErrValidation)

	noErr(t, w.Svc.PlatformResumeNetworkWithApproval(w.Ctx, sys, service.PlatformResumeInput{
		Network: "demo", Operator: "Olga", SecondOperator: "Ravi", Reason: "order lifted",
	}))

	for _, action := range []struct {
		name, wantSecond string
	}{
		{domain.ActNetworkPlatformSuspended, "Sam Second"},
		{domain.ActNetworkPlatformResumed, "Ravi"},
	} {
		evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: action.name}))
		if len(evs) != 1 {
			t.Fatalf("%s events = %d, want 1", action.name, len(evs))
		}
		var after map[string]any
		if err := json.Unmarshal([]byte(evs[0].SummaryAfter), &after); err != nil {
			t.Fatal(err)
		}
		if got, _ := after["second_operator"].(string); got != action.wantSecond {
			t.Errorf("%s second_operator = %q, want %q", action.name, got, action.wantSecond)
		}
		if !strings.Contains(evs[0].SummaryAfter, action.wantSecond) {
			t.Errorf("%s summary missing second operator: %s", action.name, evs[0].SummaryAfter)
		}
	}
}

func TestAuditObserverDelegationReadsBreakGlassAccountabilityButCannotReview(t *testing.T) {
	w := newWorld(t, nil)
	observer, observerM := w.Member(w.admin, w.net, "observer")
	b := w.openBG(time.Hour)
	tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "completed"))

	// Without delegation, ordinary member cannot read either break-glass view.
	_, err := w.Svc.ListBreakGlass(w.Ctx, observer, w.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.ListBreakGlassAccountability(w.Ctx, observer, w.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)

	// Grant narrow audit_observer delegation (24h).
	del := tu.Must(w.Svc.GrantDelegation(w.Ctx, w.admin, w.net.ID, service.GrantDelegationInput{
		GranteeMemberID: observerM.ID,
		Scope:           domain.ScopeAuditObserver,
		Reason:          "independent oversight",
		TTL:             24 * time.Hour,
	}))

	// Observer can read ListBreakGlass and ListBreakGlassAccountability.
	sessions := tu.Must(w.Svc.ListBreakGlass(w.Ctx, observer, w.net.ID, service.Page{}))
	if len(sessions) != 1 || sessions[0].ID != b.ID {
		t.Fatalf("observer ListBreakGlass = %+v, want session %s", sessions, b.ID)
	}
	acct := tu.Must(w.Svc.ListBreakGlassAccountability(w.Ctx, observer, w.net.ID, service.Page{}))
	if len(acct) != 1 || acct[0].Session.ID != b.ID {
		t.Fatalf("observer ListBreakGlassAccountability = %+v, want session %s", acct, b.ID)
	}

	// Observer can NEVER submit admin break-glass reviews.
	_, err = w.Svc.RecordAdminBreakGlassReview(w.Ctx, observer, w.net.ID, service.AdminBreakGlassReviewInput{
		SessionID: b.ID,
		Outcome:   domain.ReviewOutcomeCompliant,
		Findings:  "attempt by read-only observer",
	})
	wantCode(t, err, domain.ErrForbidden)

	// Lasting admin can still submit the review.
	rev := tu.Must(w.Svc.RecordAdminBreakGlassReview(w.Ctx, w.admin, w.net.ID, service.AdminBreakGlassReviewInput{
		SessionID: b.ID,
		Outcome:   domain.ReviewOutcomeCompliant,
		Findings:  "verified by lasting admin",
	}))
	if rev.ReviewerMemberID != w.adminM.ID {
		t.Fatalf("review reviewer = %q, want %q", rev.ReviewerMemberID, w.adminM.ID)
	}

	// After revocation, observer immediately loses read access.
	tu.Must(w.Svc.RevokeDelegation(w.Ctx, w.admin, w.net.ID, del.ID, "oversight complete"))
	_, err = w.Svc.ListBreakGlass(w.Ctx, observer, w.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)
	_, err = w.Svc.ListBreakGlassAccountability(w.Ctx, observer, w.net.ID, service.Page{})
	wantCode(t, err, domain.ErrForbidden)
}

func TestOpenBreakGlassConsumesApprovedOperatorAuthRequestOnce(t *testing.T) {
	w := newWorld(t, nil)
	in := service.OpenBreakGlassInput{
		Network:        "demo",
		Operator:       "Olga",
		SecondOperator: "Sam Second",
		Reason:         "ticket INC-200",
		TTL:            90 * time.Minute,
	}
	pHash, err := domain.HashOperatorAuthParams(service.BreakGlassOpenAuthParams(in))
	if err != nil {
		t.Fatal(err)
	}
	req := tu.Must(w.Svc.ProposeOperatorAuth(w.Ctx, sys, service.ProposeOperatorAuthInput{
		NetworkID:  w.net.ID,
		Operation:  domain.OpBreakGlassOpen,
		TargetRef:  service.BreakGlassAuthTarget("demo"),
		ParamsHash: pHash,
		Reason:     "authorize emergency break-glass",
		Operator:   "Alice One",
	}))

	// Pending request cannot be used to open break-glass (leaves no session).
	in.AuthRequestID = req.ID
	_, err = w.Svc.OpenBreakGlass(w.Ctx, sys, in)
	wantCode(t, err, domain.ErrInvalidState)
	if got := len(tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{}))); got != 0 {
		t.Fatalf("pending auth request opened %d sessions", got)
	}

	// Second distinct operator approves (default 2-of-3 policy).
	w.Clock.Advance(time.Minute)
	req = tu.Must(w.Svc.ApproveOperatorAuth(w.Ctx, opActor("Bob Two"), req.ID, "Bob Two", "verified INC-200"))
	if req.Status != domain.OpAuthApproved {
		t.Fatalf("status = %s, want approved", req.Status)
	}

	// Parameter mismatch is refused without consuming the request or opening a session.
	tampered := in
	tampered.TTL = 60 * time.Minute
	_, err = w.Svc.OpenBreakGlass(w.Ctx, sys, tampered)
	wantCode(t, err, domain.ErrForbidden)
	afterTamper, _, err := w.Svc.GetOperatorAuthRequest(w.Ctx, sys, req.ID)
	noErr(t, err)
	if afterTamper.Status != domain.OpAuthApproved {
		t.Fatalf("tampered open mutated request status to %s", afterTamper.Status)
	}

	// Exact open succeeds, atomically consumes the request, and records it in audit payload.
	b := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, sys, in))
	afterOpen, _, err := w.Svc.GetOperatorAuthRequest(w.Ctx, sys, req.ID)
	noErr(t, err)
	if afterOpen.Status != domain.OpAuthConsumed || afterOpen.ConsumedBy != "Olga" {
		t.Fatalf("after open request = %+v", afterOpen)
	}
	evs := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActBreakGlassOpened}))
	if len(evs) != 1 {
		t.Fatalf("break_glass.opened events = %d, want 1", len(evs))
	}
	var after map[string]any
	if err := json.Unmarshal([]byte(evs[0].SummaryAfter), &after); err != nil {
		t.Fatal(err)
	}
	if got, _ := after["operator_auth_request"].(string); got != req.ID {
		t.Fatalf("break_glass.opened operator_auth_request = %q, want %q", got, req.ID)
	}
	if b.ExpiresAt.Sub(b.OpenedAt) != 90*time.Minute {
		t.Fatalf("session TTL = %v, want 90m", b.ExpiresAt.Sub(b.OpenedAt))
	}

	// Replay with the same AuthRequestID is refused and creates no second session.
	_, err = w.Svc.OpenBreakGlass(w.Ctx, sys, in)
	wantCode(t, err, domain.ErrInvalidState)
	if got := len(tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{}))); got != 1 {
		t.Fatalf("replay created extra sessions: %d", got)
	}
}
