package service_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func pr174AuditCount(t *testing.T, w *world) int {
	t.Helper()
	return w.count(t, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action <> ?`, w.net.ID, domain.ActAuditRead)
}

func pr174RefusalSnapshot(t *testing.T, w *world) string {
	t.Helper()
	return fmt.Sprintf("%s|tx=%d|audit=%d", w.ledgerState(t),
		w.count(t, `SELECT COUNT(*) FROM transactions WHERE network_id = ?`, w.net.ID), pr174AuditCount(t, w))
}

func pr174AssertRefusedNoMutation(t *testing.T, w *world, name string, want *domain.Error, run func() error) {
	t.Helper()
	before := pr174RefusalSnapshot(t, w)
	err := run()
	if err == nil || !errors.Is(err, want) {
		t.Errorf("%s: error = %v, want code %s", name, err, want.Code)
	}
	if after := pr174RefusalSnapshot(t, w); after != before {
		t.Errorf("%s: refused command mutated state\n before: %s\n after:  %s", name, before, after)
	}
}

// GOV-018 / DAT-033 / DAT-034 (preserved from PR #174): administrators and the
// affected member see the same posted write-off event, while the member's
// audit projection withholds administrator identities, reason, hashes, subject
// IDs, request/idempotency metadata, and non-safe summary fields.
func TestPR174GOV018WriteOffAdminVsMemberAuditProjection(t *testing.T) {
	d := newDC(t)
	d.Trade(d.net.ID, d.a, d.b, d.aM, d.bM, 5000) // a at -5000
	const why = "write-off: unrecoverable negative balance"
	request := func(reason string) (*service.AdjustResult, error) {
		return d.Svc.CreateAdjustmentRequest(d.Ctx, d.admin, d.net.ID, service.AdjustInput{
			MemberID: d.aM.ID, Amount: 5000, Direction: service.AdjustCredit,
			Reason: reason, IdempotencyKey: d.Key(),
		})
	}

	entriesBefore := ledgerEntryCount(t, d.world)
	pr174AssertRefusedNoMutation(t, d.world, "write-off without a reason", domain.ErrValidation, func() error {
		_, err := request("")
		return err
	})
	if got := ledgerEntryCount(t, d.world); got != entriesBefore {
		t.Errorf("write-off without a reason changed ledger entries: %d -> %d", entriesBefore, got)
	}

	res := tu.Must(request(why))
	if res.Pending == nil || res.Tx != nil {
		t.Fatalf("write-off above dual-control threshold did not remain pending: %+v", res)
	}
	if got := d.balance(d.a).Balance; got != -5000 {
		t.Fatalf("balance before approval = %d, want -5000", got)
	}
	if got := ledgerEntryCount(t, d.world); got != entriesBefore {
		t.Fatalf("pending write-off changed ledger entries: %d -> %d", entriesBefore, got)
	}
	if evs := tu.Must(d.Svc.ListAudit(d.Ctx, d.a, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment})); len(evs) != 0 {
		t.Fatalf("member sees %d posted adjustments before approval, want 0", len(evs))
	}

	approver := d.admin2
	approver.RequestID = "pr174-gov018-approval-req"
	tx := tu.Must(d.Svc.ApproveAdjustment(d.Ctx, approver, d.net.ID, res.Pending.ID))
	if got := d.balance(d.a).Balance; got != 0 {
		t.Fatalf("balance after write-off = %d, want 0", got)
	}

	adminEvs := tu.Must(d.Svc.ListAudit(d.Ctx, d.admin, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment}))
	if len(adminEvs) != 1 {
		t.Fatalf("administrators see %d posted adjustment events, want 1", len(adminEvs))
	}
	event := adminEvs[0]
	var adminSummary struct {
		Amount    int64                   `json:"amount"`
		Direction service.AdjustDirection `json:"direction"`
	}
	if err := json.Unmarshal([]byte(event.SummaryAfter), &adminSummary); err != nil {
		t.Fatalf("decode administrators' write-off summary: %v", err)
	}
	if event.ID == "" || event.TargetType != "transaction" || event.TargetID != tx.ID || event.NetworkID != d.net.ID ||
		event.ActorType != domain.ActorAdmin || event.ActorID != d.admin2M.ID || event.Reason != why ||
		adminSummary.Amount != 5000 || adminSummary.Direction != service.AdjustCredit {
		t.Fatalf("administrators' write-off event has wrong target, actor, reason or amount: %+v", event)
	}
	if event.Hash == "" || event.PrevHash == "" || len(event.SubjectIDs) != 1 || event.SubjectIDs[0] != d.aM.ID || event.RequestID != approver.RequestID {
		t.Fatalf("administrator view lacks the private fields needed to check redaction: %+v", event)
	}

	own := tu.Must(d.Svc.ListAudit(d.Ctx, d.a, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment}))
	if len(own) != 1 {
		t.Fatalf("member sees %d posted adjustment events, want 1", len(own))
	}
	projected := own[0]
	var memberSummary struct {
		Amount int64  `json:"amount"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(projected.SummaryAfter), &memberSummary); err != nil {
		t.Fatalf("decode member's write-off summary: %v", err)
	}
	if projected.ID != event.ID || projected.Seq != event.Seq || projected.TargetType != event.TargetType || projected.TargetID != tx.ID ||
		projected.ActorType != domain.ActorAdmin || projected.ActorID != "" || projected.Reason != "" ||
		memberSummary.Amount != 5000 || memberSummary.Status != "completed" {
		t.Fatalf("member's write-off projection lost the event or exposed administrator details: %+v", projected)
	}
	if len(projected.SubjectIDs) != 0 || projected.PrevHash != "" || projected.Hash != "" || projected.RequestID != "" || projected.IdemRef != "" {
		t.Fatalf("member's write-off projection exposes private audit fields: %+v", projected)
	}
	var summaryKeys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(projected.SummaryAfter), &summaryKeys); err != nil {
		t.Fatal(err)
	}
	if len(summaryKeys) != 2 || summaryKeys["amount"] == nil || summaryKeys["status"] == nil || projected.SummaryBefore != "" {
		t.Fatalf("member's write-off summaries exceed the safe fields: %q -> %q", projected.SummaryBefore, projected.SummaryAfter)
	}
	for _, secret := range []string{why, d.adminM.ID, d.admin2M.ID} {
		if strings.Contains(projected.SummaryBefore, secret) || strings.Contains(projected.SummaryAfter, secret) {
			t.Errorf("member's write-off summaries expose %q: %q -> %q", secret, projected.SummaryBefore, projected.SummaryAfter)
		}
	}

	found := false
	for _, row := range tu.Must(d.Svc.ListEntries(d.Ctx, d.a, d.net.ID, service.EntryQuery{})) {
		if row.Tx.ID == tx.ID && row.Tx.Kind == domain.KindAdjustment && row.Entry.TxID == tx.ID && row.Entry.Amount == 5000 {
			found = true
			break
		}
	}
	if !found {
		t.Error("write-off is missing its 5000 credit adjustment in the member's ledger history")
	}
	if rep := tu.Must(d.Svc.VerifyLedger(d.Ctx, d.admin, d.net.ID)); !rep.OK {
		t.Errorf("ledger inconsistent after write-off: %v", rep.Findings)
	}
}

// QA-022 / DAT-033 / SEC-012 (preserved from PR #174): per-member limit override
// reduction applies immediately, posts nothing, delivers one fixed-text inbox
// notice, and projects a redacted member audit entry showing only effective_limit.
func TestPR174QA022PerMemberLimitReductionNoticeAndAuditProjection(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 5000 })
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 3000)
	if got := w.balance(w.a); got.CreditLimit != 5000 || got.Balance != -3000 {
		t.Fatalf("before reduction: limit %d balance %d, want 5000 and -3000", got.CreditLimit, got.Balance)
	}
	if hasKind(w.inbox(w.a), service.NotifAdminLimit) {
		t.Fatal("a limit notice exists before the change")
	}
	var accountID string
	if err := w.Store.DB().QueryRow(`SELECT id FROM accounts WHERE network_id = ? AND member_id = ?`, w.net.ID, w.aM.ID).Scan(&accountID); err != nil {
		t.Fatal(err)
	}
	ledger := w.ledgerState(t)
	const secret = "pr174-qa022-private-credit-limit-review"
	admin := w.admin
	admin.RequestID = "pr174-qa022-private-limit-request"
	low := int64(1000)
	tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, admin, w.net.ID, service.SetLimitInput{MemberID: w.aM.ID, Limit: &low, Reason: secret}))

	if got := w.balance(w.a); got.CreditLimit != 1000 || got.Balance != -3000 {
		t.Fatalf("immediately after reduction: limit %d balance %d, want 1000 and -3000", got.CreditLimit, got.Balance)
	}
	if got := w.ledgerState(t); got != ledger {
		t.Fatalf("limit reduction changed the ledger: %s -> %s", ledger, got)
	}
	notices := 0
	for _, n := range tu.Must(w.Svc.ListNotifications(w.Ctx, w.a, w.net.ID, service.NotificationQuery{})) {
		if n.Kind != service.NotifAdminLimit {
			continue
		}
		notices++
		if n.Title != "Your credit limit changed" || n.Body != "An administrator changed your credit limit. Your balance is unchanged." {
			t.Errorf("limit notice is not fixed text: %q / %q", n.Title, n.Body)
		}
		for _, private := range []string{secret, w.adminM.ID, admin.RequestID} {
			if strings.Contains(n.Title+n.Body+n.Link, private) {
				t.Errorf("limit notice exposes %q: %+v", private, n)
			}
		}
	}
	if notices != 1 {
		t.Fatalf("member received %d limit notices, want 1", notices)
	}

	full := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActLimitChanged}))
	if len(full) != 1 {
		t.Fatalf("administrators see %d limit-change events, want 1", len(full))
	}
	event := full[0]
	if event.ID == "" || event.NetworkID != w.net.ID || event.TargetType != "account" || event.TargetID != accountID ||
		event.ActorType != domain.ActorAdmin || event.ActorID != w.adminM.ID || event.Reason != secret {
		t.Fatalf("administrators' limit-change event has wrong identity, target or reason: %+v", event)
	}
	if event.Hash == "" || event.PrevHash == "" || len(event.SubjectIDs) != 1 || event.SubjectIDs[0] != w.aM.ID || event.RequestID != admin.RequestID {
		t.Fatalf("administrator view lacks the private fields needed to check redaction: %+v", event)
	}
	var before, after struct {
		EffectiveLimit int64 `json:"effective_limit"`
		Override       bool  `json:"override"`
		Expires        bool  `json:"expires"`
	}
	if err := json.Unmarshal([]byte(event.SummaryBefore), &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(event.SummaryAfter), &after); err != nil {
		t.Fatal(err)
	}
	if before.EffectiveLimit != 5000 || after.EffectiveLimit != 1000 || !after.Override || after.Expires {
		t.Fatalf("administrators' limit summaries are wrong: %q -> %q", event.SummaryBefore, event.SummaryAfter)
	}

	own := tu.Must(w.Svc.ListAudit(w.Ctx, w.a, w.net.ID, service.AuditQuery{Action: domain.ActLimitChanged}))
	if len(own) != 1 {
		t.Fatalf("member sees %d limit-change events, want 1", len(own))
	}
	projected := own[0]
	if projected.ID != event.ID || projected.Seq != event.Seq || projected.NetworkID != w.net.ID ||
		projected.TargetType != event.TargetType || projected.TargetID != accountID || projected.ActorType != domain.ActorAdmin ||
		projected.ActorID != "" || projected.Reason != "" {
		t.Fatalf("member's limit projection lost the event or exposed administrator details: %+v", projected)
	}
	if len(projected.SubjectIDs) != 0 || projected.PrevHash != "" || projected.Hash != "" || projected.RequestID != "" || projected.IdemRef != "" {
		t.Fatalf("member's limit projection exposes private audit fields: %+v", projected)
	}
	for _, summary := range []struct {
		name string
		raw  string
		want int64
	}{
		{"before", projected.SummaryBefore, 5000},
		{"after", projected.SummaryAfter, 1000},
	} {
		var limits map[string]int64
		if err := json.Unmarshal([]byte(summary.raw), &limits); err != nil {
			t.Fatalf("decode member's %s summary: %v", summary.name, err)
		}
		if len(limits) != 1 || limits["effective_limit"] != summary.want {
			t.Errorf("member's %s summary = %q, want only effective_limit %d", summary.name, summary.raw, summary.want)
		}
	}

	_, err := w.propose(w.a, w.bM, service.ProposerPays, 1)
	wantCode(t, err, domain.ErrInsufficientCredit)
	if got := w.ledgerState(t); got != ledger {
		t.Errorf("refused debit changed the ledger: %s -> %s", ledger, got)
	}
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Errorf("ledger inconsistent after limit reduction: %v", rep.Findings)
	}
}

// QA-016 / SEC-010 / SEC-011 (preserved from PR #174): direct adjustment over
// threshold, single-admin reversal of a large adjustment, and last-admin
// departure leave ledger, transactions, and audit trail unchanged, while an
// allowed approval advances the audit count by 2 (approved + posted).
func TestPR174QA016RefusedAdjustmentReversalAndLastAdminWriteNoAudit(t *testing.T) {
	d := newDC(t)
	open := d.pending(5000)
	posted := tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, d.pending(5000).ID))

	pr174AssertRefusedNoMutation(t, d.world, "one administrator posts over the threshold", domain.ErrApprovalRequired, func() error {
		_, err := d.direct(d.admin, d.aM, 5000, service.AdjustCredit)
		return err
	})
	pr174AssertRefusedNoMutation(t, d.world, "one administrator reverses a large adjustment", domain.ErrApprovalRequired, func() error {
		_, err := d.reverse(d.admin2, posted.ID, 0, "wrong member")
		return err
	})

	solo := newWorld(t, nil)
	pr174AssertRefusedNoMutation(t, solo, "last administrator leaves", domain.ErrBlocked, func() error {
		_, err := solo.Svc.DepartMember(solo.Ctx, solo.admin, solo.net.ID, service.DepartInput{})
		return err
	})

	before, auditBefore := pr174RefusalSnapshot(t, d.world), pr174AuditCount(t, d.world)
	tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, open.ID))
	if pr174RefusalSnapshot(t, d.world) == before {
		t.Error("an allowed approval left the snapshot unchanged")
	}
	if got := pr174AuditCount(t, d.world) - auditBefore; got != 2 {
		t.Errorf("an allowed approval wrote %d audit events, want 2", got)
	}
	if rep := tu.Must(d.Svc.VerifyLedger(d.Ctx, d.admin, d.net.ID)); !rep.OK {
		t.Error(rep.Findings)
	}
}

// PER-002 / DOM-038 (preserved from PR #174): an administrator who reversed part
// of a trade is refused when deciding a dispute on it, leaving the dispute open,
// ledger untouched, and zero dispute.resolved or audit events written.
func TestPR174PER002ReversalAuthorConflictRefusalWritesNoAudit(t *testing.T) {
	w := newWorld(t, nil)
	rev, _ := w.reviewer()

	adm2, adm2M := w.Member2(w.admin, "adm2@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, adm2M.ID, domain.RoleAdmin))
	w.Clock.Advance(25 * time.Hour)

	reversedTx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 200)
	tu.Must(w.reverse(adm2, reversedTx.ID, 50, "partial"))
	reversedDispute := tu.Must(w.open(w.a, reversedTx.ID))

	pr174AssertRefusedNoMutation(t, w, "administrator who reversed part of the trade decides its dispute", domain.ErrForbidden, func() error {
		_, err := w.resolve(adm2, reversedDispute.ID, domain.OutcomeDismissed, 0, "my own matter")
		return err
	})
	if n := w.count(t, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ? AND target_id = ?`,
		w.net.ID, domain.ActDisputeResolved, reversedDispute.ID); n != 0 {
		t.Errorf("dispute %s has %d decision events after refused decision", reversedDispute.ID, n)
	}
	if got := tu.Must(w.Svc.GetDispute(w.Ctx, rev, w.net.ID, reversedDispute.ID)); got.Dispute.Status != domain.DisputeOpen {
		t.Errorf("dispute %s is %s after refused decision, want open", reversedDispute.ID, got.Dispute.Status)
	}

	before := pr174AuditCount(t, w)
	tu.Must(w.resolve(rev, reversedDispute.ID, domain.OutcomeDismissed, 0, "independent reviewer"))
	if n := w.count(t, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ? AND target_id = ?`,
		w.net.ID, domain.ActDisputeResolved, reversedDispute.ID); n != 1 {
		t.Errorf("independent decision wrote %d dispute.resolved events, want 1", n)
	}
	if pr174AuditCount(t, w) <= before {
		t.Error("an allowed decision left the audit count unchanged")
	}
}
